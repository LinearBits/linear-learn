package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/LinearBits/linear-bits/shared/httputil"
	"github.com/LinearBits/linear-bits/shared/learncontract"
	"github.com/LinearBits/linear-bits/shared/logging"
	"github.com/LinearBits/linear-bits/shared/pgkit"
	"github.com/LinearBits/linear-bits/shared/serviceauth"
	"github.com/LinearBits/linear-learn/internal/domains/learning/articles"
	"github.com/LinearBits/linear-learn/internal/domains/learning/content"
	"github.com/LinearBits/linear-learn/internal/domains/learning/credential"
	"github.com/LinearBits/linear-learn/internal/domains/learning/games"
	"github.com/LinearBits/linear-learn/internal/domains/learning/learndrip"
	"github.com/LinearBits/linear-learn/internal/domains/learning/learning"
	"github.com/LinearBits/linear-learn/internal/domains/learning/prep"
	"github.com/LinearBits/linear-learn/internal/platform/database"
	"github.com/LinearBits/linear-learn/internal/platform/domainevents"
)

func newLearnInternalVerifier(cfg standaloneConfig) (*serviceauth.Verifier, error) {
	if strings.TrimSpace(cfg.LearnInternalSecret) == "" {
		return nil, nil
	}
	return serviceauth.NewVerifierWithIssuerScopes(cfg.LearnInternalSecret, cfg.LearnServiceAudience, map[string][]string{
		"linear-core": {"platform"},
		"linear-erp":  {"erp"},
		"linear-jobs": {"jobs"},
	})
}

func wrapLearnInternalRoutes(base http.Handler, app *learnApp, verifier *serviceauth.Verifier) http.Handler {
	if app == nil || verifier == nil {
		return base
	}
	internalMux := buildLearnInternalMux(app)
	guard := serviceauth.Middleware(verifier, func(w http.ResponseWriter, r *http.Request, _ error) {
		httputil.WriteErrForRequest(w, r, http.StatusUnauthorized, "unauthorized", "invalid service token")
	})
	protected := logging.RequestIDMiddleware(true)(guard(internalMux))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/internal/v1/") {
			protected.ServeHTTP(w, r)
			return
		}
		if base != nil {
			base.ServeHTTP(w, r)
			return
		}
		http.NotFound(w, r)
	})
}

func requireInternalIssuers(allowed []string, h http.HandlerFunc) http.Handler {
	return serviceauth.RequireIssuers(allowed, func(w http.ResponseWriter, r *http.Request, _ error) {
		httputil.WriteErrForRequest(w, r, http.StatusForbidden, "forbidden", "issuer not permitted for this route")
	})(h)
}

func buildLearnInternalMux(app *learnApp) *http.ServeMux {
	mux := http.NewServeMux()
	coreOnly := []string{"linear-core"}
	coreAndERP := []string{"linear-core", "linear-erp"}
	mux.Handle("POST /api/internal/v1/people/learn-presence", requireInternalIssuers(coreOnly, handleInternalLearnPresence(app)))
	mux.Handle("POST /api/internal/v1/search", requireInternalIssuers(coreOnly, handleInternalLearnSearch(app)))
	mux.Handle("GET /api/internal/v1/billing/learn-value/{id}", requireInternalIssuers(coreOnly, handleInternalLearnValue(app)))
	mux.Handle("GET /api/internal/v1/learn/enrollments/one", requireInternalIssuers(coreAndERP, handleInternalEnrollmentOne(app)))
	mux.Handle("POST /api/internal/v1/learn/enrollments/changed-after", requireInternalIssuers(coreAndERP, handleInternalEnrollmentsChangedAfter(app)))
	mux.Handle("POST /api/internal/v1/learn/enrollments/batch", requireInternalIssuers(coreAndERP, handleInternalEnrollmentsBatch(app)))
	mux.Handle("POST /api/internal/v1/learn/catalog-courses", requireInternalIssuers(coreAndERP, handleInternalCatalogCourses(app)))
	mux.Handle("GET /api/internal/v1/admin/learn/summary", requireInternalIssuers(coreOnly, handleInternalAdminSummary(app)))
	mux.Handle("POST /api/internal/v1/mcp/discover", requireInternalIssuers(coreOnly, handleInternalMCPDiscover(app)))
	mux.Handle("POST /api/internal/v1/mcp/invoke", requireInternalIssuers(coreOnly, handleInternalMCPInvoke(app)))
	mux.Handle("POST /api/internal/v1/privacy/export", requireInternalIssuers(coreOnly, handleInternalPrivacyExport(app.db, app.privacyReg)))
	mux.Handle("POST /api/internal/v1/privacy/erase", requireInternalIssuers(coreOnly, handleInternalPrivacyErase(app.db, app.privacyReg)))
	mux.Handle("POST /api/internal/v1/events/webhook", requireInternalIssuers(coreOnly, handleInternalWebhook(app)))
	return mux
}

