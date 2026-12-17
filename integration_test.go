package gbatis

import (
	"context"
	"testing"

	_ "modernc.org/sqlite"
)

// newTestEngine 创建基于内存 SQLite 的测试引擎。
func newTestEngine(t *testing.T) *Engine {
	t.Helper()
	e, err := Open("sqlite", "file::memory:?cache=shared", WithDialect(SQLiteDialect{}))
	if err != nil {
		t.Fatalf("打开测试引擎失败: %v", err)
	}
	t.Cleanup(func() { _ = e.Close() })
	return e
}

func TestIntegration_CRUD(t *testing.T) {
	ctx := context.Background()
	e := newTestEngine(t)
	m := NewMigrator(e)

	if err := m.CreateTable(ctx, &User{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}

	// Insert
	u := &User{Name: "张三", Email: "zhang@example.com", Age: 30, Status: 1}
	n, err := Insert(ctx, e, SQLiteDialect{}, u)
	if err != nil {
		t.Fatalf("插入失败: %v", err)
	}
	if n != 1 {
		t.Errorf("插入行数错误: %d", n)
	}
	if u.ID == 0 {
		t.Error("自增主键未回填")
	}
	if u.CreatedAt.IsZero() {
		t.Error("autoCreateTime 未自动填充")
	}

	// FindBy
	list, err := FindBy[User](ctx, e, SQLiteDialect{}, Eq("status", 1))
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if len(list) != 1 || list[0].Name != "张三" {
		t.Errorf("查询结果错误: %+v", list)
	}
	if list[0].CreatedAt.IsZero() {
		t.Error("时间字段未正确映射")
	}

	// Get
	got, ok, err := Get[User](ctx, e, SQLiteDialect{}, u.ID)
	if err != nil || !ok {
		t.Fatalf("按主键查询失败: ok=%v err=%v", ok, err)
	}
	if got.Name != "张三" {
		t.Errorf("主键查询结果错误: %+v", got)
	}

	// Update
	got.Name = "李四"
	got.Age = 31
	if _, err := Update(ctx, e, SQLiteDialect{}, got); err != nil {
		t.Fatalf("更新失败: %v", err)
	}
	re, ok, err := Get[User](ctx, e, SQLiteDialect{}, u.ID)
	if err != nil || !ok {
		t.Fatalf("更新后查询失败: %v", err)
	}
	if re.Name != "李四" || re.Age != 31 {
		t.Errorf("更新未生效: %+v", re)
	}

	// DeleteBy
	if _, err := DeleteBy(ctx, e, SQLiteDialect{}, got); err != nil {
		t.Fatalf("删除失败: %v", err)
	}
	cnt, err := CountBy[User](ctx, e, SQLiteDialect{})
	if err != nil {
		t.Fatalf("统计失败: %v", err)
	}
	if cnt != 0 {
		t.Errorf("删除后应无记录，实际 %d", cnt)
	}
}

func TestIntegration_Save(t *testing.T) {
	ctx := context.Background()
	e := newTestEngine(t)
	m := NewMigrator(e)
	if err := m.CreateTable(ctx, &Category{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}

	c := &Category{Slug: "tech"}
	if _, err := Save(ctx, e, SQLiteDialect{}, c); err != nil {
		t.Fatalf("Save 新增失败: %v", err)
	}
	if c.ID == 0 {
		t.Error("主键未回填")
	}
	c.Slug = "life"
	if _, err := Save(ctx, e, SQLiteDialect{}, c); err != nil {
		t.Fatalf("Save 更新失败: %v", err)
	}
	got, ok, err := Get[Category](ctx, e, SQLiteDialect{}, c.ID)
	if err != nil || !ok {
		t.Fatalf("查询失败: %v", err)
	}
	if got.Slug != "life" {
		t.Errorf("Save 更新未生效: %+v", got)
	}
}

func TestIntegration_ChainQuery(t *testing.T) {
	ctx := context.Background()
	e := newTestEngine(t)
	m := NewMigrator(e)
	if err := m.CreateTable(ctx, &User{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}

	users := []*User{
		{Name: "a", Status: 1, Age: 20},
		{Name: "b", Status: 1, Age: 30},
		{Name: "c", Status: 2, Age: 40},
	}
	for _, u := range users {
		if _, err := Insert(ctx, e, SQLiteDialect{}, u); err != nil {
			t.Fatalf("插入失败: %v", err)
		}
	}

	q := NewQuery[User]().WithDialect(SQLiteDialect{}).Where(Eq("status", 1)).OrderBy("age", Desc)
	list, err := q.Find(ctx, e)
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if len(list) != 2 || list[0].Name != "b" {
		t.Errorf("链式查询结果错误: %+v", list)
	}

	// 分页
	page, err := NewQuery[User]().WithDialect(SQLiteDialect{}).Paginate(ctx, e, 1, 2)
	if err != nil {
		t.Fatalf("分页失败: %v", err)
	}
	if page.Total != 3 || len(page.Items) != 2 {
		t.Errorf("分页结果错误: total=%d len=%d", page.Total, len(page.Items))
	}

	// 条件组合
	cnt, err := CountBy[User](ctx, e, SQLiteDialect{}, Eq("status", 1), Gt("age", 25))
	if err != nil {
		t.Fatalf("统计失败: %v", err)
	}
	if cnt != 1 {
		t.Errorf("组合条件统计错误: %d", cnt)
	}

	// Exists
	ok, err := NewQuery[User]().WithDialect(SQLiteDialect{}).
		Where(Eq("name", "c")).Exists(ctx, e)
	if err != nil {
		t.Fatalf("Exists 失败: %v", err)
	}
	if !ok {
		t.Error("Exists 判断错误")
	}
}

func TestIntegration_UpdateWhereDeleteWhere(t *testing.T) {
	ctx := context.Background()
	e := newTestEngine(t)
	m := NewMigrator(e)
	if err := m.CreateTable(ctx, &User{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}
	for i := 0; i < 3; i++ {
		if _, err := Insert(ctx, e, SQLiteDialect{}, &User{Name: "u", Status: 1}); err != nil {
			t.Fatalf("插入失败: %v", err)
		}
	}

	n, err := UpdateWhere(ctx, e, SQLiteDialect{}, "users",
		map[string]any{"status": 9}, Eq("status", 1))
	if err != nil {
		t.Fatalf("条件更新失败: %v", err)
	}
	if n != 3 {
		t.Errorf("条件更新行数错误: %d", n)
	}

	if _, err := DeleteWhere(ctx, e, SQLiteDialect{}, "users", Eq("status", 9)); err != nil {
		t.Fatalf("条件删除失败: %v", err)
	}
	cnt, err := CountBy[User](ctx, e, SQLiteDialect{})
	if err != nil {
		t.Fatalf("统计失败: %v", err)
	}
	if cnt != 0 {
		t.Errorf("条件删除后应无记录，实际 %d", cnt)
	}
}

func TestIntegration_Transaction(t *testing.T) {
	ctx := context.Background()
	e := newTestEngine(t)
	m := NewMigrator(e)
	if err := m.CreateTable(ctx, &Category{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}

	// 事务内插入
	err := e.TxFunc(ctx, func(tx *Tx) error {
		_, err := Insert(ctx, tx, SQLiteDialect{}, &Category{Slug: "in-tx"})
		return err
	})
	if err != nil {
		t.Fatalf("事务提交失败: %v", err)
	}
	cnt, _ := CountBy[Category](ctx, e, SQLiteDialect{})
	if cnt != 1 {
		t.Errorf("事务内插入未生效: %d", cnt)
	}

	// 事务回滚
	err = e.TxFunc(ctx, func(tx *Tx) error {
		if _, err := Insert(ctx, tx, SQLiteDialect{}, &Category{Slug: "rollback"}); err != nil {
			return err
		}
		return context.Canceled // 触发回滚
	})
	if err == nil {
		t.Error("预期事务返回错误")
	}
	cnt, _ = CountBy[Category](ctx, e, SQLiteDialect{})
	if cnt != 1 {
		t.Errorf("回滚未生效，记录数应为 1，实际 %d", cnt)
	}
}

func TestIntegration_Migrator(t *testing.T) {
	ctx := context.Background()
	e := newTestEngine(t)
	m := NewMigrator(e)

	exists, err := m.TableExists(ctx, &User{})
	if err != nil {
		t.Fatalf("检查表失败: %v", err)
	}
	if exists {
		t.Error("建表前表不应存在")
	}

	if err := m.CreateTable(ctx, &User{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}
	exists, err = m.TableExists(ctx, &User{})
	if err != nil || !exists {
		t.Errorf("建表后表应存在: ok=%v err=%v", exists, err)
	}

	// 重复建表应幂等
	if err := m.CreateTable(ctx, &User{}); err != nil {
		t.Errorf("重复建表应成功: %v", err)
	}
}

func TestIntegration_EmbeddedStructMapping(t *testing.T) {
	ctx := context.Background()
	e := newTestEngine(t)
	m := NewMigrator(e)
	if err := m.CreateTable(ctx, &Order{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}

	o := &Order{Amount: 100, Status: "PAID"}
	o.TenantID = 7
	if _, err := Insert(ctx, e, SQLiteDialect{}, o); err != nil {
		t.Fatalf("插入失败: %v", err)
	}
	got, ok, err := Get[Order](ctx, e, SQLiteDialect{}, o.ID)
	if err != nil || !ok {
		t.Fatalf("查询失败: %v", err)
	}
	if got.TenantID != 7 {
		t.Errorf("嵌入字段未映射: %+v", got)
	}
}
