package gbatis_test

import (
	"context"
	"testing"
	"time"

	"gitee.com/gbatis/gbatis/v2"

	_ "modernc.org/sqlite"
)

// User 是端到端测试用的实体。
type User struct {
	ID        uint      `gbatis:"column:id;primaryKey;autoIncrement"`
	Name      string    `gbatis:"column:name;size:100;notNull"`
	Email     string    `gbatis:"column:email;size:120;uniqueIndex"`
	Age       int       `gbatis:"column:age;default:0"`
	Status    int       `gbatis:"column:status;default:1"`
	CreatedAt time.Time `gbatis:"column:created_at;autoCreateTime"`
	UpdatedAt time.Time `gbatis:"column:updated_at;autoUpdateTime"`
}

// Category 是端到端测试用的第二个实体。
type Category struct {
	ID   uint   `gbatis:"column:id;primaryKey;autoIncrement"`
	Slug string `gbatis:"column:slug"`
}

// Base 是用于验证嵌入结构体摊平的公共字段。
type Base struct {
	TenantID uint `gbatis:"column:tenant_id;notNull"`
}

// Order 演示嵌入结构体。
type Order struct {
	Base
	ID     uint   `gbatis:"column:id;primaryKey;autoIncrement"`
	Amount int64  `gbatis:"column:amount"`
	Status string `gbatis:"column:status"`
}

// SnowUser 演示雪花 ID 长整型主键。
type SnowUser struct {
	ID   int64  `gbatis:"column:id;primaryKey;snowflake"`
	Name string `gbatis:"column:name;size:100"`
}

// newEngine 创建基于内存 SQLite 的测试引擎。
func newEngine(t *testing.T, opts ...gbatis.Option) *gbatis.Engine {
	t.Helper()
	all := append([]gbatis.Option{gbatis.WithDialect(gbatis.SQLiteDialect{})}, opts...)
	e, err := gbatis.Open("sqlite", "file:"+t.Name()+"?mode=memory&cache=shared", all...)
	if err != nil {
		t.Fatalf("打开测试引擎失败: %v", err)
	}
	t.Cleanup(func() { _ = e.Close() })
	return e
}

func TestFacade_CRUD(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t)
	m := gbatis.NewMigrator(e)

	if err := m.CreateTable(ctx, &User{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}

	u := &User{Name: "张三", Email: "zhang@example.com", Age: 30, Status: 1}
	n, err := gbatis.Insert(ctx, e, e.Dialect(), u)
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

	list, err := gbatis.FindBy[User](ctx, e, e.Dialect(), gbatis.Eq("status", 1))
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if len(list) != 1 || list[0].Name != "张三" {
		t.Errorf("查询结果错误: %+v", list)
	}

	got, ok, err := gbatis.Get[User](ctx, e, e.Dialect(), u.ID)
	if err != nil || !ok {
		t.Fatalf("按主键查询失败: ok=%v err=%v", ok, err)
	}
	got.Name = "李四"
	if _, err := gbatis.Update(ctx, e, e.Dialect(), got); err != nil {
		t.Fatalf("更新失败: %v", err)
	}
	re, _, _ := gbatis.Get[User](ctx, e, e.Dialect(), u.ID)
	if re.Name != "李四" {
		t.Errorf("更新未生效: %+v", re)
	}

	if _, err := gbatis.DeleteBy(ctx, e, e.Dialect(), re); err != nil {
		t.Fatalf("删除失败: %v", err)
	}
	cnt, _ := gbatis.CountBy[User](ctx, e, e.Dialect())
	if cnt != 0 {
		t.Errorf("删除后应无记录，实际 %d", cnt)
	}
}

func TestFacade_ChainQuery(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t)
	if err := gbatis.NewMigrator(e).CreateTable(ctx, &User{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}
	for i := 0; i < 3; i++ {
		if _, err := gbatis.Insert(ctx, e, e.Dialect(), &User{Name: "u", Status: 1, Age: 20 + i}); err != nil {
			t.Fatalf("插入失败: %v", err)
		}
	}

	list, err := gbatis.NewQuery[User]().
		Where(gbatis.Eq("status", 1)).
		OrderBy("age", gbatis.Desc).
		Limit(2).
		Find(ctx, e)
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if len(list) != 2 || list[0].Age != 22 {
		t.Errorf("链式查询结果错误: %+v", list)
	}

	page, err := gbatis.NewQuery[User]().Paginate(ctx, e, 1, 2)
	if err != nil {
		t.Fatalf("分页失败: %v", err)
	}
	if page.Total != 3 || len(page.Items) != 2 {
		t.Errorf("分页结果错误: total=%d len=%d", page.Total, len(page.Items))
	}
}

func TestFacade_Transaction(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t)
	if err := gbatis.NewMigrator(e).CreateTable(ctx, &Category{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}

	err := e.TxFunc(ctx, func(tx *gbatis.Tx) error {
		_, err := gbatis.Insert(ctx, tx, e.Dialect(), &Category{Slug: "in-tx"})
		return err
	})
	if err != nil {
		t.Fatalf("事务提交失败: %v", err)
	}
	cnt, _ := gbatis.CountBy[Category](ctx, e, e.Dialect())
	if cnt != 1 {
		t.Errorf("事务内插入未生效: %d", cnt)
	}

	err = e.TxFunc(ctx, func(tx *gbatis.Tx) error {
		if _, err := gbatis.Insert(ctx, tx, e.Dialect(), &Category{Slug: "rollback"}); err != nil {
			return err
		}
		return context.Canceled
	})
	if err == nil {
		t.Error("预期事务返回错误")
	}
	cnt, _ = gbatis.CountBy[Category](ctx, e, e.Dialect())
	if cnt != 1 {
		t.Errorf("回滚未生效，记录数应为 1，实际 %d", cnt)
	}
}