func decodeInternalJSON(w http.ResponseWriter, r *http.Request, maxBytes int64, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBytes))
	if err := dec.Decode(dst); err != nil {
		httputil.WriteErrForRequest(w, r, http.StatusBadRequest, "invalid_json", "invalid request body")
		return false
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		httputil.WriteErrForRequest(w, r, http.StatusBadRequest, "invalid_json", "unexpected trailing JSON data")
		return false
	}
	return true
}

func handleInternalLearnPresence(app *learnApp) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ProfileID string `json:"profile_id"`
		}
		if !decodeInternalJSON(w, r, 16<<10, &req) {
			return
		}
		pid := strings.TrimSpace(req.ProfileID)
		if pid != "" {
			if _, err := database.ParseUUID(pid); err != nil {
				httputil.WriteErrForRequest(w, r, http.StatusBadRequest, "invalid_profile_id", "profile_id must be a valid UUID")
				return
			}
		}
		out := learncontract.LearnPresence{ProfileID: pid}
		if app.learningRepo != nil && pid != "" {
			val, err := app.learningRepo.ValueProgress(r.Context(), pid)
			if err != nil {
				httputil.LogAndWriteErrForRequest(w, r, err, http.StatusInternalServerError, "learn progress lookup failed")
				return
			}
			out.SolvedProblems = val.Solved
			out.MasteredProblems = val.Mastered
			out.BestStreakDays = val.BestStreakDays
			out.DueReviewCount = val.DueReviews
			enrolled, completed, err := app.learningRepo.CountEnrollments(r.Context(), pid)
			if err != nil {
				httputil.LogAndWriteErrForRequest(w, r, err, http.StatusInternalServerError, "enrollment count failed")
				return
			}
			out.EnrolledCourses = enrolled
			out.CompletedCourses = completed
		}
		if app.credRepo != nil && pid != "" {
			creds, err := app.credRepo.List(r.Context(), pid)
			if err != nil {
				httputil.LogAndWriteErrForRequest(w, r, err, http.StatusInternalServerError, "credential lookup failed")
				return
			}
			for _, c := range creds {
				if c.Status == credential.StatusIssued && c.RevokedAt == nil {
					out.IssuedCredentials++
				}
			}
		}
		httputil.WriteJSON(w, http.StatusOK, out)
	}
}

