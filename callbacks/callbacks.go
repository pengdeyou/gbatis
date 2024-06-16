package callbacks

import (
	"gitee.com/gobatis/gobatis"
)

var (
	createClauses = []string{"INSERT", "VALUES", "ON CONFLICT"}
	queryClauses  = []string{"SELECT", "FROM", "WHERE", "GROUP BY", "ORDER BY", "LIMIT", "FOR"}
	updateClauses = []string{"UPDATE", "SET", "WHERE"}
	deleteClauses = []string{"DELETE", "FROM", "WHERE"}
)

type Config struct {
	LastInsertIDReversed bool
	CreateClauses        []string
	QueryClauses         []string
	UpdateClauses        []string
	DeleteClauses        []string
}

func RegisterDefaultCallbacks(db *gobatis.DB, config *Config) {
	enableTransaction := func(db *gobatis.DB) bool {
		return !db.SkipDefaultTransaction
	}

	if len(config.CreateClauses) == 0 {
		config.CreateClauses = createClauses
	}
	if len(config.QueryClauses) == 0 {
		config.QueryClauses = queryClauses
	}
	if len(config.DeleteClauses) == 0 {
		config.DeleteClauses = deleteClauses
	}
	if len(config.UpdateClauses) == 0 {
		config.UpdateClauses = updateClauses
	}

	createCallback := db.Callback().Create()
	createCallback.Match(enableTransaction).Register("gobatis:begin_transaction", BeginTransaction)
	createCallback.Register("gobatis:before_create", BeforeCreate)
	createCallback.Register("gobatis:save_before_associations", SaveBeforeAssociations(true))
	createCallback.Register("gobatis:create", Create(config))
	createCallback.Register("gobatis:save_after_associations", SaveAfterAssociations(true))
	createCallback.Register("gobatis:after_create", AfterCreate)
	createCallback.Match(enableTransaction).Register("gobatis:commit_or_rollback_transaction", CommitOrRollbackTransaction)
	createCallback.Clauses = config.CreateClauses

	queryCallback := db.Callback().Query()
	queryCallback.Register("gobatis:query", Query)
	queryCallback.Register("gobatis:preload", Preload)
	queryCallback.Register("gobatis:after_query", AfterQuery)
	queryCallback.Clauses = config.QueryClauses

	deleteCallback := db.Callback().Delete()
	deleteCallback.Match(enableTransaction).Register("gobatis:begin_transaction", BeginTransaction)
	deleteCallback.Register("gobatis:before_delete", BeforeDelete)
	deleteCallback.Register("gobatis:delete_before_associations", DeleteBeforeAssociations)
	deleteCallback.Register("gobatis:delete", Delete(config))
	deleteCallback.Register("gobatis:after_delete", AfterDelete)
	deleteCallback.Match(enableTransaction).Register("gobatis:commit_or_rollback_transaction", CommitOrRollbackTransaction)
	deleteCallback.Clauses = config.DeleteClauses

	updateCallback := db.Callback().Update()
	updateCallback.Match(enableTransaction).Register("gobatis:begin_transaction", BeginTransaction)
	updateCallback.Register("gobatis:setup_reflect_value", SetupUpdateReflectValue)
	updateCallback.Register("gobatis:before_update", BeforeUpdate)
	updateCallback.Register("gobatis:save_before_associations", SaveBeforeAssociations(false))
	updateCallback.Register("gobatis:update", Update(config))
	updateCallback.Register("gobatis:save_after_associations", SaveAfterAssociations(false))
	updateCallback.Register("gobatis:after_update", AfterUpdate)
	updateCallback.Match(enableTransaction).Register("gobatis:commit_or_rollback_transaction", CommitOrRollbackTransaction)
	updateCallback.Clauses = config.UpdateClauses

	rowCallback := db.Callback().Row()
	rowCallback.Register("gobatis:row", RowQuery)
	rowCallback.Clauses = config.QueryClauses

	rawCallback := db.Callback().Raw()
	rawCallback.Register("gobatis:raw", RawExec)
	rawCallback.Clauses = config.QueryClauses
}