func TestFacade_EmbeddedStruct(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t)
	if err := gbatis.NewMigrator(e).CreateTable(ctx, &Order{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}
	o := &Order{Amount: 100, Status: "PAID"}
	o.TenantID = 7
	if _, err := gbatis.Insert(ctx, e, e.Dialect(), o); err != nil {
		t.Fatalf("插入失败: %v", err)
	}
	got, ok, err := gbatis.Get[Order](ctx, e, e.Dialect(), o.ID)
	if err != nil || !ok {
		t.Fatalf("查询失败: %v", err)
	}
	if got.TenantID != 7 {
		t.Errorf("嵌入字段未映射: %+v", got)
	}
}

func TestFacade_SnowflakePrimaryKey(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t)
	if err := gbatis.NewMigrator(e).CreateTable(ctx, &SnowUser{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}
	u := &SnowUser{Name: "a"}
	if _, err := gbatis.Insert(ctx, e, e.Dialect(), u); err != nil {
		t.Fatalf("插入失败: %v", err)
	}
	if u.ID == 0 {
		t.Fatal("雪花主键未自动生成")
	}
	got, ok, err := gbatis.Get[SnowUser](ctx, e, e.Dialect(), u.ID)
	if err != nil || !ok {
		t.Fatalf("查询失败: ok=%v err=%v", ok, err)
	}
	if got.Name != "a" {
		t.Errorf("查询结果错误: %+v", got)
	}
}

func TestFacade_CacheSession(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t, gbatis.WithCache(gbatis.NewMemoryCache(0)))
	if err := gbatis.NewMigrator(e).CreateTable(ctx, &Category{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}
	if _, err := gbatis.Insert(ctx, e, e.Dialect(), &Category{Slug: "cached"}); err != nil {
		t.Fatalf("插入失败: %v", err)
	}

	s := gbatis.NewSession(e)
	defer s.Close()

	list, err := gbatis.SessionFindBy[Category](ctx, s, gbatis.Eq("slug", "cached"))
	if err != nil {
		t.Fatalf("会话查询失败: %v", err)
	}
	if len(list) != 1 {
		t.Errorf("会话查询结果错误: %d", len(list))
	}
	if e.Cache() == nil || e.Cache().Len() == 0 {
		t.Error("二级缓存未写入")
	}

	// 写入后该表缓存应整表失效
	if _, err := gbatis.UpdateWhere(ctx, e, e.Dialect(), "categories",
		map[string]any{"slug": "changed"}, gbatis.Eq("slug", "cached")); err != nil {
		t.Fatalf("条件更新失败: %v", err)
	}
	if e.Cache().Len() != 0 {
		t.Errorf("写入后二级缓存未失效，剩余 %d 条", e.Cache().Len())
	}
}

func TestFacade_TypeHandler(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t)
	type Profile struct {
		ID    uint   `gbatis:"column:id;primaryKey;autoIncrement"`
		Token string `gbatis:"column:token;typeHandler:aes"`
	}
	gbatis.RegisterTypeHandler("aes", gbatis.NewAESHandler("facade-secret"))
	if err := gbatis.NewMigrator(e).CreateTable(ctx, &Profile{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}
	p := &Profile{Token: "机密"}
	if _, err := gbatis.Insert(ctx, e, e.Dialect(), p); err != nil {
		t.Fatalf("插入失败: %v", err)
	}
	var raw string
	e.QueryRowContext(ctx, "SELECT token FROM profiles WHERE id = ?", p.ID).Scan(&raw)
	if raw == "机密" {
		t.Error("字段未加密")
	}
	got, _, _ := gbatis.Get[Profile](ctx, e, e.Dialect(), p.ID)
	if got.Token != "机密" {
		t.Errorf("解密结果错误: %s", got.Token)
	}
}

func TestFacade_Batch(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t)
	if err := gbatis.NewMigrator(e).CreateTable(ctx, &Category{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}
	items := make([]*Category, 0, 50)
	for i := 0; i < 50; i++ {
		items = append(items, &Category{Slug: "s"})
	}
	n, err := gbatis.BatchInsert(ctx, e, e.Dialect(), &items)
	if err != nil {
		t.Fatalf("批量插入失败: %v", err)
	}
	if n != 50 {
		t.Errorf("批量插入行数错误: %d", n)
	}
	cnt, _ := gbatis.CountBy[Category](ctx, e, e.Dialect())
	if cnt != 50 {
		t.Errorf("落库行数错误: %d", cnt)
	}
}

func TestFacade_MetaAndDialect(t *testing.T) {
	meta, err := gbatis.MetaOf(&User{})
	if err != nil {
		t.Fatalf("MetaOf 失败: %v", err)
	}
	if meta.Table != "users" {
		t.Errorf("表名推导错误: %s", meta.Table)
	}
	if (gbatis.MySQLDialect{}).MaxParams() != 900 {
		t.Error("方言参数上限错误")
	}
	if gbatis.DefaultSnowflake().NextID() <= 0 {
		t.Error("默认雪花生成器异常")
	}
}
