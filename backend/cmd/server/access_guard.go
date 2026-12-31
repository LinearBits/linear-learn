package main

import (
	"fmt"
	"net/http"

	"github.com/LinearBits/linear-bits/shared/httproute"
	"github.com/LinearBits/linear-bits/shared/httputil"
	"github.com/LinearBits/linear-learn/internal/entitlement"
	"github.com/LinearBits/linear-learn/internal/platform/config"
	"github.com/LinearBits/linear-learn/internal/platform/entitlementkit"
	"github.com/LinearBits/linear-learn/internal/platform/identitykit"
)

const staffDenied = "admin required"

func requireRunCeiling(cfg config.Config, h interface{ RunCeilingArmed() bool }) error {
	if cfg.Env.Production && !h.RunCeilingArmed() {
		return fmt.Errorf("learning: run ceilings have no mint store; refusing to start in production")
	}
	return nil
}

func learnAccessGuard(auth identitykit.Authenticator, engine func() *entitlement.Engine) httproute.AccessGuard {
	return func(route httproute.Route) func(http.Handler) http.Handler {
		var guards []func(http.Handler) http.Handler
		switch route.Options.Access {
		case httproute.Staff:
			guards = append(guards, staffGuard(auth, route.Options.Denied))
		case httproute.User:
			guards = append(guards, sessionGuard(auth, true))
		case httproute.Guest:
			guards = append(guards, sessionGuard(auth, false))
		}
		if route.Options.RequiresEntitlement() {
			guards = append(guards, entitlementGuard(auth, engine, route.Options))
		}
		switch len(guards) {
		case 0:
			return nil
		case 1:
			return guards[0]
		}
		return func(next http.Handler) http.Handler {
			for i := len(guards) - 1; i >= 0; i-- {
				next = guards[i](next)
			}
			return next
		}
	}
}

func staffGuard(auth identitykit.Authenticator, denied string) func(http.Handler) http.Handler {
	if denied == "" {
		denied = staffDenied
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if auth == nil {
				httputil.WriteErr(w, http.StatusUnauthorized, "auth unavailable")
				return
			}
			p, code, msg := auth.ProfileFromRequest(r.Context(), r)
			if code != 0 {
				httputil.WriteErr(w, code, msg)
				return
			}
			if p == nil || p.IsAnonymous {
				httputil.WriteErr(w, http.StatusUnauthorized, "sign in required")
				return
			}
			if !p.HasAdminPanelAccess() {
				httputil.WriteErr(w, http.StatusForbidden, denied)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func sessionGuard(auth identitykit.Authenticator, account bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if auth == nil {
				httputil.WriteErr(w, http.StatusUnauthorized, "auth unavailable")
				return
			}
			p, code, msg := auth.ProfileFromRequest(r.Context(), r)
			if code != 0 {
				httputil.WriteErr(w, code, msg)
				return
			}
			if p == nil || (account && p.IsAnonymous) {
				httputil.WriteErr(w, http.StatusUnauthorized, "sign in required")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func entitlementGuard(
	auth identitykit.Authenticator, engine func() *entitlement.Engine, opts httproute.Options,
) func(http.Handler) http.Handler {
	if opts.Entitlement != entitlementkit.FlagPersonalization {
		panic(fmt.Sprintf("learn: no guard enforces entitlement %q", opts.Entitlement))
	}
	if engine == nil {
		engine = func() *entitlement.Engine { return nil }
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ents := engine()
			active, known := entitlement.FreeLearningPolicyState(r.Context(), ents)
			if !known {
				httputil.WriteErr(w, http.StatusServiceUnavailable, "entitlements temporarily unavailable")
				return
			}
			if !active {
				next.ServeHTTP(w, r)
				return
			}
			if auth == nil {
				httputil.WriteErr(w, http.StatusUnauthorized, "missing session")
				return
			}
			p, code, message := auth.ProfileFromRequest(r.Context(), r)
			if code != 0 {
				httputil.WriteErr(w, code, message)
				return
			}
			if p == nil || p.IsAnonymous {
				httputil.WriteErr(w, http.StatusUnauthorized, "sign in required")
				return
			}
			resolve := entitlementkit.ResolveOptions{
				ProfileID: p.ID, PlanID: p.PlanID, SubscriptionStatus: p.SubscriptionStatus,
				CurrentPeriodEnd: p.CurrentPeriodEnd, IsAdmin: p.HasStaffEntitlements(),
			}
			code, message = entitlement.Require(r.Context(), ents, resolve, opts.Entitlement)
			if code == http.StatusServiceUnavailable {
				httputil.WriteErr(w, code, message)
				return
			}
			if opts.PaidOperation != "" {
				switch paid, _ := entitlement.RequirePaidPlan(r.Context(), ents, resolve); paid {
				case http.StatusServiceUnavailable:
					httputil.WriteErr(w, http.StatusServiceUnavailable, "entitlements temporarily unavailable")
					return
				case http.StatusPaymentRequired:
					code, message = http.StatusPaymentRequired, opts.PaidOperation
				}
			}
			if code == http.StatusPaymentRequired && opts.Allowance != "" {
				offered, err := ents.AllowanceOffered(r.Context(), resolve, opts.Allowance)
				if err != nil {
					httputil.LogAndWriteErrForRequest(w, r, err, http.StatusServiceUnavailable, "entitlements temporarily unavailable")
					return
				}
				if offered {
					code = 0
				}
			}
			if code != 0 {
				httputil.WriteErr(w, code, message)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
