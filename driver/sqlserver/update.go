package sqlserver

import (
	"gitee.com/gbatis/gbatis"
	"gitee.com/gbatis/gbatis/callbacks"
)

var updateFunc = callbacks.Update(&callbacks.Config{
	UpdateClauses: []string{"UPDATE", "SET", "RETURNING", "FROM", "WHERE"},
})

func Update(db *gbatis.DB) {
	if db.Statement.Schema != nil && db.Statement.Schema.PrioritizedPrimaryField != nil && db.Statement.Schema.PrioritizedPrimaryField.AutoIncrement {
		db.Statement.Omits = append(db.Statement.Omits, db.Statement.Schema.PrioritizedPrimaryField.DBName)
	}

	updateFunc(db)
}
