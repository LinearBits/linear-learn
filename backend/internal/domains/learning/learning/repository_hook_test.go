package learning

import (
	"github.com/LinearBits/linear-learn/internal/entitlement"
	"github.com/LinearBits/linear-learn/internal/platform/database"
)

var (
	TestRepository = func(db *database.DB) *Repository {
		return NewRepository(db)
	}
	TestEngine = func(db *database.DB) *entitlement.Engine {
		return entitlement.NewEngine(db)
	}
)
