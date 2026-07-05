// ==========================================
// Raw SQL 扫描 API (v1.0.28+)
// ==========================================
//
// 业务侧写裸 SQL, 但仍然享受 baseMapper 的所有 plugin 增强:
//   - DataScopePlugin (org_id / tenant_id 自动加 WHERE)
//   - DeptScopePlugin (dept_id / created_by 自动加 WHERE)
//   - 全局 AutoCtx 自动注入 ctx
//   - ext 可观测性 (慢查询 / trace id)
//
// 用法 (4 个 API):
//
//   // 1. 单行扫描
//   user, db := baseMapper.RawScan[User]("SELECT * FROM users WHERE id = ?", []any{42})
//
//   // 2. 多行扫描
//   list, db := baseMapper.RawScanList[Order](`
//       SELECT * FROM orders WHERE status = ? AND amount > ?
//   `, []any{1, 1000})
//
//   // 3. 统计
//   count, db := baseMapper.RawCount("SELECT COUNT(*) FROM orders WHERE ?", []any{...})
//
//   // 4. 分页 (业务侧写两段 SQL: 查询段 + 统计段, 中间用 ';' 分隔)
//   page, db := baseMapper.RawPage[Order](page, `
//       SELECT o.* FROM orders o WHERE o.amount > ?;
//       SELECT COUNT(*) FROM orders o WHERE o.amount > ?
//   `, []any{1000, 1000})
//
// ⚠️ 注意:
//   - 业务侧 SQL 的 WHERE 条件由自己写 (data scope 由 baseMapper 透传)
//   - 如果要 data scope 自动过滤, SQL 模板里需要包含占位条件:
//       `SELECT ... FROM orders o WHERE o.amount > ? AND {{DATA_SCOPE}}`
//     或者直接信任 DataScopePlugin 作用于"主表" — 它根据 Statement.Model 决定
//   - 多表/复杂场景: 业务侧手动拼 org_id/tenant_id/dept_id 条件

package baseMapper

import (
	"gitee.com/gbatis/gbatis"
	"gitee.com/gbatis/gbatis/metadata"
)

// RawScan 执行任意 SQL, 结果 Scan 到 R 类型的单行
//
// 泛型 R 是返回类型 (可任意 struct / map / 基本类型)
// R 推荐用 struct (字段带 gbatis tag) 或 map[string]any
//
// 用法:
//   var user User
//   user, db := baseMapper.RawScan[User](`SELECT * FROM users WHERE id = ?`, []any{42})
//
//   // 返回 map (字段名 -> 值)
//   m, db := baseMapper.RawScan[map[string]any](`SELECT id, name FROM ...`, nil)
func RawScan[R any](sql string, values []any, opts ...OptionFunc) (*R, *gbatis.DB) {
	db := getDb(opts...)
	var r R
	tx := db.Raw(sql, values...)
	return &r, tx.Scan(&r)
}

// RawScanList 执行任意 SQL, 结果 Scan 到 R 类型的多行
//
// 用法:
//   list, db := baseMapper.RawScanList[Order](`SELECT * FROM orders WHERE status = ?`, []any{1})
func RawScanList[R any](sql string, values []any, opts ...OptionFunc) ([]*R, *gbatis.DB) {
	db := getDb(opts...)
	var list []*R
	tx := db.Raw(sql, values...)
	return list, tx.Scan(&list)
}

// RawCount 执行 COUNT 类 SQL, 返回数字
//
// 业务侧可以写:
//   count, db := baseMapper.RawCount(`SELECT COUNT(*) FROM orders WHERE status = ?`, []any{1})
//
// 内部走 RawScan[int64] (比 SelectCount 更灵活, SQL 完全自己写)
func RawCount(sql string, values []any, opts ...OptionFunc) (int64, *gbatis.DB) {
	db := getDb(opts...)
	var count int64
	tx := db.Raw(sql, values...)
	tx.Scan(&count)
	return count, tx
}

