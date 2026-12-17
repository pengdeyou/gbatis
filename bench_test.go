package gbatis_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"gitee.com/gbatis/gbatis/v2"

	_ "modernc.org/sqlite"
)

// BenchUser 是基准测试实体。
type BenchUser struct {
	ID        uint         `gbatis:"column:id;primaryKey;autoIncrement"`
	Name      string       `gbatis:"column:name;size:100"`
	City      string       `gbatis:"column:city;size:50"`
	Age       int          `gbatis:"column:age"`
	Score     int          `gbatis:"column:score"`
	Remark    string       `gbatis:"column:remark;size:255"`
	Deleted   int          `gbatis:"column:deleted;softDelete"`
	CreatedAt time.Time    `gbatis:"column:created_at"`
	Orders    []BenchOrder `gbatis:"relation:hasMany;foreignKey:user_id"`
}

// BenchOrder 是关联基准实体。
type BenchOrder struct {
	ID     uint `gbatis:"column:id;primaryKey;autoIncrement"`
	UserID uint `gbatis:"column:user_id"`
	Amount int64
	Item   string `gbatis:"column:item;size:100"`
}

// benchEngine 创建基准测试引擎。
func benchEngine(b *testing.B) *gbatis.Engine {
	b.Helper()
	e, err := gbatis.Open("sqlite", "file:bench?mode=memory&cache=shared",
		gbatis.WithDialect(gbatis.SQLiteDialect{}))
	if err != nil {
		b.Fatalf("打开引擎失败: %v", err)
	}
	b.Cleanup(func() { _ = e.Close() })
	ctx := context.Background()
	if err := gbatis.NewMigrator(e).CreateTable(ctx, &BenchUser{}); err != nil {
		b.Fatalf("建表失败: %v", err)
	}
	if err := gbatis.NewMigrator(e).CreateTable(ctx, &BenchOrder{}); err != nil {
		b.Fatalf("建表失败: %v", err)
	}
	return e
}

// seedBench 写入基准数据。
func seedBench(b *testing.B, e *gbatis.Engine, users, orders int) {
	b.Helper()
	ctx := context.Background()
	userItems := make([]*BenchUser, 0, users)
	for i := 0; i < users; i++ {
		userItems = append(userItems, &BenchUser{
			Name: fmt.Sprintf("user%d", i), City: "深圳", Age: 20 + i%50,
			Score: i % 100, Remark: "备注",
		})
	}
	if _, err := gbatis.BatchInsert(ctx, e, e.Dialect(), &userItems); err != nil {
		b.Fatalf("批量插入用户失败: %v", err)
	}
	orderItems := make([]*BenchOrder, 0, orders)
	for i := 0; i < orders; i++ {
		orderItems = append(orderItems, &BenchOrder{UserID: uint(i%users + 1), Amount: int64(i), Item: "x"})
	}
	if _, err := gbatis.BatchInsert(ctx, e, e.Dialect(), &orderItems); err != nil {
		b.Fatalf("批量插入订单失败: %v", err)
	}
}

// BenchmarkBuildSQL 基准：SQL 生成（纯内存，不触库）。
func BenchmarkBuildSQL(b *testing.B) {
	q := gbatis.NewQuery[BenchUser]().
		Where(gbatis.Eq("status", 1), gbatis.Gt("age", 18)).
		OrderBy("created_at", gbatis.Desc).
		Limit(20)
	d := gbatis.MySQLDialect{}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = q.BuildSQL(d)
	}
}

// BenchmarkMetaOf 基准：元数据解析（首次 vs 缓存命中）。
func BenchmarkMetaOf(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = gbatis.MetaOf(&BenchUser{})
	}
}

// BenchmarkInsert 基准：单条插入。
func BenchmarkInsert(b *testing.B) {
	e := benchEngine(b)
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := gbatis.Insert(ctx, e, e.Dialect(), &BenchUser{Name: "b", City: "深圳"}); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkBatchInsert 基准：批量插入（1000 条一批）。
func BenchmarkBatchInsert(b *testing.B) {
	e := benchEngine(b)
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		items := make([]*BenchUser, 0, 1000)
		for j := 0; j < 1000; j++ {
			items = append(items, &BenchUser{Name: "b", City: "深圳"})
		}
		if _, err := gbatis.BatchInsert(ctx, e, e.Dialect(), &items); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkFindBy 基准：条件查询（返回 100 行）。
func BenchmarkFindBy(b *testing.B) {
	e := benchEngine(b)
	seedBench(b, e, 1000, 1000)
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := gbatis.FindBy[BenchUser](ctx, e, e.Dialect(), gbatis.Eq("city", "深圳")); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkFindOneBy 基准：按主键查询单条。
func BenchmarkFindOneBy(b *testing.B) {
	e := benchEngine(b)
	seedBench(b, e, 1000, 1000)
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := gbatis.FindBy[BenchUser](ctx, e, e.Dialect(), gbatis.Eq("id", 500)); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkWrapperFind 基准：Wrapper 条件查询。
func BenchmarkWrapperFind(b *testing.B) {
	e := benchEngine(b)
	seedBench(b, e, 1000, 1000)
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := gbatis.NewQueryWrapper[BenchUser]().
			Eq("city", "深圳").
			Gt("age", 30).
			OrderByDesc("id").
			Limit(50).
			Find(ctx, e); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkPaginate 基准：分页查询（含 count）。
func BenchmarkPaginate(b *testing.B) {
	e := benchEngine(b)
	seedBench(b, e, 1000, 1000)
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := gbatis.NewQuery[BenchUser]().Paginate(ctx, e, 1, 20); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkCacheHit 基准：二级缓存命中路径。
func BenchmarkCacheHit(b *testing.B) {
	e, err := gbatis.Open("sqlite", "file:benchcache?mode=memory&cache=shared",
		gbatis.WithDialect(gbatis.SQLiteDialect{}),
		gbatis.WithCache(gbatis.NewMemoryCache(0)))
	if err != nil {
		b.Fatalf("打开引擎失败: %v", err)
	}
	defer e.Close()
	ctx := context.Background()
	gbatis.NewMigrator(e).CreateTable(ctx, &BenchUser{})
	seedBench(b, e, 100, 0)

	s := gbatis.NewSession(e)
	defer s.Close()
	// 预热缓存
	gbatis.SessionFindBy[BenchUser](ctx, s, gbatis.Eq("city", "深圳"))

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := gbatis.SessionFindBy[BenchUser](ctx, s, gbatis.Eq("city", "深圳")); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkPreload 基准：关联预加载（一对多）。
func BenchmarkPreload(b *testing.B) {
	e := benchEngine(b)
	seedBench(b, e, 500, 2000)
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := gbatis.NewQuery[BenchUser]().
			Preload("Orders").
			Limit(100).
			Find(ctx, e); err != nil {
			b.Fatal(err)
		}
	}
}
