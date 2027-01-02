package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/LinearBits/linear-bits/shared/aispend"
	"github.com/LinearBits/linear-bits/shared/learncontract"
	"github.com/LinearBits/linear-bits/shared/learncontract/httpport"
	"github.com/LinearBits/linear-bits/shared/planaccess"
	"github.com/LinearBits/linear-learn/internal/entitlement"
	"github.com/LinearBits/linear-learn/internal/platform/database"
	"github.com/LinearBits/linear-learn/internal/platform/entitlementkit"
	"github.com/LinearBits/linear-learn/internal/platform/identitykit"
)

type authCtxKey struct{}

type requestAuthState struct {
	mu       sync.Mutex
	cookie   string
	resolved bool
	ident    *learncontract.SessionIdentity
	status   int
	msg      string
}

func withRequestAuthState(ctx context.Context, cookie string) context.Context {
	return context.WithValue(ctx, authCtxKey{}, &requestAuthState{
		cookie: strings.TrimSpace(cookie),
	})
}

func authStateFromContext(ctx context.Context) *requestAuthState {
	if ctx == nil {
		return nil
	}
	st, _ := ctx.Value(authCtxKey{}).(*requestAuthState)
	return st
}

// corePorts adapts a Core Platform HTTP client to Learn's identity, billing,
// entitlement, profile, audit, mail-preference, and AI-spend ports.
type corePorts struct {
	client *httpport.Client
	db     *database.DB
}

func newCorePorts(client *httpport.Client, db *database.DB) *corePorts {
	return &corePorts{client: client, db: db}
}

var (
	_ identitykit.Authenticator  = (*corePorts)(nil)
	_ entitlement.RemoteBackend  = (*corePorts)(nil)
	_ aispend.IdempotentAccountReservationLedger = (*corePorts)(nil)
)

func (c *corePorts) resolveSessionCached(ctx context.Context, st *requestAuthState, cookie string) (*learncontract.SessionIdentity, int, string) {
	if st != nil {
		st.mu.Lock()
		defer st.mu.Unlock()
		if st.resolved && st.cookie == cookie {
			return st.ident, st.status, st.msg
		}
	}
	if c == nil || c.client == nil {
		return nil, http.StatusServiceUnavailable, "authentication service unavailable"
	}
	ident, status, msg, err := c.client.ResolveSession(ctx, cookie)
	if err != nil {
		ident, status, msg = nil, http.StatusServiceUnavailable, "authentication service unavailable"
	} else if status != 0 || ident == nil || strings.TrimSpace(ident.ProfileID) == "" {
		if status == 0 {
			status = http.StatusUnauthorized
			msg = "unauthorized"
		}
		ident = nil
	}
	if st != nil {
		st.cookie = cookie
		st.resolved = true
		st.ident = ident
		st.status = status
		st.msg = msg
	}
	return ident, status, msg
}

func (c *corePorts) ProfileFromRequest(ctx context.Context, r *http.Request) (*identitykit.Profile, int, string) {
	if r == nil {
		return nil, http.StatusUnauthorized, "unauthorized"
	}
	cookie := strings.TrimSpace(r.Header.Get("Cookie"))
	if cookie == "" {
		return nil, http.StatusUnauthorized, "missing session"
	}
	ident, status, msg := c.resolveSessionCached(ctx, authStateFromContext(ctx), cookie)
	if status != 0 || ident == nil {
		return nil, status, msg
	}
	if code, deny := ident.AccessDenied(); code != 0 {
		return nil, code, deny
	}
	if ident.IsImpersonating && r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
		return nil, http.StatusForbidden, "impersonation session is read-only"
	}
	return profileFromIdentity(ident), 0, ""
}

// IsImpersonating reports whether the current request runs under an admin
// impersonation session (enforced read-only across GET endpoints like daily-challenge).
func (c *corePorts) IsImpersonating(ctx context.Context) bool {
	if st := authStateFromContext(ctx); st != nil && st.resolved && st.ident != nil {
		return st.ident.IsImpersonating
	}
	return false
}

