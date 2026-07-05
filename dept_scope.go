// ==========================================
// gbatis DeptScope Plugin (内置)
// ==========================================
// 部门维度数据隔离: 根据 ctx 中的 deptScope 自动加 WHERE dept_id / created_by 条件
//
// 4 级数据权限:
//   gbatis.DeptScopeAll     = 1 (不过滤)
//   gbatis.DeptScopeDept    = 2 (按本部门 dept_id 过滤)
//   gbatis.DeptScopeSubtree = 3 (本部门 + 所有子部门, 通过 ctx 注入 deptSubtreeIds 实现)
//   gbatis.DeptScopeSelf    = 4 (按 created_by = 当前用户ID 过滤, 仅本人)
//
// 用法:
//   1. 启动时注册: db.Use(&gbatis.DeptScopePlugin{})
//   2. 中间件注入 ctx: gbatis.WithDeptScope(ctx, scope, deptId, userId)
//      或对 ctx 写入 key "gbatis:deptScope" / "gbatis:deptId" / "gbatis:userId"
//   3. 业务代码无感知, 自动加 WHERE 条件
//
// 配合 DataScopePlugin 使用:
//   DataScopePlugin 处理 org_id / tenant_id (组织/租户隔离)
//   DeptScopePlugin 处理 dept_id / created_by (部门隔离)
//   两者正交, 互不冲突
//
// 子部门 id 列表 (DeptScopeSubtree) 需要业务侧注入 ctx:
//   ctx = context.WithValue(ctx, "gbatis:deptSubtreeIds", []int64{...})
// 推荐用 utils 工具一次性查出来, 缓存到 Redis 或 ctx (登录时算好)。

package gbatis

import (
	"context"
	"sync/atomic"
)

// DeptScope 部门数据权限范围
const (
	DeptScopeAll     = 1 // 全部
	DeptScopeDept    = 2 // 本部门 (dept_id = ?)
	DeptScopeSubtree = 3 // 本部门及子部门 (dept_id IN (?, ?, ...))
	DeptScopeSelf    = 4 // 仅本人 (created_by = ?)
)

// ctx key 名 (gbatis 标准前缀)
// userIdCtxKey 复用 data_scope.go 中已定义的 "gbatis:userId", 这里只声明本 plugin 私有 key
const (
	deptScopeCtxKey   = "gbatis:deptScope"
	deptIdCtxKey      = "gbatis:deptId"
	deptSubtreeIdsKey = "gbatis:deptSubtreeIds"
)

// DeptScopeConfig 允许自定义字段名
var DeptScopeConfig = struct {
	DeptColumn   string // 默认 "dept_id"
	CreatedByCol string // 默认 "created_by"
}{
	DeptColumn:   "dept_id",
	CreatedByCol: "created_by",
}

// SetDeptScopeColumns 自定义字段名
func SetDeptScopeColumns(deptCol, createdByCol string) {
	if deptCol != "" {
		DeptScopeConfig.DeptColumn = deptCol
	}
	if createdByCol != "" {
		DeptScopeConfig.CreatedByCol = createdByCol
	}
}

// WithDeptScope 构造带 deptScope 的 context.Context
//
// 推荐在中间件 (如 IdentityInjector) 中调用, 一次设置全程生效
func WithDeptScope(ctx context.Context, scope int, deptId, userId int64) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx = context.WithValue(ctx, deptScopeCtxKey, scope)
	ctx = context.WithValue(ctx, deptIdCtxKey, deptId)
	ctx = context.WithValue(ctx, userIdCtxKey, userId)
	return ctx
}

// WithDeptSubtreeIds 注入子部门 id 列表 (DeptScopeSubtree 时必传)
//
// 业务侧在中间件或 service 入口处调用, 推荐把结果缓存到 Redis
func WithDeptSubtreeIds(ctx context.Context, ids []int64) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, deptSubtreeIdsKey, ids)
}

// GetDeptScope 从 ctx 读出 deptScope 信息
func GetDeptScope(ctx context.Context) (scope int, deptId, userId int64) {
	if ctx == nil {
		return
	}
	if v, ok := ctx.Value(deptScopeCtxKey).(int); ok {
		scope = v
	}
	if v, ok := ctx.Value(deptIdCtxKey).(int64); ok {
		deptId = v
	}
	if v, ok := ctx.Value(userIdCtxKey).(int64); ok {
		userId = v
	}
	return
}

// GetDeptSubtreeIds 从 ctx 读出子部门 id 列表
func GetDeptSubtreeIds(ctx context.Context) []int64 {
	if ctx == nil {
		return nil
	}
	if v, ok := ctx.Value(deptSubtreeIdsKey).([]int64); ok {
		return v
	}
	return nil
}

// DeptScopePlugin 内置部门隔离 Plugin
type DeptScopePlugin struct {
	TotalQueries    atomic.Int64
	DeptQueries     atomic.Int64 // 本部门
	SubtreeQueries  atomic.Int64 // 本部门及子部门
	SelfQueries     atomic.Int64 // 仅本人
	BypassedQueries atomic.Int64 // 全部 (不过滤)
	NoCtxQueries    atomic.Int64 // 缺 ctx
}

// Name 实现 gbatis.Plugin
func (p *DeptScopePlugin) Name() string {
	return "gbatis:dept_scope"
}