func handleInternalLearnSearch(app *learnApp) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ProfileID string `json:"profile_id"`
			Query     string `json:"query"`
			Limit     int    `json:"limit"`
		}
		if !decodeInternalJSON(w, r, 16<<10, &req) {
			return
		}
		limit := min(max(req.Limit, 1), 50)
		q := strings.TrimSpace(req.Query)
		if q == "" {
			httputil.WriteJSON(w, http.StatusOK, []learncontract.LearnSearchHit{})
			return
		}
		pat := "%" + pgkit.EscapeLike(q) + "%"
		hits := make([]learncontract.LearnSearchHit, 0, limit*2)
		if app.db != nil && app.db.Pool() != nil {
			pool := app.db.Pool()
			if rows, err := content.SearchCatalogCourses(r.Context(), pool, q, pat, limit, false); err == nil {
				for _, h := range rows {
					hits = append(hits, learncontract.LearnSearchHit{Kind: h.Kind, ID: h.ID, Title: h.Title, Subtitle: h.Subtitle, URL: h.URL, Score: h.Score})
				}
			}
			if rows, err := content.SearchCatalogItems(r.Context(), pool, q, pat, limit, false); err == nil {
				for _, h := range rows {
					hits = append(hits, learncontract.LearnSearchHit{Kind: h.Kind, ID: h.ID, Title: h.Title, Subtitle: h.Subtitle, URL: h.URL, Score: h.Score})
				}
			}
			if rows, err := articles.SearchPublishedArticles(r.Context(), pool, q, pat, limit, false); err == nil {
				for _, h := range rows {
					hits = append(hits, learncontract.LearnSearchHit{Kind: h.Kind, ID: h.ID, Title: h.Title, Subtitle: h.Subtitle, URL: h.URL, Score: h.Score})
				}
			}
		}
		if app.prepRepo != nil && strings.TrimSpace(req.ProfileID) != "" {
			if rows, err := app.prepRepo.SearchPrepPlans(r.Context(), strings.TrimSpace(req.ProfileID), q, pat, limit, false); err == nil {
				for _, h := range rows {
					hits = append(hits, learncontract.LearnSearchHit{Kind: h.Kind, ID: h.ID, Title: h.Title, Subtitle: h.Subtitle, URL: h.URL, Score: h.Score})
				}
			}
		}
		if app.gamesRepo != nil {
			if rows, err := app.gamesRepo.SearchGames(r.Context(), q, limit); err == nil {
				for _, h := range rows {
					hits = append(hits, learncontract.LearnSearchHit{Kind: h.Kind, ID: h.ID, Title: h.Title, Subtitle: h.Subtitle, URL: h.URL, Score: h.Score})
				}
			}
		}
		sort.Slice(hits, func(i, j int) bool {
			if hits[i].Score != hits[j].Score {
				return hits[i].Score > hits[j].Score
			}
			return hits[i].Title < hits[j].Title
		})
		if len(hits) > limit {
			hits = hits[:limit]
		}
		httputil.WriteJSON(w, http.StatusOK, hits)
	}
}

func handleInternalLearnValue(app *learnApp) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		pid := strings.TrimSpace(r.PathValue("id"))
		if pid != "" {
			if _, err := database.ParseUUID(pid); err != nil {
				httputil.WriteErrForRequest(w, r, http.StatusBadRequest, "invalid_profile_id", "id must be a valid UUID")
				return
			}
		}
		var out learncontract.LearnValueSummary
		if app.learningRepo != nil && pid != "" {
			val, err := app.learningRepo.ValueProgress(r.Context(), pid)
			if err != nil {
				httputil.LogAndWriteErrForRequest(w, r, err, http.StatusInternalServerError, "learn value lookup failed")
				return
			}
			out.SolvedCount = val.Solved
			out.ReviewCount = val.DueReviews
			_, completed, err := app.learningRepo.CountEnrollments(r.Context(), pid)
			if err != nil {
				httputil.LogAndWriteErrForRequest(w, r, err, http.StatusInternalServerError, "enrollment count failed")
				return
			}
			out.CoursesDone = completed
		}
		httputil.WriteJSON(w, http.StatusOK, out)
	}
}

func toEnrollmentDTO(row learning.EnrollmentProgressRow) learncontract.EnrollmentProgress {
	return learncontract.EnrollmentProgress{
		ProfileID:   row.ProfileID,
		CourseID:    row.CourseID,
		EnrolledAt:  row.EnrolledAt,
		CompletedAt: row.CompletedAt,
		UpdatedAt:   row.UpdatedAt,
	}
}

func handleInternalEnrollmentOne(app *learnApp) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if app.learningRepo == nil {
			httputil.WriteErrForRequest(w, r, http.StatusNotFound, "not_found", "enrollment not found")
			return
		}
		row, err := app.learningRepo.EnrollmentProgressOf(r.Context(), r.URL.Query().Get("profile_id"), r.URL.Query().Get("course_id"))
		if err != nil {
			httputil.LogAndWriteErrForRequest(w, r, err, http.StatusInternalServerError, "enrollment lookup failed")
			return
		}
		if row == nil {
			httputil.WriteErrForRequest(w, r, http.StatusNotFound, "not_found", "enrollment not found")
			return
		}
		httputil.WriteJSON(w, http.StatusOK, toEnrollmentDTO(*row))
	}
}

