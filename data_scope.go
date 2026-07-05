// ==========================================
// gbatis DataScope Plugin (内置)
// ==========================================
// 多租户 + 多商家数据隔离: 根据 ctx 中的 dataScope 自动加 WHERE 条件
//
// 用法:
//   1. 启动时一次性注册:
//      db.Use(&gbatis.DataScopePlugin{})
//
//   2. 业务代码用链式 API:
//      db.DataScope(ctx, gbatis.DataScopeMerchant, tenantId, merId).Find(&list)
//      // 自动加 WHERE tenant_id = ? AND mer_id = ?
//
//   3. 或者通过 ctx context.WithValue 设置 (Plugin 自动读取):
//      ctx = gbatis.WithDataScope(ctx, scope, tenantId, merId, userId)
//      db.WithContext(ctx).Where(...).Find(&list)
//
// dataScope 值:
//   gbatis.DataScopeAll       = 1 (不过滤)
//   gbatis.DataScopeTenant    = 5 (按 tenant_id 过滤)
//   gbatis.DataScopeMerchant  = 6 (按 mer_id + tenant_id 过滤)

package gbatis

import (
	"context"
	"sync/atomic"
)

// DataScope 数据权限范围
const (
	DataScopeAll      = 1 // 全部 (管理员)
	DataScopeTenant   = 5 // 本租户 (服务商)
	DataScopeMerchant = 6 // 本商家 (商家)
)

// ctx 键名 (gbatis 标准, 避免冲突)
const (
	dataScopeCtxKey = "gbatis:dataScope"
	tenantIdCtxKey  = "gbatis:tenantId"
	merIdCtxKey     = "gbatis:merId"
	userIdCtxKey    = "gbatis:userId"
)

// DataScopeConfig 允许用户自定义字段名
// 用 SetDataScopeConfig() 修改 (在 Use Plugin 前调用)
var DataScopeConfig = struct {
	TenantColumn string
	MerColumn    string
}{
	TenantColumn: "tenant_id",
	MerColumn:    "mer_id",
}

// SetDataScopeConfig 自定义字段名
func SetDataScopeConfig(tenantCol, merCol string) {
	if tenantCol != "" {
		DataScopeConfig.TenantColumn = tenantCol
	}
	if merCol != "" {
		DataScopeConfig.MerColumn = merCol
	}
}

// WithDataScope 构造带 dataScope 的 context.Context
// 推荐在中间件 (如 IdentityInjector) 中调用, 一次设置全程生效
func WithDataScope(ctx context.Context, dataScope int, tenantId, merId, userId int64) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx = context.WithValue(ctx, dataScopeCtxKey, dataScope)
	ctx = context.WithValue(ctx, tenantIdCtxKey, tenantId)
	ctx = context.WithValue(ctx, merIdCtxKey, merId)
	ctx = context.WithValue(ctx, userIdCtxKey, userId)
	return ctx
}

// GetDataScope 从 ctx 读出 dataScope 信息
func GetDataScope(ctx context.Context) (dataScope int, tenantId, merId, userId int64) {
	if ctx == nil {
		return
	}
	if v, ok := ctx.Value(dataScopeCtxKey).(int); ok {
		dataScope = v
	}
	if v, ok := ctx.Value(tenantIdCtxKey).(int64); ok {
		tenantId = v
	}
	if v, ok := ctx.Value(merIdCtxKey).(int64); ok {
		merId = v
	}
	if v, ok := ctx.Value(userIdCtxKey).(int64); ok {
		userId = v
	}
	return
}

// DataScopePlugin 内置的数据隔离 Plugin
// 注册后自动作用于所有 query/update/delete 操作
type DataScopePlugin struct {
	// 监控指标
	TotalQueries    atomic.Int64
	TenantQueries   atomic.Int64
	MerchantQueries atomic.Int64
	BypassedQueries atomic.Int64
	NoCtxQueries    atomic.Int64
}

// Name 实现 gbatis.Plugin
func (p *DataScopePlugin) Name() string {
	return "gbatis:data_scope"
}

