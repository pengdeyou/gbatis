// ==========================================
// gbatis Cross-Dialect Helpers (v1.0.30+)
// ==========================================
// 跨方言 SQL 生成: 业务侧不感知方言, 自动转 LIMIT/OFFSET/INSERT IGNORE/UPSERT 等
//
// 用法:
//
//   // 业务侧只写方言无关调用
//   clause := gbatis.LimitOffset(10, 20)
//   db.Clauses(clause).Find(&users)
//
//   upsert := gbatis.Upsert("users", []string{"id"}, []string{"name","email"}, map[string]interface{}{
//       "id": 1, "name": "alice", "email": "alice@x.com",
//   })
//   db.Exec(upsert.SQL, upsert.Args...)
//
// 支持方言:
//   - mysql / oceanbase
//   - postgres / gaussdb / kingbase
//   - sqlite (用于测试)

package gbatis

import (
	"fmt"
	"strings"

	"gitee.com/gbatis/gbatis/clause"
)

// DialectName 方言名
type DialectName string

const (
	DialectMySQL    DialectName = "mysql"
	DialectOceanBase DialectName = "oceanbase"
	DialectPostgres DialectName = "postgres"
	DialectGaussDB  DialectName = "gaussdb"
	DialectKingbase DialectName = "kingbase"
	DialectSQLite   DialectName = "sqlite"
)

// DetectDialect 从 db 推断方言
func DetectDialect(db *DB) DialectName {
	if db == nil || db.Dialector == nil {
		return ""
	}
	name := db.Dialector.Name()
	switch DialectName(name) {
	case DialectMySQL, DialectOceanBase, DialectPostgres, DialectGaussDB, DialectKingbase, DialectSQLite:
		return DialectName(name)
	}
	return DialectName(name)
}

// ============== LIMIT / OFFSET ==============

// LimitOffsetClause 跨方言 LIMIT/OFFSET
//
// MySQL: LIMIT offset, count  (或 LIMIT count OFFSET offset)
// Postgres: LIMIT count OFFSET offset
// SQLite: LIMIT count OFFSET offset
type LimitOffsetClause struct {
	Limit  int
	Offset int
}

// LimitOffset 构造
func LimitOffset(limit, offset int) LimitOffsetClause {
	return LimitOffsetClause{Limit: limit, Offset: offset}
}

// Name clause 名称
func (l LimitOffsetClause) Name() string { return "LIMIT_OFFSET" }

// Build 生成 SQL
func (l LimitOffsetClause) Build(builder clause.Builder) {
	dialect := ""
	if d := currentDialect.Load(); d != nil {
		dialect = *d
	}
	switch DialectName(dialect) {
	case DialectMySQL, DialectOceanBase:
		if l.Offset > 0 {
			fmt.Fprintf(stringBuilder{builder}, "LIMIT %d, %d", l.Offset, l.Limit)
		} else {
			fmt.Fprintf(stringBuilder{builder}, "LIMIT %d", l.Limit)
		}
	default:
		// postgres / sqlite
		fmt.Fprintf(stringBuilder{builder}, "LIMIT %d", l.Limit)
		if l.Offset > 0 {
			fmt.Fprintf(stringBuilder{builder}, " OFFSET %d", l.Offset)
		}
	}
}

// stringBuilder 把 io.Writer 适配到 clause.Builder
type stringBuilder struct{ b clause.Builder }

func (s stringBuilder) Write(p []byte) (int, error) {
	s.b.WriteString(string(p))
	return len(p), nil
}

// MergeClause
func (l LimitOffsetClause) MergeClause(c *clause.Clause) {
	c.Expression = l
}

// currentDialect 通过 db 注入的全局方言 (helper 用)
var currentDialect dialectStore

type dialectStore struct {
	Load func() *string
}

// SetCurrentDialect 设置当前方言 (业务侧在 db.Use() 后调用)
func SetCurrentDialect(d DialectName) {
	currentDialect.Load = func() *string {
		s := string(d)
		return &s
	}
}

// ============== INSERT IGNORE ==============

// InsertIgnoreClause 跨方言 INSERT IGNORE
//
// MySQL: INSERT IGNORE INTO ...
// Postgres: INSERT INTO ... ON CONFLICT DO NOTHING
// SQLite: INSERT OR IGNORE INTO ...
type InsertIgnoreClause struct {
	Table  string
	Cols   []string
	Values [][]interface{}
	// PG 模式需要冲突目标列
	ConflictTarget []string
}

// InsertIgnore 构造
func InsertIgnore(table string, cols []string, values [][]interface{}) InsertIgnoreClause {
	return InsertIgnoreClause{Table: table, Cols: cols, Values: values}
}

