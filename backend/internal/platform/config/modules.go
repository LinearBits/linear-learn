package config

import sharedconfig "github.com/LinearBits/linear-bits/shared/config"

// MigrationModulesEnv returns the MIGRATION_MODULES setting when configured.
func MigrationModulesEnv() string {
	return sharedconfig.String("MIGRATION_MODULES")
}
