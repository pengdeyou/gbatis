package interceptor_test

import (
	"context"
	"strings"
	"testing"

	"gitee.com/gbatis/gbatis/v2"
	"gitee.com/gbatis/gbatis/v2/interceptor"

	_ "modernc.org/sqlite"
)

// User 是拦截器测试实体。
type User struct {
	ID       uint   `gbatis:"column:id;primaryKey;autoIncrement"`
	Name     string `gbatis:"column:name;size:100"`
	TenantID uint   `gbatis:"column:tenant_id"`
	Version  int64  `gbatis:"column:version"`
}

// newEngine 创建带拦截器的测试引擎。
func newEngine(t *testing.T, items ...interceptor.Interceptor) *gbatis.Engine {
	t.Helper()
	e, err := gbatis.Open("sqlite", "file:"+t.Name()+"?mode=memory&cache=shared",
		gbatis.WithDialect(gbatis.SQLiteDialect{}),
		gbatis.WithInterceptors(items...))
	if err != nil {
		t.Fatalf("打开引擎失败: %v", err)
	}
	t.Cleanup(func() { _ = e.Close() })
	if err := gbatis.NewMigrator(e).CreateTable(context.Background(), &User{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}
	return e
}

func TestInterceptor_ParseTable(t *testing.T) {
	cases := map[string]string{
		"SELECT * FROM users WHERE id = ?":   "users",
		"INSERT INTO `users` (a) VALUES (?)": "users",
		"UPDATE \"users\" SET a = ?":         "users",
		"DELETE FROM users WHERE id = ?":     "users",
		"SELECT * FROM db.users":             "db.users",
	}
	for sql, want := range cases {
		if got := interceptor.ParseTable(sql); got != want {
			t.Errorf("ParseTable(%q) = %q, 期望 %q", sql, got, want)
		}
	}
}

func TestInterceptor_TenantSelect(t *testing.T) {
	ctx := context.Background()
	ti := interceptor.NewTenantInterceptor(interceptor.Tenant{Column: "tenant_id", Value: 42})
	e := newEngine(t, ti)

	// 插入时应自动补上 tenant_id（SQL 层拦截，实体字段本身不回填）
	u := &User{Name: "张三"}
	if _, err := gbatis.Insert(ctx, e, e.Dialect(), u); err != nil {
		t.Fatalf("插入失败: %v", err)
	}
	var tid uint
	if err := e.QueryRowContext(ctx, "SELECT tenant_id FROM users WHERE id = ?", u.ID).Scan(&tid); err != nil {
		t.Fatalf("查询租户列失败: %v", err)
	}
	if tid != 42 {
		t.Errorf("插入时未自动填充租户列: %d", tid)
	}

	// 查询时应自动追加租户条件
	list, err := gbatis.FindBy[User](ctx, e, e.Dialect())
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if len(list) != 1 {
		t.Errorf("查询结果错误: %d", len(list))
	}
}

func TestInterceptor_TenantIsolation(t *testing.T) {
	ctx := context.Background()
	ti := interceptor.NewTenantInterceptor(interceptor.Tenant{Column: "tenant_id", Value: 1})
	e := newEngine(t, ti)

	gbatis.Insert(ctx, e, e.Dialect(), &User{Name: "租户1的数据"})

	// 切换租户后查不到
	ti.SetTenant(2)
	list, err := gbatis.FindBy[User](ctx, e, e.Dialect())
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if len(list) != 0 {
		t.Errorf("租户隔离失效: %d", len(list))
	}

	// 切回可查到
	ti.SetTenant(1)
	list, _ = gbatis.FindBy[User](ctx, e, e.Dialect())
	if len(list) != 1 {
		t.Errorf("切回租户后应查到 1 条，实际 %d", len(list))
	}
}

func TestInterceptor_TenantSkipTable(t *testing.T) {
	ctx := context.Background()
	ti := interceptor.NewTenantInterceptor(interceptor.Tenant{
		Column: "tenant_id", Value: 1, SkipTables: []string{"users"},
	})
	e := newEngine(t, ti)

	u := &User{Name: "不隔离"}
	gbatis.Insert(ctx, e, e.Dialect(), u)
	if u.TenantID != 0 {
		t.Errorf("跳过的表不应填充租户列: %d", u.TenantID)
	}
}

func TestInterceptor_BlockAttack(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t, interceptor.NewBlockAttackInterceptor())

	// 带 WHERE 允许
	if _, err := gbatis.UpdateWhere(ctx, e, e.Dialect(), "users",
		map[string]any{"name": "x"}, gbatis.Eq("id", 1)); err != nil {
		t.Errorf("带 WHERE 的更新应允许: %v", err)
	}
	// 不带 WHERE 拒绝
	if _, err := gbatis.UpdateWhere(ctx, e, e.Dialect(), "users",
		map[string]any{"name": "x"}); err == nil {
		t.Error("全表更新应被拒绝")
	}
}