// ToSQL 生成方言 SQL
func (i InsertIgnoreClause) ToSQL(d DialectName) (string, []interface{}) {
	ph := make([]string, len(i.Cols))
	for k := range ph {
		ph[k] = "?"
	}

	switch d {
	case DialectMySQL, DialectOceanBase:
		phRows := make([]string, len(i.Values))
		for r := range i.Values {
			phRows[r] = "(" + strings.Join(ph, ",") + ")"
		}
		sql := fmt.Sprintf("INSERT IGNORE INTO %s (%s) VALUES %s",
			i.Table, strings.Join(i.Cols, ","), strings.Join(phRows, ","))
		args := flattenArgs(i.Values)
		return sql, args
	case DialectPostgres, DialectGaussDB, DialectKingbase:
		phRows := make([]string, len(i.Values))
		for r := range i.Values {
			phRows[r] = "(" + strings.Join(ph, ",") + ")"
		}
		conflict := strings.Join(i.ConflictTarget, ",")
		if conflict == "" {
			conflict = strings.Join(i.Cols, ",")
		}
		sql := fmt.Sprintf("INSERT INTO %s (%s) VALUES %s ON CONFLICT (%s) DO NOTHING",
			i.Table, strings.Join(i.Cols, ","), strings.Join(phRows, ","), conflict)
		args := flattenArgs(i.Values)
		return sql, args
	case DialectSQLite:
		phRows := make([]string, len(i.Values))
		for r := range i.Values {
			phRows[r] = "(" + strings.Join(ph, ",") + ")"
		}
		sql := fmt.Sprintf("INSERT OR IGNORE INTO %s (%s) VALUES %s",
			i.Table, strings.Join(i.Cols, ","), strings.Join(phRows, ","))
		args := flattenArgs(i.Values)
		return sql, args
	default:
		return "", nil
	}
}

// ============== UPSERT ==============

// UpsertClause 跨方言 UPSERT
//
// MySQL: INSERT ... ON DUPLICATE KEY UPDATE
// Postgres: INSERT ... ON CONFLICT (...) DO UPDATE SET
// SQLite: INSERT ... ON CONFLICT (...) DO UPDATE SET
type UpsertClause struct {
	Table          string
	ConflictTarget []string                  // 冲突键
	UpdateCols     []string                  // 冲突时更新这些列
	Cols           []string                  // 插入列
	Values         [][]interface{}           // 多行
}

// Upsert 构造
func Upsert(table string, conflictTarget, updateCols, cols []string, values [][]interface{}) UpsertClause {
	return UpsertClause{
		Table:          table,
		ConflictTarget: conflictTarget,
		UpdateCols:     updateCols,
		Cols:           cols,
		Values:         values,
	}
}

// ToSQL
func (u UpsertClause) ToSQL(d DialectName) (string, []interface{}) {
	ph := make([]string, len(u.Cols))
	for k := range ph {
		ph[k] = "?"
	}
	phRows := make([]string, len(u.Values))
	for r := range u.Values {
		phRows[r] = "(" + strings.Join(ph, ",") + ")"
	}

	switch d {
	case DialectMySQL, DialectOceanBase:
		updates := make([]string, len(u.UpdateCols))
		for i, c := range u.UpdateCols {
			updates[i] = fmt.Sprintf("%s = VALUES(%s)", c, c)
		}
		sql := fmt.Sprintf("INSERT INTO %s (%s) VALUES %s ON DUPLICATE KEY UPDATE %s",
			u.Table,
			strings.Join(u.Cols, ","),
			strings.Join(phRows, ","),
			strings.Join(updates, ","),
		)
		return sql, flattenArgs(u.Values)

	case DialectPostgres, DialectGaussDB, DialectKingbase, DialectSQLite:
		updates := make([]string, len(u.UpdateCols))
		for i, c := range u.UpdateCols {
			updates[i] = fmt.Sprintf("%s = EXCLUDED.%s", c, c)
		}
		sql := fmt.Sprintf(`INSERT INTO %s (%s) VALUES %s ON CONFLICT (%s) DO UPDATE SET %s`,
			u.Table,
			strings.Join(u.Cols, ","),
			strings.Join(phRows, ","),
			strings.Join(u.ConflictTarget, ","),
			strings.Join(updates, ","),
		)
		return sql, flattenArgs(u.Values)
	default:
		return "", nil
	}
}

// ============== NOW() 跨方言 ==============

// NowExpr 跨方言当前时间
//
// MySQL: NOW()
// Postgres: NOW()
// SQLite: CURRENT_TIMESTAMP
func NowExpr(d DialectName) string {
	switch d {
	case DialectSQLite:
		return "CURRENT_TIMESTAMP"
	default:
		return "NOW()"
	}
}

// ============== TRUE/FALSE 跨方言 ==============

// BoolExpr 跨方言 boolean literal
func BoolExpr(d DialectName, v bool) string {
	if v {
		switch d {
		case DialectSQLite:
			return "1"
		default:
			return "TRUE"
		}
	}
	switch d {
	case DialectSQLite:
		return "0"
	default:
		return "FALSE"
	}
}

// ============== helper ==============

func flattenArgs(values [][]interface{}) []interface{} {
	var out []interface{}
	for _, row := range values {
		out = append(out, row...)
	}
	return out
}