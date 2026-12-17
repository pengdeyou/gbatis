package query

import (
	"fmt"
	"strings"

	"gitee.com/gbatis/gbatis/v2/dialect"
)

// OptimizeCountSQL 优化 count 语句（对齐 MyBatis-Plus 的 optimizeCountSql）。
//
// 优化点：
//  1. 剥离 ORDER BY —— 统计总数时排序无意义，大表上还能避免排序开销
//  2. 无 WHERE / GROUP BY / HAVING 时，直接 `SELECT COUNT(*) FROM 表`，避免子查询包裹
//  3. 其余情况保留 `SELECT COUNT(*) FROM (...)` 的子查询形式（语义最稳）
func OptimizeCountSQL(d dialect.Dialect, sql string) string {
	trimmed := strings.TrimSpace(sql)
	upper := strings.ToUpper(trimmed)

	// 剥离 ORDER BY（含子查询里的 ORDER BY 不处理，只处理末尾的）
	stripped := stripTrailingOrderBy(trimmed)

	// 简单查询：SELECT ... FROM 表 [WHERE ...] → 直接 count
	if simple, ok := simpleCount(d, stripped); ok {
		return simple
	}

	// 复杂查询：子查询包裹
	_ = upper
	return "SELECT COUNT(*) FROM (" + stripped + ") AS gbatis_count"
}

// stripTrailingOrderBy 去掉 SQL 末尾的 ORDER BY 子句。
func stripTrailingOrderBy(sql string) string {
	upper := strings.ToUpper(sql)
	idx := lastIndexKeyword(upper, "ORDER BY")
	if idx < 0 {
		return sql
	}
	// ORDER BY 之后若还有 LIMIT，说明是分页子查询，保留原样
	after := upper[idx+len("ORDER BY"):]
	if strings.Contains(after, "LIMIT") || strings.Contains(after, "OFFSET") {
		return sql
	}
	return strings.TrimRight(sql[:idx], " \t\n\r")
}

// simpleCount 判断能否改写为简单的 COUNT(*) FROM 表。
func simpleCount(d dialect.Dialect, sql string) (string, bool) {
	upper := strings.ToUpper(sql)
	if !strings.HasPrefix(upper, "SELECT") {
		return "", false
	}
	fromIdx := indexKeyword(upper, "FROM")
	if fromIdx < 0 {
		return "", false
	}
	// 表名部分（从原串取，保持大小写；upper 与原串等长，可共用索引）
	rest := sql[fromIdx+len("FROM"):]
	trimmedRest := strings.TrimLeft(rest, " \t\n\r")
	lead := len(rest) - len(trimmedRest)
	table := trimmedRest
	// 表名后跟空白或 WHERE 结束
	end := len(table)
	for i := 0; i < len(table); i++ {
		c := table[i]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '(' {
			end = i
			break
		}
	}
	table = table[:end]
	if table == "" {
		return "", false
	}
	// 表名后紧跟 "(" 说明是子查询，不是简单表查询
	if end < len(trimmedRest) && trimmedRest[end] == '(' {
		return "", false
	}
	afterTable := upper[fromIdx+len("FROM")+lead+end:]
	// 含 JOIN / GROUP BY / HAVING / DISTINCT / UNION 等复杂结构时不改写
	for _, kw := range []string{" JOIN ", " GROUP BY ", " HAVING ", " UNION ", " INTERSECT ", " EXCEPT "} {
		if strings.Contains(" "+afterTable+" ", kw) {
			return "", false
		}
	}
	selectPart := sql[len("SELECT"):fromIdx]
	if strings.Contains(strings.ToUpper(selectPart), "DISTINCT") {
		return "", false
	}
	// WHERE 之后的条件保留
	whereIdx := indexKeyword(afterTable, "WHERE")
	var whereClause string
	if whereIdx >= 0 {
		// 用原串取 WHERE 子句，保持列名大小写
		whereClause = strings.TrimSpace(sql[fromIdx+len("FROM")+lead+end+whereIdx:])
	}
	// 表名可能已带引号，先剥离再按方言引用，避免二次加引号
	out := fmt.Sprintf("SELECT COUNT(*) FROM %s", d.Quote(unquoteIdent(table)))
	if whereClause != "" {
		out += " " + whereClause
	}
	return out, true
}

// lastIndexKeyword 查找关键字最后出现的位置。
func lastIndexKeyword(upper, keyword string) int {
	last := -1
	from := 0
	for {
		i := strings.Index(upper[from:], keyword)
		if i < 0 {
			return last
		}
		i += from
		// 确认是独立单词
		before := byte(' ')
		if i > 0 {
			before = upper[i-1]
		}
		afterIdx := i + len(keyword)
		after := byte(' ')
		if afterIdx < len(upper) {
			after = upper[afterIdx]
		}
		if !isWordByte(before) && !isWordByte(after) {
			last = i
		}
		from = i + len(keyword)
	}
}

// indexKeyword 查找关键字位置（独立单词）。
func indexKeyword(upper, keyword string) int {
	from := 0
	for {
		i := strings.Index(upper[from:], keyword)
		if i < 0 {
			return -1
		}
		i += from
		before := byte(' ')
		if i > 0 {
			before = upper[i-1]
		}
		afterIdx := i + len(keyword)
		after := byte(' ')
		if afterIdx < len(upper) {
			after = upper[afterIdx]
		}
		if !isWordByte(before) && !isWordByte(after) {
			return i
		}
		from = i + len(keyword)
	}
}

// isWordByte 判断是否单词字符。
func isWordByte(c byte) bool {
	return c == '_' || c == '$' ||
		(c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

// unquoteIdent 去掉标识符外层的引号。
func unquoteIdent(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 {
		q := s[0]
		if (q == '"' || q == '`' || q == '[') && s[len(s)-1] == q {
			return s[1 : len(s)-1]
		}
	}
	return s
}
