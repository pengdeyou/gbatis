package callbacks

import (
	"gitee.com/gbatis/gbatis"
)

func BeginTransaction(db *gbatis.DB) {
	if !db.Config.SkipDefaultTransaction && db.Error == nil {
		if tx := db.Begin(); tx.Error == nil {
			db.Statement.ConnPool = tx.Statement.ConnPool
			db.InstanceSet("gbatis:started_transaction", true)
		} else if tx.Error == gbatis.ErrInvalidTransaction {
			tx.Error = nil
		} else {
			db.Error = tx.Error
		}
	}
}

func CommitOrRollbackTransaction(db *gbatis.DB) {
	if !db.Config.SkipDefaultTransaction {
		if _, ok := db.InstanceGet("gbatis:started_transaction"); ok {
			if db.Error != nil {
				db.Rollback()
			} else {
				db.Commit()
			}

			db.Statement.ConnPool = db.ConnPool
		}
	}
}
