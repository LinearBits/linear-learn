package main

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/LinearBits/linear-bits/shared/httputil"
	"github.com/LinearBits/linear-bits/shared/learncontract"
	extstudyjournal "github.com/LinearBits/linear-extensions/modules/study-journal/backend"
	"github.com/LinearBits/linear-learn/internal/domains/learning/credential"
	"github.com/LinearBits/linear-learn/internal/domains/learning/games"
	"github.com/LinearBits/linear-learn/internal/domains/learning/learndrip"
	"github.com/LinearBits/linear-learn/internal/domains/learning/learning"
	"github.com/LinearBits/linear-learn/internal/domains/learning/orbit"
	"github.com/LinearBits/linear-learn/internal/domains/learning/prep"
	"github.com/LinearBits/linear-learn/internal/domains/learning/problemcanvas"
	"github.com/LinearBits/linear-learn/internal/domains/learning/reminders"
	"github.com/LinearBits/linear-learn/internal/domains/learning/techskills"
	"github.com/LinearBits/linear-learn/internal/platform/database"
	"github.com/LinearBits/linear-learn/internal/platform/privacy"
)

func buildLearnPrivacyRegistry(sj *extstudyjournal.Handler) (*privacy.Registry, error) {
	reg := privacy.NewRegistry()
	for _, plan := range []privacy.Plan{
		database.PrivacyPlan(),
		learning.PrivacyPlan(),
		prep.PrivacyPlan(),
		credential.PrivacyPlan(),
		problemcanvas.PrivacyPlan(),
		games.PrivacyPlan(),
		orbit.PrivacyPlan(),
		reminders.PrivacyPlan(),
		learndrip.PrivacyPlan(),
		techskills.PrivacyPlan(),
	} {
		if err := reg.Register(plan); err != nil {
			return nil, err
		}
	}
	if sj != nil {
		scope, err := privacy.ExtensionScope(sj.Name())
		if err != nil {
			return nil, err
		}
		sjPlan := privacy.Plan{
			Owner: privacy.ExtensionOwner(sj.Name()),
			Scope: scope,
		}
		for _, rule := range sj.PrivacyTables() {
			sjPlan.ErasureRules = append(sjPlan.ErasureRules, privacy.ErasureRule{
				Table:    rule.Table,
				Column:   rule.OwnerColumn,
				Action:   privacy.ErasureAction(rule.Action),
				Optional: true,
			})
			if rule.ExportKey != "" && rule.ExportSQL != "" {
				sjPlan.ExportQueries = append(sjPlan.ExportQueries, privacy.ExportQuery{
					Key:      rule.ExportKey,
					Table:    rule.Table,
					Optional: true,
					SQL:      rule.ExportSQL,
				})
			}
		}
		if err := reg.Register(sjPlan); err != nil {
			return nil, err
		}
	}
	return reg, nil
}

func handleInternalPrivacyExport(db *database.DB, reg *privacy.Registry) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ProfileID string `json:"profile_id"`
		}
		if !decodeInternalJSON(w, r, 16<<10, &req) {
			return
		}
		profileID := strings.TrimSpace(req.ProfileID)
		if _, err := database.ParseUUID(profileID); err != nil {
			httputil.WriteErrForRequest(w, r, http.StatusBadRequest, "invalid_profile", "profile_id must be a UUID")
			return
		}
		bundle, err := exportLearnPrivacy(r.Context(), db, reg, profileID)
		if err != nil {
			httputil.LogAndWriteErrForRequest(w, r, err, http.StatusInternalServerError, "privacy export failed")
			return
		}
		httputil.WriteJSON(w, http.StatusOK, bundle)
	}
}

func handleInternalPrivacyErase(db *database.DB, reg *privacy.Registry) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ProfileID string `json:"profile_id"`
		}
		if !decodeInternalJSON(w, r, 16<<10, &req) {
			return
		}
		profileID := strings.TrimSpace(req.ProfileID)
		if _, err := database.ParseUUID(profileID); err != nil {
			httputil.WriteErrForRequest(w, r, http.StatusBadRequest, "invalid_profile", "profile_id must be a UUID")
			return
		}
		res, err := eraseLearnPrivacy(r.Context(), db, reg, profileID)
		if err != nil {
			httputil.LogAndWriteErrForRequest(w, r, err, http.StatusInternalServerError, "privacy erase failed")
			return
		}
		httputil.WriteJSON(w, http.StatusOK, res)
	}
}

func exportLearnPrivacy(
	ctx context.Context, db *database.DB, reg *privacy.Registry, profileID string,
) (learncontract.PrivacyExportBundle, error) {
	out := learncontract.PrivacyExportBundle{
		Product:   "learn",
		ProfileID: profileID,
		Tables:    map[string]any{},
		Exempt:    reg.ExportExempt(),
	}
	if db == nil || db.Pool() == nil || reg == nil {
		return out, nil
	}
	queries := reg.ExportQueries()
	present, err := privacy.PresentTables(ctx, db.Pool(), privacy.OptionalExportTables(queries))
	if err != nil {
		return out, err
	}
	runnable := privacy.RunnableExportQueries(queries, present)
	for _, q := range runnable {
		rows, err := db.Pool().Query(ctx, q.SQL, profileID)
		if err != nil {
			return out, fmt.Errorf("export %s: %w", q.Table, err)
		}
		items, scanErr := collectPrivacyRows(rows)
		rows.Close()
		if scanErr != nil {
			return out, fmt.Errorf("scan %s: %w", q.Table, scanErr)
		}
		if len(items) > 0 {
			existing, _ := out.Tables[q.Key].([]map[string]any)
			out.Tables[q.Key] = append(existing, items...)
		}
	}
	return out, nil
}

func eraseLearnPrivacy(
	ctx context.Context, db *database.DB, reg *privacy.Registry, profileID string,
) (learncontract.PrivacyEraseResult, error) {
	out := learncontract.PrivacyEraseResult{
		Product:       "learn",
		ProfileID:     profileID,
		DeletedTables: map[string]int64{},
	}
	if db == nil || db.Pool() == nil || reg == nil {
		return out, nil
	}
	tx, err := db.Pool().Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	rules, err := reg.ErasureRules(ctx, tx)
	if err != nil {
		return out, err
	}
	var optional []string
	for _, rule := range rules {
		if rule.Optional && rule.Statement() != "" && !slices.Contains(optional, rule.Table) {
			optional = append(optional, rule.Table)
		}
	}
	present, err := privacy.PresentTables(ctx, tx, optional)
	if err != nil {
		return out, err
	}
	for _, rule := range rules {
		stmt := rule.Statement()
		if stmt == "" {
			continue
		}
		if _, ok := present[rule.Table]; rule.Optional && !ok {
			continue
		}
		tag, execErr := tx.Exec(ctx, stmt, profileID)
		if execErr != nil {
			return out, fmt.Errorf("erase %s.%s: %w", rule.Table, rule.Column, execErr)
		}
		out.DeletedTables[rule.Table] += tag.RowsAffected()
	}
	if err := tx.Commit(ctx); err != nil {
		return out, err
	}
	return out, nil
}

func collectPrivacyRows(rows pgx.Rows) ([]map[string]any, error) {
	cols := rows.FieldDescriptions()
	var out []map[string]any
	for rows.Next() {
		vals, err := rows.Values()
		if err != nil {
			return nil, err
		}
		row := make(map[string]any, len(cols))
		for i, col := range cols {
			row[col.Name] = vals[i]
		}
		out = append(out, row)
	}
	return out, rows.Err()
}
