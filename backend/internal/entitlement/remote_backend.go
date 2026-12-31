package entitlement

import (
	"context"
	"time"

	"github.com/LinearBits/linear-learn/internal/platform/entitlementkit"
)

// RemoteBackend delegates Core-owned billing catalog reads, entitlement
// resolution, allowances, meter spends, and token wallet operations over HTTP
// so an isolated Learn deployment never queries missing billing.* tables.
type RemoteBackend interface {
	CatalogSource
	Resolve(ctx context.Context, opts entitlementkit.ResolveOptions) (*entitlementkit.Resolved, error)
	HasOfferAccess(ctx context.Context, profileID, offerID string) (bool, error)
	AllowanceFor(ctx context.Context, opts entitlementkit.ResolveOptions, meterKey string, now time.Time) (entitlementkit.Allowance, bool, error)
	AllowanceOffered(ctx context.Context, opts entitlementkit.ResolveOptions, meterKey string) (bool, error)
	SpendAllowance(ctx context.Context, opts entitlementkit.ResolveOptions, meterKey string, amount int, reason, spendRef string, now time.Time) (entitlementkit.Allowance, bool, bool, error)
	MeteredBalance(ctx context.Context, ownerID, key string, limit int, now time.Time) (int, error)
	MeteredSpendWithReceipt(ctx context.Context, ownerID, key string, limit int, reason, ref string, now time.Time) (SpendReceipt, error)
	MeterChargedAt(ctx context.Context, profileID, meterKey, reason, refID string) (time.Time, bool, error)
	Refund(ctx context.Context, profileID, meterKey string, amount int, reason, refID string) (int, error)
	TokenStateFor(ctx context.Context, opts entitlementkit.ResolveOptions) (TokenState, error)
	TokenWalletFor(ctx context.Context, opts entitlementkit.ResolveOptions) (entitlementkit.TokenWallet, error)
	TokenUsageFor(ctx context.Context, profileID, periodRef string) (TokenUsage, error)
	SpendForUnlock(ctx context.Context, opts entitlementkit.ResolveOptions, actionKey, targetID string, expectedCost ...int) (TokenSpendResult, error)
	SpendForAction(ctx context.Context, opts entitlementkit.ResolveOptions, actionKey, usageRef string) (TokenSpendResult, error)
	HasTokenUnlock(ctx context.Context, profileID, targetKind, targetID string) (bool, time.Time, error)
	ListTokenUnlocks(ctx context.Context, profileID string) ([]TokenUnlock, error)
}

// WithRemoteBackend configures Engine to run in isolated service mode against
// Core Platform's HTTP entitlement/billing backend instead of a local billing DB.
func WithRemoteBackend(rb RemoteBackend) EngineOption {
	return func(e *Engine) {
		if rb == nil {
			return
		}
		e.remote = rb
		e.hasLedger = true
		e.catalogSource = rb
		if e.Registry != nil {
			e.Registry.attachCatalogSource(rb)
			e.Registry.tokenPricesAllLoader = rb.LoadTokenPricesAll
		}
	}
}
