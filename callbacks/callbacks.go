package callbacks

import (
	"gitee.com/gbatis/gbatis"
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

func RegisterDefaultCallbacks(db *gbatis.DB, config *Config) {
	enableTransaction := func(db *gbatis.DB) bool {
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
	createCallback.Match(enableTransaction).Register("gbatis:begin_transaction", BeginTransaction)
	createCallback.Register("gbatis:before_create", BeforeCreate)
	createCallback.Register("gbatis:save_before_associations", SaveBeforeAssociations(true))
	createCallback.Register("gbatis:create", Create(config))
	createCallback.Register("gbatis:save_after_associations", SaveAfterAssociations(true))
	createCallback.Register("gbatis:after_create", AfterCreate)
	createCallback.Match(enableTransaction).Register("gbatis:commit_or_rollback_transaction", CommitOrRollbackTransaction)
	createCallback.Clauses = config.CreateClauses

	queryCallback := db.Callback().Query()
	queryCallback.Register("gbatis:query", Query)
	queryCallback.Register("gbatis:preload", Preload)
	queryCallback.Register("gbatis:after_query", AfterQuery)
	queryCallback.Clauses = config.QueryClauses

	deleteCallback := db.Callback().Delete()
	deleteCallback.Match(enableTransaction).Register("gbatis:begin_transaction", BeginTransaction)
	deleteCallback.Register("gbatis:before_delete", BeforeDelete)
	deleteCallback.Register("gbatis:delete_before_associations", DeleteBeforeAssociations)
	deleteCallback.Register("gbatis:delete", Delete(config))
	deleteCallback.Register("gbatis:after_delete", AfterDelete)
	deleteCallback.Match(enableTransaction).Register("gbatis:commit_or_rollback_transaction", CommitOrRollbackTransaction)
	deleteCallback.Clauses = config.DeleteClauses

	updateCallback := db.Callback().Update()
	updateCallback.Match(enableTransaction).Register("gbatis:begin_transaction", BeginTransaction)
	updateCallback.Register("gbatis:setup_reflect_value", SetupUpdateReflectValue)
	updateCallback.Register("gbatis:before_update", BeforeUpdate)
	updateCallback.Register("gbatis:save_before_associations", SaveBeforeAssociations(false))
	updateCallback.Register("gbatis:update", Update(config))
	updateCallback.Register("gbatis:save_after_associations", SaveAfterAssociations(false))
	updateCallback.Register("gbatis:after_update", AfterUpdate)
	updateCallback.Match(enableTransaction).Register("gbatis:commit_or_rollback_transaction", CommitOrRollbackTransaction)
	updateCallback.Clauses = config.UpdateClauses

	rowCallback := db.Callback().Row()
	rowCallback.Register("gbatis:row", RowQuery)
	rowCallback.Clauses = config.QueryClauses

	rawCallback := db.Callback().Raw()
	rawCallback.Register("gbatis:raw", RawExec)
	rawCallback.Clauses = config.QueryClauses
}