func profileFromIdentity(ident *learncontract.SessionIdentity) *identitykit.Profile {
	if ident == nil {
		return nil
	}
	accountStatus := "active"
	if ident.IsSuspended {
		accountStatus = "suspended"
	}
	var verifiedAt *time.Time
	if ident.EmailVerified {
		t := ident.SignedInAt
		if t.IsZero() {
			t = time.Now().UTC()
		}
		verifiedAt = &t
	}
	subStatus := ""
	if strings.TrimSpace(ident.PlanID) != "" && strings.TrimSpace(ident.PlanID) != planaccess.PlanFree {
		subStatus = "active"
	}
	return &identitykit.Profile{
		ID:                 ident.ProfileID,
		DisplayName:        ident.DisplayName,
		Email:              ident.Email,
		IsAdmin:            ident.IsAdmin,
		IsTest:             ident.IsTest,
		AdminRole:          ident.AdminRole,
		AdminModules:       ident.AdminModules,
		EmailVerifiedAt:    verifiedAt,
		IsAnonymous:        ident.IsAnonymous,
		PlanID:             ident.PlanID,
		SubscriptionStatus: subStatus,
		AccountStatus:      accountStatus,
	}
}

func (c *corePorts) ReserveAccountReservation(ctx context.Context, account string, day time.Time, cost float64, ceiling int64) (string, error) {
	return c.client.ReserveAccountReservation(ctx, account, day, cost, ceiling)
}

func (c *corePorts) SettleAccountReservation(ctx context.Context, id string, cost float64, known bool) error {
	return c.client.SettleAccountReservation(ctx, id, cost, known)
}

// --- entitlement.CatalogSource + entitlement.RemoteBackend ---

func (c *corePorts) LoadCatalog(ctx context.Context, includeInactive bool) (*entitlementkit.CatalogSnapshot, error) {
	dto, err := c.client.LoadCatalog(ctx, includeInactive)
	if err != nil || dto == nil {
		return nil, err
	}
	raw, err := json.Marshal(dto)
	if err != nil {
		return nil, err
	}
	var snap entitlementkit.CatalogSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return nil, err
	}
	return &snap, nil
}

func (c *corePorts) LoadTokenPricesAll(ctx context.Context) ([]entitlement.TokenPrice, error) {
	rows, err := c.client.LoadTokenPricesAll(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]entitlement.TokenPrice, len(rows))
	for i, r := range rows {
		out[i] = entitlement.TokenPrice{
			ActionKey: r.ActionKey, TargetKind: r.TargetKind, Cost: r.Cost,
			DisplayName: r.DisplayName, Description: r.Description, Active: r.Active,
		}
	}
	return out, nil
}

func (c *corePorts) EntitlementKind(ctx context.Context, _ database.DBTX, key string) (string, bool, error) {
	snap, err := c.LoadCatalog(ctx, false)
	if err != nil || snap == nil {
		return "", false, err
	}
	def, ok := snap.Entitlements[key]
	return def.Kind, ok, nil
}

func (c *corePorts) EntitlementKinds(ctx context.Context, _ database.DBTX, keys []string) (map[string]string, error) {
	snap, err := c.LoadCatalog(ctx, false)
	if err != nil || snap == nil {
		return nil, err
	}
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		if def, ok := snap.Entitlements[k]; ok {
			out[k] = def.Kind
		}
	}
	return out, nil
}

func (c *corePorts) OfferKind(ctx context.Context, _ database.DBTX, offerID string) (string, bool, error) {
	snap, err := c.LoadCatalog(ctx, false)
	if err != nil || snap == nil {
		return "", false, err
	}
	of, ok := snap.Offers[offerID]
	return of.Kind, ok, nil
}

func (c *corePorts) AllTokenPriceActionKeys(ctx context.Context, _ database.DBTX) ([]string, error) {
	return c.client.AllTokenPriceActionKeys(ctx)
}

func toContractOpts(opts entitlementkit.ResolveOptions) learncontract.EntitlementResolveOptions {
	return learncontract.EntitlementResolveOptions{
		ProfileID:          opts.ProfileID,
		PlanID:             opts.PlanID,
		SubscriptionStatus: opts.SubscriptionStatus,
		CurrentPeriodEnd:   opts.CurrentPeriodEnd,
		IsAdmin:            opts.IsAdmin,
	}
}

func (c *corePorts) Resolve(ctx context.Context, opts entitlementkit.ResolveOptions) (*entitlementkit.Resolved, error) {
	dto, err := c.client.ResolveEntitlement(ctx, toContractOpts(opts))
	if err != nil || dto == nil {
		return nil, err
	}
	return &entitlementkit.Resolved{
		EffectivePlan:  dto.EffectivePlan,
		Flags:          dto.Flags,
		Limits:         dto.Limits,
		Content:        dto.Content,
		EarliestExpiry: dto.EarliestExpiry,
	}, nil
}