// Initialize 实现 gbatis.Plugin
// 注册 query/update/delete 三个 callback
func (p *DataScopePlugin) Initialize(db *DB) error {
	// query callback
	if err := db.Callback().Query().Before("gbatis:query").Register("gbatis:data_scope:query", p.queryCallback); err != nil {
		return err
	}
	// update callback
	if err := db.Callback().Update().Before("gbatis:update").Register("gbatis:data_scope:update", p.updateCallback); err != nil {
		return err
	}
	// delete callback
	if err := db.Callback().Delete().Before("gbatis:delete").Register("gbatis:data_scope:delete", p.deleteCallback); err != nil {
		return err
	}
	return nil
}

// GetMetrics 获取指标快照
func (p *DataScopePlugin) GetMetrics() map[string]int64 {
	return map[string]int64{
		"total_queries":    p.TotalQueries.Load(),
		"tenant_queries":   p.TenantQueries.Load(),
		"merchant_queries": p.MerchantQueries.Load(),
		"bypassed_queries": p.BypassedQueries.Load(),
		"no_ctx_queries":   p.NoCtxQueries.Load(),
	}
}

// ResetMetrics 重置指标
func (p *DataScopePlugin) ResetMetrics() {
	p.TotalQueries.Store(0)
	p.TenantQueries.Store(0)
	p.MerchantQueries.Store(0)
	p.BypassedQueries.Store(0)
	p.NoCtxQueries.Store(0)
}

// applyDataScope 核心: 根据 ctx 注入 WHERE 条件
func (p *DataScopePlugin) applyDataScope(db *DB) bool {
	p.TotalQueries.Add(1)

	if db == nil || db.Statement == nil || db.Statement.Context == nil {
		p.NoCtxQueries.Add(1)
		return false
	}

	dataScope, tenantId, merId, _ := GetDataScope(db.Statement.Context)
	if dataScope == 0 {
		// 0 = 未设置, 当成 NoCtx
		p.NoCtxQueries.Add(1)
		return false
	}

	// dataScope=1: 全部, 不过滤
	if dataScope == DataScopeAll {
		p.BypassedQueries.Add(1)
		return false
	}

	switch dataScope {
	case DataScopeTenant:
		if tenantId == 0 {
			p.NoCtxQueries.Add(1)
			return false
		}
		db.Where(DataScopeConfig.TenantColumn+" = ?", tenantId)
		p.TenantQueries.Add(1)
	case DataScopeMerchant:
		if merId == 0 {
			p.NoCtxQueries.Add(1)
			return false
		}
		if tenantId > 0 {
			db.Where(DataScopeConfig.TenantColumn+" = ? AND "+DataScopeConfig.MerColumn+" = ?", tenantId, merId)
		} else {
			db.Where(DataScopeConfig.MerColumn+" = ?", merId)
		}
		p.MerchantQueries.Add(1)
	default:
		p.NoCtxQueries.Add(1)
		return false
	}
	return true
}

func (p *DataScopePlugin) queryCallback(db *DB) {
	p.applyDataScope(db)
}

func (p *DataScopePlugin) updateCallback(db *DB) {
	p.applyDataScope(db)
}

func (p *DataScopePlugin) deleteCallback(db *DB) {
	p.applyDataScope(db)
}

// ==========================================
// DB 链式 API 扩展
// ==========================================

// DataScope 链式 API: 直接指定 dataScope 范围
// 自动注入 ctx 并应用 dataScope
// 用法:
//   db.DataScope(ctx, gbatis.DataScopeMerchant, tenantId, merId).Find(&list)
func (db *DB) DataScope(ctx context.Context, dataScope int, tenantId, merId int64) *DB {
	ctx = WithDataScope(ctx, dataScope, tenantId, merId, 0)
	return db.WithContext(ctx)
}

// DataScopeTenant 便捷方法: 按 tenant_id 过滤
func (db *DB) DataScopeTenant(ctx context.Context, tenantId int64) *DB {
	return db.DataScope(ctx, DataScopeTenant, tenantId, 0)
}

// DataScopeMerchant 便捷方法: 按 mer_id (+ tenant_id) 过滤
func (db *DB) DataScopeMerchant(ctx context.Context, tenantId, merId int64) *DB {
	return db.DataScope(ctx, DataScopeMerchant, tenantId, merId)
}

// DataScopeAll 便捷方法: 不过滤
func (db *DB) DataScopeAll(ctx context.Context) *DB {
	return db.DataScope(ctx, DataScopeAll, 0, 0)
}