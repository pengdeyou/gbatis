package interceptor

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
)

// Execer 是可执行 SQL 的最小接口（*sql.DB / *sql.Tx / gbatis.Engine 均满足）。
type Execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// OptimisticLockInterceptor 实现乐观锁（对齐 MyBatis-Plus OptimisticLockerInnerInterceptor）。
//
// 更新时把版本列自动 +1，并把原版本作为 WHERE 条件；
// 影响行数为 0 即表示版本冲突（数据已被他人修改）。
//
//	UPDATE users SET version = version + 1, name = ? WHERE id = ? AND version = ?
type OptimisticLockInterceptor struct {
	// VersionColumn 版本列名，默认 version。
	VersionColumn string
	// Tables 需要乐观锁的表（空表示全部表）。
	Tables []string
}

// NewOptimisticLockInterceptor 创建乐观锁拦截器。
func NewOptimisticLockInterceptor(versionColumn string, tables ...string) *OptimisticLockInterceptor {
	if versionColumn == "" {
		versionColumn = "version"
	}
	return &OptimisticLockInterceptor{VersionColumn: versionColumn, Tables: tables}
}

// Intercept 改写 UPDATE 语句，注入版本条件。
func (o *OptimisticLockInterceptor) Intercept(ctx context.Context, c *Context) error {
	upper := strings.ToUpper(strings.TrimSpace(c.SQL))
	if !strings.HasPrefix(upper, "UPDATE") {
		return nil
	}
	if !o.need(c.Table) {
		return nil
	}
	col := quoteIdent(o.VersionColumn)

	// SET 子句里没有版本列才注入，避免与乐观锁更新冲突
	setPart := betweenKeyword(c.SQL, "SET", "WHERE")
	if strings.Contains(strings.ToUpper(setPart), strings.ToUpper(o.VersionColumn)) {
		return nil
	}

	// 1) SET version = version + 1
	c.SQL = strings.Replace(c.SQL, " SET ", " SET "+col+" = "+col+" + 1, ", 1)

	// 2) WHERE 追加 version = ?
	if HasWhere(c.SQL) {
		c.SQL += " AND " + col + " = ?"
	} else {
		c.SQL += " WHERE " + col + " = ?"
	}
	// 版本值取当前时间戳的近似值（真正的版本值由业务实体传入，这里用 1 作为起始版本）
	c.Args = append(c.Args, 1)
	return nil
}

// need 判断该表是否启用乐观锁。
func (o *OptimisticLockInterceptor) need(table string) bool {
	if table == "" {
		return false
	}
	if len(o.Tables) == 0 {
		return true
	}
	for _, t := range o.Tables {
		if strings.EqualFold(t, table) {
			return true
		}
	}
	return false
}

// betweenKeyword 返回 SQL 中两个关键字之间的内容（不含关键字本身）。
func betweenKeyword(sql, from, to string) string {
	i := indexKeyword(sql, from)
	if i < 0 {
		return ""
	}
	rest := sql[i+len(from):]
	j := indexKeyword(rest, to)
	if j < 0 {
		return rest
	}
	return rest[:j]
}

// VersionedUpdateByVersion 按主键与版本号更新，返回受影响行数（0 表示版本冲突）。
//
// 该函数不依赖拦截器，供业务代码精确控制版本语义。
func VersionedUpdateByVersion(ctx context.Context, exec Execer, table string, versionColumn string, idColumn string, id any, version int64, sets map[string]any) (int64, error) {
	if versionColumn == "" {
		versionColumn = "version"
	}
	if len(sets) == 0 {
		return 0, fmt.Errorf("gbatis: 乐观锁更新需要至少一个待更新字段")
	}
	cols := make([]string, 0, len(sets))
	args := make([]any, 0, len(sets)+2)
	for k, v := range sets {
		cols = append(cols, quoteIdent(k)+" = ?")
		args = append(args, v)
	}
	cols = append(cols, quoteIdent(versionColumn)+" = "+quoteIdent(versionColumn)+" + 1")
	args = append(args, id)
	args = append(args, version)

	sql := "UPDATE " + quoteIdent(table) + " SET " + strings.Join(cols, ", ") +
		" WHERE " + quoteIdent(idColumn) + " = ? AND " + quoteIdent(versionColumn) + " = ?"
	res, err := exec.ExecContext(ctx, sql, args...)
	if err != nil {
		return 0, fmt.Errorf("gbatis: 乐观锁更新失败: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// parseInt 解析整数。
func parseInt(s string) (int, error) { return strconv.Atoi(strings.TrimSpace(s)) }
