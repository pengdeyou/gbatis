package sharding

import (
	"gitee.com/gbatis/gbatis"
	"gitee.com/gbatis/gbatis/clause"
)

// Operation specifies sharding mode
type Operation string

const (
	writeName = "gbatis:db_resolver:write"
	readName  = "gbatis:db_resolver:read"
)

// ModifyStatement modify operation mode
func (op Operation) ModifyStatement(stmt *gbatis.Statement) {
	var optName string
	if op == Write {
		optName = writeName
		stmt.Settings.Delete(readName)
	} else if op == Read {
		optName = readName
		stmt.Settings.Delete(writeName)
	}

	if optName != "" {
		stmt.Settings.Store(optName, struct{}{})
		if fc := stmt.DB.Callback().Query().Get("gbatis:db_resolver"); fc != nil {
			fc(stmt.DB)
		}
	}
}

// Build implements clause.Expression interface
func (op Operation) Build(clause.Builder) {
}

// Use specifies configuration
func Use(str string) clause.Expression {
	return using{Use: str}
}

type using struct {
	Use string
}

const usingName = "gbatis:db_resolver:using"

// ModifyStatement modify operation mode
func (u using) ModifyStatement(stmt *gbatis.Statement) {
	stmt.Clauses[usingName] = clause.Clause{Expression: u}
	if fc := stmt.DB.Callback().Query().Get("gbatis:db_resolver"); fc != nil {
		fc(stmt.DB)
	}
}

// Build implements clause.Expression interface
func (u using) Build(clause.Builder) {
}