func handleInternalEnrollmentsChangedAfter(app *learnApp) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if app.learningRepo == nil {
			httputil.WriteJSON(w, http.StatusOK, []learncontract.EnrollmentProgress{})
			return
		}
		var req struct {
			ProfileIDs     []string `json:"profile_ids"`
			AfterUpdatedAt string   `json:"after_updated_at"`
			AfterProfileID string   `json:"after_profile_id"`
			AfterCourseID  string   `json:"after_course_id"`
			Limit          int      `json:"limit"`
		}
		if !decodeInternalJSON(w, r, 64<<10, &req) {
			return
		}
		var afterAt time.Time
		if raw := strings.TrimSpace(req.AfterUpdatedAt); raw != "" {
			var err error
			afterAt, err = time.Parse(time.RFC3339Nano, raw)
			if err != nil {
				httputil.WriteErrForRequest(w, r, http.StatusBadRequest, "invalid_cursor", "after_updated_at must be an RFC3339 timestamp")
				return
			}
		}
		for _, pid := range req.ProfileIDs {
			if _, err := database.ParseUUID(strings.TrimSpace(pid)); err != nil {
				httputil.WriteErrForRequest(w, r, http.StatusBadRequest, "invalid_profile_id", "profile_ids must be valid UUIDs")
				return
			}
		}
		if ap := strings.TrimSpace(req.AfterProfileID); ap != "" {
			if _, err := database.ParseUUID(ap); err != nil {
				httputil.WriteErrForRequest(w, r, http.StatusBadRequest, "invalid_cursor", "after_profile_id must be a valid UUID")
				return
			}
		}
		limit := min(max(req.Limit, 1), 500)
		rows, err := app.learningRepo.EnrollmentProgressChangedAfter(r.Context(), req.ProfileIDs, afterAt, req.AfterProfileID, req.AfterCourseID, limit)
		if err != nil {
			httputil.LogAndWriteErrForRequest(w, r, err, http.StatusInternalServerError, "enrollment page failed")
			return
		}
		out := make([]learncontract.EnrollmentProgress, len(rows))
		for i, row := range rows {
			out[i] = toEnrollmentDTO(row)
		}
		httputil.WriteJSON(w, http.StatusOK, out)
	}
}

func handleInternalEnrollmentsBatch(app *learnApp) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if app.learningRepo == nil {
			httputil.WriteJSON(w, http.StatusOK, []learncontract.EnrollmentProgress{})
			return
		}
		var req struct {
			Pairs []learncontract.EnrollmentPair `json:"pairs"`
		}
		if !decodeInternalJSON(w, r, 128<<10, &req) {
			return
		}
		pids := make([]string, len(req.Pairs))
		cids := make([]string, len(req.Pairs))
		for i, p := range req.Pairs {
			if _, err := database.ParseUUID(strings.TrimSpace(p.ProfileID)); err != nil {
				httputil.WriteErrForRequest(w, r, http.StatusBadRequest, "invalid_profile_id", "profile_id must be a valid UUID")
				return
			}
			pids[i] = p.ProfileID
			cids[i] = p.CourseID
		}
		rows, err := app.learningRepo.EnrollmentProgressFor(r.Context(), pids, cids)
		if err != nil {
			httputil.LogAndWriteErrForRequest(w, r, err, http.StatusInternalServerError, "enrollment batch failed")
			return
		}
		out := make([]learncontract.EnrollmentProgress, len(rows))
		for i, row := range rows {
			out[i] = toEnrollmentDTO(row)
		}
		httputil.WriteJSON(w, http.StatusOK, out)
	}
}

func handleInternalCatalogCourses(app *learnApp) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if app.contentRepo == nil {
			httputil.WriteJSON(w, http.StatusOK, []learncontract.CatalogCourse{})
			return
		}
		var req struct {
			CourseIDs []string `json:"course_ids"`
		}
		if !decodeInternalJSON(w, r, 64<<10, &req) {
			return
		}
		rows, err := app.contentRepo.LearnCatalogCourses(r.Context(), req.CourseIDs)
		if err != nil {
			httputil.LogAndWriteErrForRequest(w, r, err, http.StatusInternalServerError, "catalog courses lookup failed")
			return
		}
		out := make([]learncontract.CatalogCourse, len(rows))
		for i, c := range rows {
			out[i] = learncontract.CatalogCourse{
				ID: c.ID, Title: c.Title, Summary: c.Summary,
				TopicCount: c.TopicCount, ItemCount: c.ItemCount, EstimatedHours: c.EstimatedHours,
			}
		}
		httputil.WriteJSON(w, http.StatusOK, out)
	}
}