func (c *corePorts) HasOfferAccess(ctx context.Context, profileID, offerID string) (bool, error) {
	return c.client.HasOfferAccess(ctx, profileID, offerID)
}

func fromContractAllowance(a learncontract.EntitlementAllowanceDTO) entitlementkit.Allowance {
	return entitlementkit.Allowance{
		Key:       a.Key,
		Unlimited: a.Unlimited,
		Limit:     a.Limit,
		Remaining: a.Remaining,
		Period:    a.Period,
		ResetsAt:  a.ResetsAt,
		ChargedAt: a.ChargedAt,
		Replayed:  a.Replayed,
	}
}

func (c *corePorts) AllowanceFor(ctx context.Context, opts entitlementkit.ResolveOptions, meterKey string, now time.Time) (entitlementkit.Allowance, bool, error) {
	a, known, err := c.client.AllowanceFor(ctx, toContractOpts(opts), meterKey, now)
	if errors.Is(err, httpport.ErrRemoteEntitlementUnavailable) {
		return entitlementkit.Allowance{}, false, entitlementkit.ErrAllowanceUnavailable
	}
	return fromContractAllowance(a), known, err
}

func (c *corePorts) AllowanceOffered(ctx context.Context, opts entitlementkit.ResolveOptions, meterKey string) (bool, error) {
	offered, err := c.client.AllowanceOffered(ctx, toContractOpts(opts), meterKey)
	if errors.Is(err, httpport.ErrRemoteEntitlementUnavailable) {
		return false, entitlementkit.ErrAllowanceUnavailable
	}
	return offered, err
}

func (c *corePorts) SpendAllowance(ctx context.Context, opts entitlementkit.ResolveOptions, meterKey string, amount int, reason, spendRef string, now time.Time) (entitlementkit.Allowance, bool, bool, error) {
	a, allowed, known, err := c.client.SpendAllowance(ctx, toContractOpts(opts), meterKey, amount, reason, spendRef, now)
	if errors.Is(err, httpport.ErrRemoteEntitlementUnavailable) {
		return entitlementkit.Allowance{}, false, false, entitlementkit.ErrAllowanceUnavailable
	}
	return fromContractAllowance(a), allowed, known, err
}

func (c *corePorts) MeteredBalance(ctx context.Context, ownerID, key string, limit int, now time.Time) (int, error) {
	return c.client.MeteredBalance(ctx, ownerID, key, limit, now)
}

func (c *corePorts) MeteredSpendWithReceipt(ctx context.Context, ownerID, key string, limit int, reason, ref string, now time.Time) (entitlement.SpendReceipt, error) {
	r, err := c.client.MeteredSpendWithReceipt(ctx, ownerID, key, limit, reason, ref, now)
	return entitlement.SpendReceipt{OK: r.OK, Balance: r.Balance, ChargedAt: r.ChargedAt, Replayed: r.Replayed}, err
}

func (c *corePorts) MeterChargedAt(ctx context.Context, profileID, meterKey, reason, refID string) (time.Time, bool, error) {
	return c.client.MeterChargedAt(ctx, profileID, meterKey, reason, refID)
}

func (c *corePorts) Refund(ctx context.Context, profileID, meterKey string, amount int, reason, refID string) (int, error) {
	return c.client.RefundMeter(ctx, profileID, meterKey, amount, reason, refID)
}

func fromTokenStateDTO(s learncontract.TokenStateDTO) entitlement.TokenState {
	return entitlement.TokenState{
		Balance: s.Balance, Allowance: s.Allowance, Cap: s.Cap,
		PeriodRef: s.PeriodRef, PeriodEnd: s.PeriodEnd, Unlimited: s.Unlimited,
	}
}

func fromTokenSpendDTO(r learncontract.TokenSpendResultDTO) entitlement.TokenSpendResult {
	return entitlement.TokenSpendResult{
		Unlimited: r.Unlimited, AlreadyUnlocked: r.AlreadyUnlocked, Balance: r.Balance,
		Cost: r.Cost, Allowance: r.Allowance, PeriodEnd: r.PeriodEnd,
		ChargedAt: r.ChargedAt, ExpiresAt: r.ExpiresAt,
	}
}