// Initialize 注册 query/update/delete 三个 callback
func (p *DeptScopePlugin) Initialize(db *DB) error {
	if err := db.Callback().Query().Before("gbatis:query").Register("gbatis:dept_scope:query", p.queryCallback); err != nil {
		return err
	}
	if err := db.Callback().Update().Before("gbatis:update").Register("gbatis:dept_scope:update", p.updateCallback); err != nil {
		return err
	}
	if err := db.Callback().Delete().Before("gbatis:delete").Register("gbatis:dept_scope:delete", p.deleteCallback); err != nil {
		return err
	}
	return nil
}

// GetMetrics 获取指标快照
func (p *DeptScopePlugin) GetMetrics() map[string]int64 {
	return map[string]int64{
		"total_queries":    p.TotalQueries.Load(),
		"dept_queries":     p.DeptQueries.Load(),
		"subtree_queries":  p.SubtreeQueries.Load(),
		"self_queries":     p.SelfQueries.Load(),
		"bypassed_queries": p.BypassedQueries.Load(),
		"no_ctx_queries":   p.NoCtxQueries.Load(),
	}
}

// ResetMetrics 重置指标
func (p *DeptScopePlugin) ResetMetrics() {
	p.TotalQueries.Store(0)
	p.DeptQueries.Store(0)
	p.SubtreeQueries.Store(0)
	p.SelfQueries.Store(0)
	p.BypassedQueries.Store(0)
	p.NoCtxQueries.Store(0)
}

// applyDeptScope 核心: 根据 ctx 注入 WHERE 条件
func (p *DeptScopePlugin) applyDeptScope(db *DB) bool {
	p.TotalQueries.Add(1)

	if db == nil || db.Statement == nil || db.Statement.Context == nil {
		p.NoCtxQueries.Add(1)
		return false
	}

	scope, deptId, userId := GetDeptScope(db.Statement.Context)
	if scope == 0 {
		p.NoCtxQueries.Add(1)
		return false
	}

	switch scope {
	case DeptScopeAll:
		p.BypassedQueries.Add(1)
		return false

	case DeptScopeSelf:
		// created_by = 当前用户
		if userId == 0 {
			p.NoCtxQueries.Add(1)
			return false
		}
		db.Where(DeptScopeConfig.CreatedByCol+" = ?", userId)
		p.SelfQueries.Add(1)

	case DeptScopeDept:
		// dept_id = 当前部门
		if deptId == 0 {
			p.NoCtxQueries.Add(1)
			return false
		}
		db.Where(DeptScopeConfig.DeptColumn+" = ?", deptId)
		p.DeptQueries.Add(1)

	case DeptScopeSubtree:
		// dept_id IN (当前部门 + 子部门)
		// 子部门列表由业务侧通过 WithDeptSubtreeIds 注入
		ids := GetDeptSubtreeIds(db.Statement.Context)
		// 兜底: 业务没注入子部门列表时, 退化为本部门
		if len(ids) == 0 {
			if deptId == 0 {
				p.NoCtxQueries.Add(1)
				return false
			}
			ids = []int64{deptId}
		}
		// 确保当前 deptId 包含在内 (业务可能只注入子部门没包含自己)
		hasRoot := false
		for _, id := range ids {
			if id == deptId {
				hasRoot = true
				break
			}
		}
		if !hasRoot && deptId > 0 {
			ids = append(ids, deptId)
		}
		db.Where(DeptScopeConfig.DeptColumn+" IN ?", ids)
		p.SubtreeQueries.Add(1)

	default:
		p.NoCtxQueries.Add(1)
		return false
	}
	return true
}

func (p *DeptScopePlugin) queryCallback(db *DB) {
	p.applyDeptScope(db)
}

func (p *DeptScopePlugin) updateCallback(db *DB) {
	p.applyDeptScope(db)
}

func (p *DeptScopePlugin) deleteCallback(db *DB) {
	p.applyDeptScope(db)
}

// ==========================================
// DB 链式 API 扩展
// ==========================================

// DeptScope 链式 API: 直接指定 deptScope 范围
//
// 用法:
//   db.DeptScope(ctx, gbatis.DeptScopeSubtree, deptId, userId).Find(&list)
func (db *DB) DeptScope(ctx context.Context, scope int, deptId, userId int64) *DB {
	ctx = WithDeptScope(ctx, scope, deptId, userId)
	return db.WithContext(ctx)
}

// DeptScopeAll 便捷方法: 不过滤
func (db *DB) DeptScopeAll(ctx context.Context) *DB {
	return db.DeptScope(ctx, DeptScopeAll, 0, 0)
}

// DeptScopeDept 便捷方法: 仅本部门
func (db *DB) DeptScopeDept(ctx context.Context, deptId int64) *DB {
	return db.DeptScope(ctx, DeptScopeDept, deptId, 0)
}

// DeptScopeSelf 便捷方法: 仅本人
func (db *DB) DeptScopeSelf(ctx context.Context, userId int64) *DB {
	return db.DeptScope(ctx, DeptScopeSelf, 0, userId)
}

// DeptScopeSubtree 便捷方法: 本部门及子部门 (子部门ID由调用方传入)
func (db *DB) DeptScopeSubtree(ctx context.Context, deptId int64, subtreeIds []int64) *DB {
	ctx = WithDeptScope(ctx, DeptScopeSubtree, deptId, 0)
	ctx = WithDeptSubtreeIds(ctx, subtreeIds)
	return db.WithContext(ctx)
}