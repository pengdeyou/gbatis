package callbacks

import (
	"gitee.com/gobatis/gobatis"
)

func BeginTransaction(db *gobatis.DB) {
	if !db.Config.SkipDefaultTransaction && db.Error == nil {
		if tx := db.Begin(); tx.Error == nil {
			db.Statement.ConnPool = tx.Statement.ConnPool
			db.InstanceSet("gobatis:started_transaction", true)
		} else if tx.Error == gobatis.ErrInvalidTransaction {
			tx.Error = nil
		} else {
			db.Error = tx.Error
		}
	}
}

func CommitOrRollbackTransaction(db *gobatis.DB) {
	if !db.Config.SkipDefaultTransaction {
		if _, ok := db.InstanceGet("gobatis:started_transaction"); ok {
			if db.Error != nil {
				db.Rollback()
			} else {
				db.Commit()
			}

			db.Statement.ConnPool = db.ConnPool
		}
	}
}
