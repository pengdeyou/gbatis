package sharding

import (
	"strings"

	"gitee.com/gobatis/gobatis"
)

func (dr *sharding) registerCallbacks(db *gobatis.DB) {
	dr.Callback().Create().Before("*").Register("gobatis:db_resolver", dr.switchSource)
	dr.Callback().Query().Before("*").Register("gobatis:db_resolver", dr.switchReplica)
	dr.Callback().Update().Before("*").Register("gobatis:db_resolver", dr.switchSource)
	dr.Callback().Delete().Before("*").Register("gobatis:db_resolver", dr.switchSource)
	dr.Callback().Row().Before("*").Register("gobatis:db_resolver", dr.switchReplica)
	dr.Callback().Raw().Before("*").Register("gobatis:db_resolver", dr.switchGuess)
}

func (dr *sharding) switchSource(db *gobatis.DB) {
	if !isTransaction(db.Statement.ConnPool) {
		db.Statement.ConnPool = dr.resolve(db.Statement, Write)
	}
}

func (dr *sharding) switchReplica(db *gobatis.DB) {
	if !isTransaction(db.Statement.ConnPool) {
		if rawSQL := db.Statement.SQL.String(); len(rawSQL) > 0 {
			dr.switchGuess(db)
		} else {
			_, locking := db.Statement.Clauses["FOR"]
			if _, ok := db.Statement.Settings.Load(writeName); ok || locking {
				db.Statement.ConnPool = dr.resolve(db.Statement, Write)
			} else {
				db.Statement.ConnPool = dr.resolve(db.Statement, Read)
			}
		}
	}
}

func (dr *sharding) switchGuess(db *gobatis.DB) {
	if !isTransaction(db.Statement.ConnPool) {
		if _, ok := db.Statement.Settings.Load(writeName); ok {
			db.Statement.ConnPool = dr.resolve(db.Statement, Write)
		} else if _, ok := db.Statement.Settings.Load(readName); ok {
			db.Statement.ConnPool = dr.resolve(db.Statement, Read)
		} else if rawSQL := strings.TrimSpace(db.Statement.SQL.String()); len(rawSQL) > 10 && strings.EqualFold(rawSQL[:6], "select") && !strings.EqualFold(rawSQL[len(rawSQL)-10:], "for update") {
			db.Statement.ConnPool = dr.resolve(db.Statement, Read)
		} else {
			db.Statement.ConnPool = dr.resolve(db.Statement, Write)
		}
	}
}

func isTransaction(connPool gobatis.ConnPool) bool {
	_, ok := connPool.(gobatis.TxCommitter)
	return ok
}
