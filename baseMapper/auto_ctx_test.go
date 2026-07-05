/*
 * AutoCtx + DataScope Plugin 端到端测试
 */

package baseMapper

import (
	"context"
	"testing"

	"gitee.com/gbatis/gbatis"
	"gitee.com/gbatis/gbatis/driver/sqlite"
)

type ASUser struct {
	ID       uint   `gbatis:"field:id;primaryKey;autoIncrement"`
	Name     string `gbatis:"field:name;size:50"`
	TenantID int64  `gbatis:"field:tenant_id;index"`
	OrgID    int64  `gbatis:"field:org_id;index"`
}

func setupASDB(t *testing.T) *gbatis.DB {
	t.Helper()
	// 用临时文件, 避免内存 DB 在 tx 场景下连接隔离
	tmpFile := t.TempDir() + "/as_test.db"
	db, err := gbatis.Open(sqlite.Open(tmpFile), &gbatis.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := db.Use(&gbatis.DataScopePlugin{}); err != nil {
		t.Fatalf("use plugin: %v", err)
	}
	if err := db.AutoMigrate(&ASUser{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	users := []*ASUser{
		{ID: 1, Name: "alice", TenantID: 10, OrgID: 100},
		{ID: 2, Name: "bob", TenantID: 10, OrgID: 200},
		{ID: 3, Name: "carol", TenantID: 20, OrgID: 100},
	}
	for _, u := range users {
		db.Create(u)
	}
	// 同时初始化 globalDb, 供 AutoCtx/applyAutoCtxIfEnabled 使用
	Init(db)
	return db
}

// 测试 1：未注册 CtxProvider 时, AutoCtx 行为（返回 background）
func TestAutoCtx_NoProvider(t *testing.T) {
	UnregisterCtxProvider()
	if CtxProvider() != nil {
		t.Fatal("Unregister 后 CtxProvider 应为 nil")
	}
	ctx := currentCtx()
	if ctx == nil {
		t.Fatal("currentCtx 不应返回 nil")
	}
	if ctx != context.Background() {
		t.Fatalf("未注册 provider 应返回 context.Background(), got %v", ctx)
	}
}

// 测试 2：注册后能从 CtxProvider 拿 ctx
func TestAutoCtx_RegisterProvider(t *testing.T) {
	defer UnregisterCtxProvider()
	type ctxKey string
	const key ctxKey = "user"

	RegisterCtxProvider(func() context.Context {
		return context.WithValue(context.Background(), key, "alice")
	})
	if CtxProvider() == nil {
		t.Fatal("Register 后 CtxProvider 不应为 nil")
	}
	ctx := currentCtx()
	if v := ctx.Value(key); v != "alice" {
		t.Fatalf("want alice, got %v", v)
	}
}

// 测试 3：AutoCtx() 返回 OptionFunc 能正常注入 ctx
func TestAutoCtx_OptionFunc(t *testing.T) {
	db := setupASDB(t)
	defer UnregisterCtxProvider()
	defer EnableAutoCtx(false)

	type ctxKey string
	const key ctxKey = "trace"
	RegisterCtxProvider(func() context.Context {
		return context.WithValue(context.Background(), key, "trace-123")
	})

	q, _ := QueryWrapper[ASUser]()
	list, gdb := SelectList[ASUser](q, Db(db), AutoCtx())
	if gdb.Error != nil {
		t.Fatalf("query failed: %v", gdb.Error)
	}
	if len(list) != 3 {
		t.Fatalf("want 3 users, got %d", len(list))
	}
	// 验证 ctx 已被注入
	if got := gdb.Statement.Context.Value(key); got != "trace-123" {
		t.Fatalf("ctx 未注入, want trace-123, got %v", got)
	}
}

// 测试 4：EnableAutoCtx(true) 后, 无参 SelectList 自动拿 ctx
func TestAutoCtx_GlobalEnable(t *testing.T) {
	db := setupASDB(t)
	defer UnregisterCtxProvider()
	defer EnableAutoCtx(false)

	type ctxKey string
	const key ctxKey = "trace"
	RegisterCtxProvider(func() context.Context {
		return context.WithValue(context.Background(), key, "global-trace")
	})
	EnableAutoCtx(true)

	// 业务代码不需要写 AutoCtx(), 但仍需指定 db
	q, _ := QueryWrapper[ASUser]()
	list, gdb := SelectList[ASUser](q, Db(db))
	if gdb.Error != nil {
		t.Fatalf("query failed: %v", gdb.Error)
	}
	if len(list) != 3 {
		t.Fatalf("want 3 users, got %d", len(list))
	}
	if got := gdb.Statement.Context.Value(key); got != "global-trace" {
		t.Fatalf("global AutoCtx 未生效, got %v", got)
	}
}

// 测试 5：DataScope 全过滤 (DataScopeAll = 1) — 返回所有
func TestDataScope_All(t *testing.T) {
	db := setupASDB(t)
	ctx := gbatis.WithDataScope(context.Background(), gbatis.DataScopeAll, 10, 100, 1)
	d := db.WithContext(ctx).Model(new(ASUser))
	var list []*ASUser
	d.Find(&list)
	if len(list) != 3 {
		t.Fatalf("DataScopeAll 应返回全部 3 条, got %d", len(list))
	}
}

// 测试 6：DataScope Tenant — 只看本租户
func TestDataScope_Tenant(t *testing.T) {
	db := setupASDB(t)
	ctx := gbatis.WithDataScope(context.Background(), gbatis.DataScopeTenant, 10, 0, 1)
	d := db.WithContext(ctx).Model(new(ASUser))
	var list []*ASUser
	d.Find(&list)
	// tenant_id=10 的有 alice, bob
	if len(list) != 2 {
		t.Fatalf("DataScopeTenant=10 应返回 2 条, got %d", len(list))
	}
	for _, u := range list {
		if u.TenantID != 10 {
			t.Fatalf("DataScopeTenant 应只返 tenant_id=10 的, got %d", u.TenantID)
		}
	}
}

// 测试 7：DataScope Merchant — 看本商家
func TestDataScope_Merchant(t *testing.T) {
	db := setupASDB(t)
	ctx := gbatis.WithDataScope(context.Background(), gbatis.DataScopeMerchant, 10, 200, 1)
	d := db.WithContext(ctx).Model(new(ASUser))
	var list []*ASUser
	d.Find(&list)
	// tenant_id=10 AND mer_id=200 → bob
	if len(list) != 1 {
		t.Fatalf("DataScopeMerchant=10/200 应返 1 条, got %d", len(list))
	}
	if list[0].Name != "bob" {
		t.Fatalf("want bob, got %s", list[0].Name)
	}
}

// 测试 8：AutoCtx + DataScope 联合：业务代码不传 ctx, 但 ctx 由 CtxProvider 自动注入, DataScope 自动生效
func TestAutoCtx_WithDataScope(t *testing.T) {
	db := setupASDB(t)
	defer UnregisterCtxProvider()
	defer EnableAutoCtx(false)

	// 1. 模拟 web 框架：注册 ctx 源（带 DataScope 信息）
	tenantCtx := gbatis.WithDataScope(context.Background(), gbatis.DataScopeMerchant, 10, 200, 1)
	RegisterCtxProvider(func() context.Context { return tenantCtx })

	// 2. 启用全局 AutoCtx
	EnableAutoCtx(true)

	// 3. 业务代码 — 通过 Db(db) 注入我们的 db, AutoCtx 会自动从 CtxProvider 拿 ctx
	q, _ := QueryWrapper[ASUser]()
	list, gdb := SelectList[ASUser](q, Db(db))
	if gdb.Error != nil {
		t.Fatalf("query failed: %v", gdb.Error)
	}
	// 4. DataScope 自动按 merchant 过滤 → bob
	if len(list) != 1 {
		t.Fatalf("AutoCtx+DataScope 应只返 bob, got %d", len(list))
	}
	if list[0].Name != "bob" {
		t.Fatalf("want bob, got %s", list[0].Name)
	}
}
	