func TestInterceptor_BlockAttackWithTenant(t *testing.T) {
	// 回归：多租户拦截器会给 UPDATE 追加 WHERE，
	// 全表防护必须依据原始 SQL 判断，否则真正的全表更新会被放行
	ctx := context.Background()
	ti := interceptor.NewTenantInterceptor(interceptor.Tenant{Column: "tenant_id", Value: 1})
	e := newEngine(t, ti, interceptor.NewBlockAttackInterceptor())

	_, err := gbatis.UpdateWhere(ctx, e, e.Dialect(), "users",
		map[string]any{"name": "x"})
	if err == nil {
		t.Error("多租户场景下全表更新仍应被拒绝")
	}

	// 带条件的更新应放行
	if _, err := gbatis.UpdateWhere(ctx, e, e.Dialect(), "users",
		map[string]any{"name": "x"}, gbatis.Eq("id", 1)); err != nil {
		t.Errorf("带条件的更新应放行: %v", err)
	}
}

func TestInterceptor_DynamicTable(t *testing.T) {
	ctx := context.Background()
	di := interceptor.NewDynamicTableInterceptor(
		func(ctx context.Context, c *interceptor.Context) string {
			return c.Table + "_2026"
		})
	e := newEngine(t, di)

	// 目标表不存在时应报错（说明改写生效）
	_, err := gbatis.FindBy[User](ctx, e, e.Dialect())
	if err == nil {
		t.Error("动态表改写后查询应失败（目标表不存在）")
	}
	if err != nil && !strings.Contains(err.Error(), "users_2026") {
		t.Errorf("错误信息应含动态表名: %v", err)
	}
}

func TestInterceptor_PaginationMaxLimit(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t, interceptor.NewPaginationInterceptor(10))

	// 分页请求 100 条应被压到 10
	page, err := gbatis.NewQuery[User]().Limit(100).Paginate(ctx, e, 1, 100)
	if err != nil {
		t.Fatalf("分页失败: %v", err)
	}
	if len(page.Items) > 10 {
		t.Errorf("分页条数应被限制为 10，实际 %d", len(page.Items))
	}
}

func TestInterceptor_ChainOrder(t *testing.T) {
	ctx := context.Background()
	var order []string
	it1 := &interceptor.FuncInterceptor{Fn: func(ctx context.Context, c *interceptor.Context) error {
		order = append(order, "first")
		c.SQL = c.SQL + " /*1*/"
		return nil
	}}
	it2 := &interceptor.FuncInterceptor{Fn: func(ctx context.Context, c *interceptor.Context) error {
		order = append(order, "second")
		if !strings.Contains(c.SQL, "/*1*/") {
			t.Error("第二个拦截器未收到第一个的输出")
		}
		return nil
	}}
	e := newEngine(t, it1, it2)
	gbatis.FindBy[User](ctx, e, e.Dialect())

	if len(order) != 2 || order[0] != "first" || order[1] != "second" {
		t.Errorf("拦截器执行顺序错误: %v", order)
	}
}

func TestInterceptor_OptimisticLock(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t)

	// 直接用乐观锁更新函数验证版本语义
	n, err := interceptor.VersionedUpdateByVersion(ctx, e, "users", "version", "id",
		1, 3, map[string]any{"name": "新名字"})
	if err != nil {
		t.Fatalf("乐观锁更新失败: %v", err)
	}
	if n != 0 {
		t.Errorf("版本不匹配时应影响 0 行，实际 %d", n)
	}
}

func TestMetaHandler_InsertFill(t *testing.T) {
	ctx := context.Background()
	gbatis.SetMetaHandler(gbatis.MetaHandlerFunc{
		InsertFillFunc: func(ctx context.Context, meta *gbatis.ModelMeta, entity any) error {
			return gbatis.FillField(entity, "tenant_id", 99)
		},
		UpdateFillFunc: func(ctx context.Context, meta *gbatis.ModelMeta, entity any) error {
			return gbatis.FillField(entity, "name", "updated")
		},
	})
	defer gbatis.SetMetaHandler(nil)

	e := newEngine(t)
	u := &User{Name: "原名"}
	if _, err := gbatis.Insert(ctx, e, e.Dialect(), u); err != nil {
		t.Fatalf("插入失败: %v", err)
	}
	if u.TenantID != 99 {
		t.Errorf("插入自动填充未生效: %d", u.TenantID)
	}

	// 更新时填充
	if _, err := gbatis.Update(ctx, e, e.Dialect(), u); err != nil {
		t.Fatalf("更新失败: %v", err)
	}
	got, _, _ := gbatis.Get[User](ctx, e, e.Dialect(), u.ID)
	if got.Name != "updated" {
		t.Errorf("更新自动填充未生效: %+v", got)
	}
}

func TestMetaHandler_FillFields(t *testing.T) {
	u := &User{}
	if err := gbatis.FillFields(u, map[string]any{"name": "批量", "tenant_id": 7}); err != nil {
		t.Fatalf("批量填充失败: %v", err)
	}
	if u.Name != "批量" || u.TenantID != 7 {
		t.Errorf("批量填充结果错误: %+v", u)
	}
	// 不存在的列应报错
	if err := gbatis.FillField(u, "not_exist", 1); err == nil {
		t.Error("不存在的列应报错")
	}
}
