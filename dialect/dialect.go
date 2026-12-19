// Package dialect 定义 SQL 方言抽象与内置方言实现。
//
// 方言负责标识符引用、占位符、分页子句、列类型推断与参数上限等数据库差异。
// 新增数据库只需实现 Dialect 接口即可接入。
package dialect

import (
	"fmt"
	"reflect"
	"strings"
	"sync"

	"gitee.com/gbatis/gbatis/v2/metadata"
)

// Dialect 抽象不同数据库的 SQL 差异。
type Dialect interface {
	// Name 返回方言名（mysql / postgres / sqlite）。
	Name() string
	// Quote 给标识符加引号。
	Quote(identifier string) string
	// Placeholder 返回第 n 个占位符（n 从 1 开始）。
	Placeholder(n int) string
	// LimitClause 渲染 LIMIT / OFFSET 子句。
	LimitClause(limit, offset int) string
	// AutoIncrementClause 渲染自增列定义。
	AutoIncrementClause() string
	// ColumnType 由 Go 类型推断列类型。
	ColumnType(f *metadata.FieldMeta) string
	// SupportsReturning 判断是否支持 RETURNING 子句。
	SupportsReturning() bool
	// MaxParams 返回单条语句允许的最大占位符数量（批量写入拆批用）。
	MaxParams() int
	// DefaultValuesInsert 生成「无列插入」的语句。
	//
	// 实体只有自增主键（没有其它可插入列）时使用：
	// MySQL 用 INSERT INTO t () VALUES ()，其余用 INSERT INTO t DEFAULT VALUES。
	DefaultValuesInsert(table string) string
}

// MySQLDialect 是 MySQL 5.7+ / 8.x 方言。
type MySQLDialect struct{}

// Name 返回方言名。
func (MySQLDialect) Name() string { return "mysql" }

// Quote 使用反引号。
func (MySQLDialect) Quote(id string) string { return mysqlQuote(id) }

// Placeholder 返回 ?。
func (MySQLDialect) Placeholder(int) string { return "?" }

// LimitClause 渲染 MySQL 的 LIMIT。
func (MySQLDialect) LimitClause(limit, offset int) string {
	switch {
	case limit > 0 && offset > 0:
		return fmt.Sprintf("LIMIT %d OFFSET %d", limit, offset)
	case limit > 0:
		return fmt.Sprintf("LIMIT %d", limit)
	case offset > 0:
		return fmt.Sprintf("LIMIT 18446744073709551615 OFFSET %d", offset)
	}
	return ""
}

// AutoIncrementClause 渲染 AUTO_INCREMENT。
func (MySQLDialect) AutoIncrementClause() string { return "AUTO_INCREMENT" }

// ColumnType 推断 MySQL 列类型。
func (MySQLDialect) ColumnType(f *metadata.FieldMeta) string {
	return columnTypeFor(f, map[string]string{
		"int": "int", "int8": "tinyint", "int16": "smallint", "int32": "int", "int64": "bigint",
		"uint": "int unsigned", "uint8": "tinyint unsigned", "uint16": "smallint unsigned",
		"uint32": "int unsigned", "uint64": "bigint unsigned",
		"float32": "float", "float64": "double", "bool": "tinyint(1)",
		"string": "varchar", "bytes": "blob", "time": "datetime", "decimal": "decimal",
	})
}

// SupportsReturning 不支持 RETURNING。
func (MySQLDialect) SupportsReturning() bool { return false }

// MaxParams 返回 900（MySQL 预处理语句的安全上限）。
func (MySQLDialect) MaxParams() int { return 900 }

// DefaultValuesInsert 生成 MySQL 的无列插入语句。
func (MySQLDialect) DefaultValuesInsert(table string) string {
	return fmt.Sprintf("INSERT INTO %s () VALUES ()", mysqlQuote(table))
}

// PostgresDialect 是 PostgreSQL 方言。
type PostgresDialect struct{}

// Name 返回方言名。
func (PostgresDialect) Name() string { return "postgres" }

// Quote 使用双引号。
func (PostgresDialect) Quote(id string) string { return pgQuote(id) }

// Placeholder 返回 $n。
func (PostgresDialect) Placeholder(n int) string { return fmt.Sprintf("$%d", n) }

// LimitClause 渲染 LIMIT/OFFSET。
func (PostgresDialect) LimitClause(limit, offset int) string {
	var b strings.Builder
	if limit > 0 {
		fmt.Fprintf(&b, "LIMIT %d", limit)
	}
	if offset > 0 {
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		fmt.Fprintf(&b, "OFFSET %d", offset)
	}
	return b.String()
}

// AutoIncrementClause 渲染 SERIAL 语义（由类型推断承担）。
func (PostgresDialect) AutoIncrementClause() string { return "" }

// ColumnType 推断 PostgreSQL 列类型。
func (PostgresDialect) ColumnType(f *metadata.FieldMeta) string {
	return columnTypeFor(f, map[string]string{
		"int": "integer", "int8": "smallint", "int16": "smallint", "int32": "integer", "int64": "bigint",
		"uint": "bigint", "uint8": "smallint", "uint16": "integer", "uint32": "bigint", "uint64": "numeric",
		"float32": "real", "float64": "double precision", "bool": "boolean",
		"string": "varchar", "bytes": "bytea", "time": "timestamp", "decimal": "numeric",
	})
}

// SupportsReturning 支持 RETURNING。
func (PostgresDialect) SupportsReturning() bool { return true }

