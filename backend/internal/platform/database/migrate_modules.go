package database

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/LinearBits/linear-bits/shared/migrate"
	"github.com/LinearBits/linear-learn/internal/platform/config"
)

// ResolveLearnModules parses a MIGRATION_MODULES specifier, defaulting to LearnModules.
func ResolveLearnModules(spec string) ([]string, error) {
	trimmed := strings.TrimSpace(spec)
	if trimmed == "" {
		return migrate.LearnModules(), nil
	}
	return migrate.ParseModules(trimmed)
}

// MigrateLearnWithApproval applies migrations selected by MIGRATION_MODULES (or LearnModules by default).
func MigrateLearnWithApproval(ctx context.Context, pool *pgxpool.Pool, approval MigrationApproval) error {
	mods, err := ResolveLearnModules(config.MigrationModulesEnv())
	if err != nil {
		return err
	}
	return MigrateModules(ctx, pool, approval, mods)
}
