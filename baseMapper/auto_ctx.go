// ==========================================
// gbatis baseMapper - AutoCtx 自动上下文
// ==========================================
// 解决业务代码每次都要手动传 ctx 的问题
//
// 用法 (3 步):
//   1. 用户注册 ctx 源 (项目自己选机制):
//        gbatis.RegisterCtxProvider(func() context.Context {
//            return myGoroutineCtx.Load()  // gin / goroutine-local / 透传 等
//        })
//
//   2. 业务代码用 AutoCtx 代替原来传 ctx 的位置:
//        baseMapper.SelectPage(page, query, baseMapper.AutoCtx())
//        //                                                  ^^^^^^^^
//        //                                                  不再需要 utils.AutoCtxSession()
//
//   3. 如果用户没注册, 默认返回 context.Background() (兼容老用法)
//
// 优势:
//   - 业务代码更简洁: AutoCtx() 替代 utils.AutoCtxSession()
//   - 解耦: gbatis 不强加具体 GLS 实现, 用户可自由选
//   - 渐进式: 旧代码不动, 新代码用 AutoCtx()
//   - 配合 DataScope Plugin 完美工作

package baseMapper

import (
	"context"
	"sync"

	"gitee.com/gbatis/gbatis"
)

var (
	ctxProviderMu sync.RWMutex
	ctxProvider   func() context.Context
)

// RegisterCtxProvider 注册 ctx 来源
// 用户在 main.go / 初始化时调用一次
//
// 推荐实现 (任选):
//   - 简单:  从 gin.Context 拿 (web 框架专属)
//   - 中等:  用 goroutine-local (跨框架)
//   - 透传:  从 ctx 透传 (用 go 1.21+ 的 context.WithoutCancel 链)
func RegisterCtxProvider(provider func() context.Context) {
	ctxProviderMu.Lock()
	defer ctxProviderMu.Unlock()
	ctxProvider = provider
}

// UnregisterCtxProvider 注销 ctx 来源 (测试用)
func UnregisterCtxProvider() {
	ctxProviderMu.Lock()
	defer ctxProviderMu.Unlock()
	ctxProvider = nil
}

// CtxProvider 返回当前注册的 ctx provider
// 未注册时返回 nil
func CtxProvider() func() context.Context {
	ctxProviderMu.RLock()
	defer ctxProviderMu.RUnlock()
	return ctxProvider
}

// currentCtx 拿当前 ctx (供内部使用)
func currentCtx() context.Context {
	provider := CtxProvider()
	if provider == nil {
		return context.Background()
	}
	ctx := provider()
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

// AutoCtx 自动从注册的 CtxProvider 拿 ctx, 包装成 OptionFunc
// 用于 baseMapper 调用时, 自动注入 ctx (供 gbatis callback 读 dataScope 等)
//
// 如果业务代码已通过 Db(db) 传入 db 实例, 在此基础上追加 ctx。
// 否则回退到 globalDb.Session() (向后兼容老用法)。
//
// 用法:
//   // 1. 标准用法 (依赖 globalDb)
//   baseMapper.SelectPage(page, q, baseMapper.AutoCtx())
//
//   // 2. 自定义 db
//   baseMapper.SelectList(q, baseMapper.Db(myDB), baseMapper.AutoCtx())
//
// 对比 (旧):
//   baseMapper.SelectPage(page, q, utils.AutoCtxSession())
//
// 业务代码更简洁, 不依赖具体项目
func AutoCtx() OptionFunc {
	return func(o *Option) {
		ctx := currentCtx()
		// 用 gbatis.Session{Context: ctx} 是最干净的方式
		if o.Db != nil {
			// 已指定 db, 在其上覆盖 ctx
			o.Db = o.Db.WithContext(ctx)
			return
		}
		o.Db = globalDb.Session(&gbatis.Session{Context: ctx})
	}
}

// AutoCtxCompat 自动从注册的 CtxProvider 拿 ctx, 但保留已有 db
// 适用于 Option 链中已经有 Db 设置的场景
func AutoCtxCompat() OptionFunc {
	return func(o *Option) {
		ctx := currentCtx()
		if o.Db == nil {
			o.Db = globalDb
		}
		// 复制一个 db, 设置 ctx
		o.Db = o.Db.Session(&gbatis.Session{Context: ctx})
	}
}

// ==========================================
// EnableAutoCtx 全局自动 ctx 模式
// ==========================================
// 业务代码完全不需要写 AutoCtx() 了
//
// 用法 (3 步):
//   1. 注册 ctx 源
//        baseMapper.RegisterCtxProvider(func() context.Context { ... })
//
//   2. 启用全局自动 ctx
//        baseMapper.EnableAutoCtx(true)
//
//   3. 业务代码 - 完全不用传 AutoCtx
//        baseMapper.SelectList(q)              // 自动拿 ctx
//        baseMapper.SelectPage(page, q)        // 自动拿 ctx
//        baseMapper.SelectOne(q)               // 自动拿 ctx
//        baseMapper.UpdateById(entity)         // 自动拿 ctx
//        baseMapper.DeleteById[T](id)          // 自动拿 ctx
//
// 优势:
//   - 业务代码真正零侵入: 不用写任何 ctx 相关的代码
//   - 配合 DataScope Plugin 完美工作
//   - 可以随时关闭 (EnableAutoCtx(false)), 回到手动模式
//
// 旧代码兼容:
//   - 关闭状态 (默认): 行为与 v1.0.24 一致
//   - 开启状态: 所有 baseMapper 自动从 CtxProvider 拿 ctx
//   - 用户手动传的 Db(...) 优先

var (
	autoCtxMu      sync.RWMutex
	autoCtxEnabled bool
)

// EnableAutoCtx 启用/禁用全局自动 ctx 模式
// 启用后, 所有 baseMapper 调用自动从 CtxProvider 拿 ctx
func EnableAutoCtx(enabled bool) {
	autoCtxMu.Lock()
	defer autoCtxMu.Unlock()
	autoCtxEnabled = enabled
}

// AutoCtxEnabled 查当前是否启用全局自动 ctx
func AutoCtxEnabled() bool {
	autoCtxMu.RLock()
	defer autoCtxMu.RUnlock()
	return autoCtxEnabled
}

// applyAutoCtxIfEnabled 如果启用了全局 AutoCtx, 自动给 Option 注入 ctx
// 这是内部函数, 在 getDb/buildCondition 链中调用
func applyAutoCtxIfEnabled(o *Option) {
	if !AutoCtxEnabled() {
		return
	}
	ctx := currentCtx()
	// 如果 Option 链没有 Db option, o.Db == nil
	// 自动从 CtxProvider 拿 ctx 并基于 globalDb 创建 session
	if o.Db == nil {
		o.Db = globalDb.Session(&gbatis.Session{Context: ctx})
		return
	}
	// 已经传入了 db, 在其上覆盖 ctx (与 AutoCtx() 行为一致)
	o.Db = o.Db.WithContext(ctx)
}

// AutoCtxDb 是 AutoCtx 的别名, 但专门用于 "替换 Db"
// 等价于 AutoCtx(), 但语义更清晰
func AutoCtxDb() OptionFunc {
	return AutoCtx()
}