func handleInternalAdminSummary(app *learnApp) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var out learncontract.AdminSummary
		if app.db != nil && app.db.Pool() != nil {
			courses, problems, items, err := content.QueryDashboardCatalogCounts(r.Context(), app.db.Pool())
			if err != nil {
				httputil.LogAndWriteErrForRequest(w, r, err, http.StatusInternalServerError, "catalog summary failed")
				return
			}
			out.Courses, out.Problems, out.Items = courses, problems, items
			if mailCounts, mErr := learndrip.LifecycleMailCounts7d(r.Context(), app.db.Pool()); mErr == nil {
				out.LifecycleMail7d = mailCounts
			}
		}
		httputil.WriteJSON(w, http.StatusOK, out)
	}
}

func handleInternalMCPDiscover(app *learnApp) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ProfileID string   `json:"profile_id"`
			Scopes    []string `json:"scopes"`
		}
		if !decodeInternalJSON(w, r, 16<<10, &req) {
			return
		}
		out := app.mcpServer.discover(r.Context(), req.Scopes)
		httputil.WriteJSON(w, http.StatusOK, out)
	}
}

func handleInternalMCPInvoke(app *learnApp) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Op        string         `json:"op"`
			ProfileID string         `json:"profile_id"`
			Scopes    []string       `json:"scopes"`
			Name      string         `json:"name"`
			URI       string         `json:"uri"`
			Arguments map[string]any `json:"arguments"`
		}
		if !decodeInternalJSON(w, r, 64<<10, &req) {
			return
		}
		switch req.Op {
		case "tool":
			res := app.mcpServer.callTool(r.Context(), strings.TrimSpace(req.ProfileID), req.Scopes, req.Name, req.Arguments)
			httputil.WriteJSON(w, http.StatusOK, res)
		case "resource":
			res, err := app.mcpServer.readResource(r.Context(), strings.TrimSpace(req.ProfileID), req.Scopes, req.URI)
			if err != nil {
				httputil.LogAndWriteErrForRequest(w, r, err, http.StatusInternalServerError, "resource read failed")
				return
			}
			if res == nil {
				httputil.WriteErrForRequest(w, r, http.StatusNotFound, "not_found", "resource not found")
				return
			}
			httputil.WriteJSON(w, http.StatusOK, res)
		case "prompt":
			strArgs := make(map[string]string, len(req.Arguments))
			for k, v := range req.Arguments {
				if s, ok := v.(string); ok {
					strArgs[k] = s
				}
			}
			txt := app.mcpServer.getPrompt(r.Context(), req.Name, strArgs)
			if txt == "" {
				httputil.WriteErrForRequest(w, r, http.StatusNotFound, "not_found", "prompt not found")
				return
			}
			httputil.WriteJSON(w, http.StatusOK, map[string]string{"text": txt})
		default:
			httputil.WriteErrForRequest(w, r, http.StatusBadRequest, "invalid_op", "unknown mcp op")
		}
	}
}

func handleInternalWebhook(app *learnApp) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Topic     string          `json:"topic"`
			ProfileID string          `json:"profile_id"`
			Payload   json.RawMessage `json:"payload"`
		}
		if !decodeInternalJSON(w, r, 64<<10, &req) {
			return
		}
		if strings.TrimSpace(req.Topic) == "entitlements.changed" && app.entEngine != nil {
			app.entEngine.InvalidateResolveCache(strings.TrimSpace(req.ProfileID))
			app.entEngine.InvalidatePaywallCatalog()
		}
		if app.onboardingDripWorker != nil && strings.TrimSpace(req.Topic) == domainevents.AccountCreated.Name() && strings.TrimSpace(req.ProfileID) != "" {
			app.onboardingDripWorker.Start(r.Context(), strings.TrimSpace(req.ProfileID))
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

var (
	_ = (*prep.Repository)(nil)
	_ = (*games.Repository)(nil)
	_ = (*content.Repository)(nil)
	_ = (*learning.Repository)(nil)
)