// MaxParams 返回 65535（PostgreSQL 的协议上限）。
func (PostgresDialect) MaxParams() int { return 65535 }

// DefaultValuesInsert 生成 PostgreSQL 的无列插入语句。
func (PostgresDialect) DefaultValuesInsert(table string) string {
	return fmt.Sprintf("INSERT INTO %s DEFAULT VALUES", pgQuote(table))
}

// SQLiteDialect 是 SQLite 方言。
type SQLiteDialect struct{}

// Name 返回方言名。
func (SQLiteDialect) Name() string { return "sqlite" }

// Quote 使用双引号。
func (SQLiteDialect) Quote(id string) string { return sqliteQuote(id) }

// Placeholder 返回 ?。
func (SQLiteDialect) Placeholder(int) string { return "?" }

// LimitClause 渲染 LIMIT/OFFSET。
func (SQLiteDialect) LimitClause(limit, offset int) string {
	var b strings.Builder
	if limit > 0 {
		fmt.Fprintf(&b, "LIMIT %d", limit)
	}
	if offset > 0 {
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		fmt.Fprintf(&b, "OFFSET %d", offset)
	}
	return b.String()
}

// AutoIncrementClause 渲染 AUTOINCREMENT 关键字。
func (SQLiteDialect) AutoIncrementClause() string { return "AUTOINCREMENT" }

// ColumnType 推断 SQLite 列类型。
func (SQLiteDialect) ColumnType(f *metadata.FieldMeta) string {
	return columnTypeFor(f, map[string]string{
		"int": "integer", "int8": "integer", "int16": "integer", "int32": "integer", "int64": "integer",
		"uint": "integer", "uint8": "integer", "uint16": "integer", "uint32": "integer", "uint64": "integer",
		"float32": "real", "float64": "real", "bool": "integer",
		"string": "text", "bytes": "blob", "time": "datetime", "decimal": "decimal",
	})
}

// SupportsReturning 支持 RETURNING（3.35+）。
func (SQLiteDialect) SupportsReturning() bool { return true }

// MaxParams 返回 999（SQLITE_MAX_VARIABLE_NUMBER 默认值）。
func (SQLiteDialect) MaxParams() int { return 999 }

// DefaultValuesInsert 生成 SQLite 的无列插入语句。
func (SQLiteDialect) DefaultValuesInsert(table string) string {
	return fmt.Sprintf("INSERT INTO %s DEFAULT VALUES", sqliteQuote(table))
}

// columnTypeFor 按 Go 基础类型名映射列类型，size 用于字符串长度。
func columnTypeFor(f *metadata.FieldMeta, mapping map[string]string) string {
	base := ""
	switch f.GoType.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		base = strings.ToLower(f.GoType.Kind().String())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		base = strings.ToLower(f.GoType.Kind().String())
	case reflect.Float32:
		base = "float32"
	case reflect.Float64:
		base = "float64"
	case reflect.Bool:
		base = "bool"
	case reflect.String:
		base = "string"
	case reflect.Slice, reflect.Array:
		if f.GoType.Elem().Kind() == reflect.Uint8 {
			base = "bytes"
		} else {
			base = "text"
		}
	case reflect.Struct:
		base = "time"
	default:
		base = "text"
	}
	t, ok := mapping[base]
	if !ok {
		t = "text"
	}
	if (base == "string" || base == "text") && f.HasSize && f.Size > 0 {
		return fmt.Sprintf("%s(%d)", t, f.Size)
	}
	return t
}

// 标识符引用缓存。
//
// 同一列名会被反复引用（每次 SQL 生成都要用），缓存结果可省掉
// 字符串拼接与内存分配。缓存无上限顾虑：列名集合是有限的。
var (
	mysqlQuoteCache  sync.Map // string -> string
	pgQuoteCache     sync.Map // string -> string
	sqliteQuoteCache sync.Map // string -> string
)

// mysqlQuote 返回 MySQL 风格的标识符引用（反引号）。
func mysqlQuote(id string) string {
	if v, ok := mysqlQuoteCache.Load(id); ok {
		return v.(string)
	}
	q := "`" + strings.ReplaceAll(id, "`", "``") + "`"
	mysqlQuoteCache.Store(id, q)
	return q
}

// pgQuote 返回 PostgreSQL 风格的标识符引用（双引号）。
func pgQuote(id string) string {
	if v, ok := pgQuoteCache.Load(id); ok {
		return v.(string)
	}
	q := `"` + strings.ReplaceAll(id, `"`, `""`) + `"`
	pgQuoteCache.Store(id, q)
	return q
}

// sqliteQuote 返回 SQLite 风格的标识符引用（双引号）。
func sqliteQuote(id string) string {
	if v, ok := sqliteQuoteCache.Load(id); ok {
		return v.(string)
	}
	q := `"` + strings.ReplaceAll(id, `"`, `""`) + `"`
	sqliteQuoteCache.Store(id, q)
	return q
}

// QuoteColumn 给列名加引号，支持**限定列名**（表.列 → "表"."列"）。
//
// 含括号或 * 的表达式（如 COUNT(*)、MAX(x)）原样返回。
func QuoteColumn(d Dialect, c string) string {
	trimmed := strings.TrimSpace(c)
	if strings.ContainsAny(trimmed, "()") || strings.Contains(trimmed, "*") {
		return c
	}
	if strings.Contains(trimmed, ".") {
		parts := strings.Split(trimmed, ".")
		for i, part := range parts {
			parts[i] = d.Quote(part)
		}
		return strings.Join(parts, ".")
	}
	return d.Quote(c)
}