func mapRemoteTokenErr(err error) error {
	if err == nil {
		return nil
	}
	var se *learncontract.StatusError
	if !errors.As(err, &se) {
		return err
	}
	switch se.Code {
	case "token_action_unknown":
		return entitlement.ErrTokenActionUnknown
	case "insufficient_tokens":
		return entitlement.ErrInsufficientTokens
	case "token_action_not_unlock":
		return entitlement.ErrTokenActionNotUnlock
	case "token_action_not_usage":
		return entitlement.ErrTokenActionNotUsage
	case "token_price_changed":
		return entitlement.ErrTokenPriceChanged
	case "token_expected_cost_invalid":
		return entitlement.ErrTokenExpectedCostInvalid
	case "token_unlock_revoked":
		return entitlement.ErrTokenUnlockRevoked
	default:
		return err
	}
}

func (c *corePorts) TokenStateFor(ctx context.Context, opts entitlementkit.ResolveOptions) (entitlement.TokenState, error) {
	s, err := c.client.TokenStateFor(ctx, toContractOpts(opts))
	return fromTokenStateDTO(s), err
}

func (c *corePorts) TokenWalletFor(ctx context.Context, opts entitlementkit.ResolveOptions) (entitlementkit.TokenWallet, error) {
	w, err := c.client.TokenWalletFor(ctx, toContractOpts(opts))
	if err != nil {
		return entitlementkit.TokenWallet{}, err
	}
	out := entitlementkit.TokenWallet{
		State:   fromTokenStateDTO(w.State),
		Unlocks: make([]entitlement.TokenUnlock, len(w.Unlocks)),
	}
	for i, u := range w.Unlocks {
		out.Unlocks[i] = entitlement.TokenUnlock{
			ActionKey: u.ActionKey, TargetKind: u.TargetKind, TargetID: u.TargetID, ExpiresAt: u.ExpiresAt,
		}
	}
	if w.Usage != nil {
		actions := make([]entitlementkit.TokenUsageAction, len(w.Usage.Actions))
		for i, ac := range w.Usage.Actions {
			actions[i] = entitlementkit.TokenUsageAction{ActionKey: ac.ActionKey, Count: ac.Count, Tokens: ac.Tokens}
		}
		out.Usage = &entitlementkit.TokenUsage{Spent: w.Usage.Spent, FirstSpendAt: w.Usage.FirstSpendAt, Actions: actions}
	}
	return out, nil
}

func (c *corePorts) TokenUsageFor(ctx context.Context, profileID, periodRef string) (entitlement.TokenUsage, error) {
	u, err := c.client.TokenUsageFor(ctx, profileID, periodRef)
	if err != nil {
		return entitlement.TokenUsage{}, err
	}
	actions := make([]entitlementkit.TokenUsageAction, len(u.Actions))
	for i, ac := range u.Actions {
		actions[i] = entitlementkit.TokenUsageAction{ActionKey: ac.ActionKey, Count: ac.Count, Tokens: ac.Tokens}
	}
	return entitlement.TokenUsage{Spent: u.Spent, FirstSpendAt: u.FirstSpendAt, Actions: actions}, nil
}

func (c *corePorts) SpendForUnlock(ctx context.Context, opts entitlementkit.ResolveOptions, actionKey, targetID string, expectedCost ...int) (entitlement.TokenSpendResult, error) {
	var exp *int
	if len(expectedCost) > 0 {
		v := expectedCost[0]
		exp = &v
	}
	res, err := c.client.SpendForUnlock(ctx, toContractOpts(opts), actionKey, targetID, exp)
	return fromTokenSpendDTO(res), mapRemoteTokenErr(err)
}

func (c *corePorts) SpendForAction(ctx context.Context, opts entitlementkit.ResolveOptions, actionKey, usageRef string) (entitlement.TokenSpendResult, error) {
	res, err := c.client.SpendForAction(ctx, toContractOpts(opts), actionKey, usageRef)
	return fromTokenSpendDTO(res), mapRemoteTokenErr(err)
}

func (c *corePorts) HasTokenUnlock(ctx context.Context, profileID, targetKind, targetID string) (bool, time.Time, error) {
	return c.client.HasTokenUnlock(ctx, profileID, targetKind, targetID)
}

func (c *corePorts) ListTokenUnlocks(ctx context.Context, profileID string) ([]entitlement.TokenUnlock, error) {
	rows, err := c.client.ListTokenUnlocks(ctx, profileID)
	if err != nil {
		return nil, err
	}
	out := make([]entitlement.TokenUnlock, len(rows))
	for i, r := range rows {
		out[i] = entitlement.TokenUnlock{
			ActionKey: r.ActionKey, TargetKind: r.TargetKind, TargetID: r.TargetID, ExpiresAt: r.ExpiresAt,
		}
	}
	return out, nil
}