// RawPage 执行分页 SQL, 返回 Page[R]
//
// SQL 模板: 业务侧用 ';' 分隔两段 (查询段 + 统计段)
//
//   - 第一段: 业务查询 (含 LIMIT/OFFSET 由 baseMapper 注入)
//   - 第二段: 总数统计 (SELECT COUNT(*))
//
// 占位符:
//   - 查询段 SQL 不能含 LIMIT, baseMapper 会自动追加
//   - values 数组: 第一段参数 + 第二段参数 (顺序追加)
//     若两段参数相同, 可在 SQL 里用 '?' 占位
//
// 用法:
//   page, db := baseMapper.RawPage[Order](page, `
//       SELECT o.* FROM orders o WHERE o.amount > ?;
//       SELECT COUNT(*) FROM orders o WHERE o.amount > ?
//   `, []any{1000, 1000})
//
// 简化版 (两段参数相同):
//   page, db := baseMapper.RawPage[Order](page, `
//       SELECT o.* FROM orders o WHERE o.amount > ?;
//       SELECT COUNT(*) FROM orders o WHERE o.amount > ?
//   `, []any{1000})
//   // 第二段会复用第一段的 values
func RawPage[R any](page *metadata.Page[R], sqlWithCount string, values []any, opts ...OptionFunc) (*metadata.Page[R], *gbatis.DB) {
	db := getDb(opts...)

	// 拆 SQL: ';' 分隔
	sqls := splitSQL(sqlWithCount)
	if len(sqls) != 2 {
		// 错误: 必须有 ';' 分隔
		tx := db.Session(&gbatis.Session{})
		tx.AddError(errInvalidRawPageSQL)
		return page, tx
	}

	listSQL := sqls[0]
	countSQL := sqls[1]

	// 拆 values: 查询段 / 统计段
	// 规则: 如果 values 是偶数, 前后对半分; 否则整段都给两边
	//   - 偶数: [1, 1] → list=[1], count=[1]   (2 段参数相同)
	//   - 奇数: [1]    → list=[1], count=[1]   (整段都传, 各算各的)
	// 业务侧可提供两段不同参数: [listParam1, listParam2, countParam1, countParam2]
	var countValues []any
	if len(values)%2 == 0 && len(values) > 0 {
		half := len(values) / 2
		countValues = values[half:]
	} else {
		countValues = values
	}

	// 拆 values: list 段和 count 段各用一半
	// 业务侧 values 顺序: [listParam1, listParam2, ..., countParam1, countParam2, ...]
	// 当 values 是奇数: 整段都传给两边 (兼容老用法)
	// 当 values 是偶数: 前后对半
	var listValues0 []any
	if len(values)%2 == 0 && len(values) > 0 {
		half := len(values) / 2
		listValues0 = values[:half]
	} else {
		listValues0 = values
	}

	// 1. 查总数
	var total int64
	tx := db.Raw(countSQL, countValues...)
	tx.Scan(&total)
	if tx.Error != nil {
		page.Total = 0
		return page, tx
	}
	page.Total = total

	// 2. 查列表 (baseMapper 自动加 LIMIT/OFFSET)
	limit := page.Size
	offset := page.Size * (page.Current - 1)
	if page.Current < 1 {
		page.Current = 1
	}

	// 在 listSQL 末尾追加 LIMIT ? OFFSET ?
	listSQL += " LIMIT ? OFFSET ?"
	listValues := append(append([]any{}, listValues0...), limit, offset)

	var list []*R
	tx = db.Raw(listSQL, listValues...)
	tx.Scan(&list)
	page.Records = list
	page.RecordsMap = make([]R, 0, len(list))
	for _, item := range list {
		if item != nil {
			page.RecordsMap = append(page.RecordsMap, *item)
		}
	}
	return page, tx
}

// _ 引用防止 _ = gbatis 误报
var _ = gbatis.Open

// splitSQL 按 ';' 拆 SQL (粗略, 不处理字符串内的 ';')
func splitSQL(s string) []string {
	var parts []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == ';' {
			parts = append(parts, trimSQL(s[start:i]))
			start = i + 1
		}
	}
	parts = append(parts, trimSQL(s[start:]))
	// 过滤空段
	result := parts[:0]
	for _, p := range parts {
		if p != "" {
			result = append(result, p)
		}
	}
	return result
}

// SplitSQLForTest 暴露给 _test.go 验证 (v1.0.28+)
func SplitSQLForTest(s string) []string {
	return splitSQL(s)
}

func trimSQL(s string) string {
	// 去掉首尾空白和换行
	for len(s) > 0 && (s[0] == ' ' || s[0] == '\n' || s[0] == '\t' || s[0] == '\r') {
		s = s[1:]
	}
	for len(s) > 0 && (s[len(s)-1] == ' ' || s[len(s)-1] == '\n' || s[len(s)-1] == '\t' || s[len(s)-1] == '\r') {
		s = s[:len(s)-1]
	}
	return s
}

// isListSQLMatchValues 简单占位符计数, 判断 listSQL 段是否匹配 values 长度
func isListSQLMatchValues(listSQL string, values []any) bool {
	// 数 '?' 个数 (粗略: 不处理字符串内的 '?')
	count := 0
	inStr := byte(0)
	for i := 0; i < len(listSQL); i++ {
		c := listSQL[i]
		if inStr != 0 {
			if c == inStr {
				inStr = 0
			}
			continue
		}
		if c == '\'' || c == '"' {
			inStr = c
			continue
		}
		if c == '?' {
			count++
		}
	}
	return count == len(values)
}

var errInvalidRawPageSQL = &rawPageError{}

type rawPageError struct{}

func (e *rawPageError) Error() string {
	return "baseMapper.RawPage: SQL must contain ';' separator between query and count"
}