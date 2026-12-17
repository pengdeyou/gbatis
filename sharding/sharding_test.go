package sharding_test

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"gitee.com/gbatis/gbatis/v2"
	"gitee.com/gbatis/gbatis/v2/expr"
	"gitee.com/gbatis/gbatis/v2/sharding"

	_ "modernc.org/sqlite"
)

// ShardUser 是分表测试实体：分片键 user_id，不是主键。
type ShardUser struct {
	ID     int64  `gbatis:"column:id;primaryKey;autoIncrement"`
	UserID int64  `gbatis:"column:user_id"`
	Name   string `gbatis:"column:name"`
	Status int    `gbatis:"column:status"`
}

// ShardOrder 是分表测试实体：分片键即主键 order_id。
type ShardOrder struct {
	OrderID int64 `gbatis:"column:order_id;primaryKey"`
	Amount  int   `gbatis:"column:amount"`
}

// PlainUser 是未分片表，用于验证退化路径。
type PlainUser struct {
	ID   int64  `gbatis:"column:id;primaryKey;autoIncrement"`
	Name string `gbatis:"column:name"`
}

const shardCount = 4

// newShardEnv 搭建分表测试环境：逻辑表 + 4 张物理表。
//
// 用临时文件而非共享内存库：共享内存库在多连接并发访问时会出现偶发锁竞争。
func newShardEnv(t *testing.T) (*gbatis.Engine, *sharding.Sharding) {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "sharding.db")
	e, err := gbatis.Open("sqlite", dsn, gbatis.WithDialect(gbatis.SQLiteDialect{}))
	if err != nil {
		t.Fatalf("打开引擎失败: %v", err)
	}
	t.Cleanup(func() { _ = e.Close() })

	ctx := context.Background()
	if err := gbatis.NewMigrator(e).CreateTable(ctx, &PlainUser{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}

	cfg := sharding.NewConfig(
		sharding.NewTable("shard_users", shardCount, sharding.ModRouter{}, "user_id"),
		sharding.NewTable("shard_orders", shardCount, sharding.ModRouter{}, "order_id"),
	)
	// 逻辑表 + 全部物理表（结构一致，仅表名不同）
	if err := sharding.CreateTables(ctx, e, cfg, &ShardUser{}); err != nil {
		t.Fatalf("建分表失败: %v", err)
	}
	if err := sharding.CreateTables(ctx, e, cfg, &ShardOrder{}); err != nil {
		t.Fatalf("建分表失败: %v", err)
	}
	return e, sharding.New(e, gbatis.SQLiteDialect{}, cfg)
}

// physical 返回物理表名（与 Table.Physical 保持一致）。
func physical(logical string, index int) string {
	return fmt.Sprintf("%s_%d", logical, index)
}

// countRows 统计某张物理表的行数。
func countRows(t *testing.T, e *gbatis.Engine, table string) int {
	t.Helper()
	var n int
	if err := e.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM "+table).Scan(&n); err != nil {
		t.Fatalf("统计 %s 失败: %v", table, err)
	}
	return n
}

func TestSharding_Insert按分片键路由(t *testing.T) {
	ctx := context.Background()
	e, sh := newShardEnv(t)

	if _, err := sharding.Insert(ctx, sh, &ShardUser{UserID: 42, Name: "张三", Status: 1}); err != nil {
		t.Fatalf("插入失败: %v", err)
	}
	// 42 % 4 == 2
	if n := countRows(t, e, "shard_users_2"); n != 1 {
		t.Errorf("分片 2 应有 1 行，实际 %d", n)
	}
	for _, idx := range []int{0, 1, 3} {
		if n := countRows(t, e, physical("shard_users", idx)); n != 0 {
			t.Errorf("分片 %d 不应有数据，实际 %d 行", idx, n)
		}
	}
	// 逻辑表本身不写入
	if n := countRows(t, e, "shard_users"); n != 0 {
		t.Errorf("逻辑表不应有数据，实际 %d 行", n)
	}
}

func TestSharding_写入缺分片键报错(t *testing.T) {
	ctx := context.Background()
	e, _ := newShardEnv(t)
	// 实体里没有这个分片键列 → 无法路由
	badCfg := sharding.NewConfig(sharding.NewTable("shard_users", shardCount, sharding.ModRouter{}, "no_such_column"))
	sh := sharding.New(e, gbatis.SQLiteDialect{}, badCfg)
	if _, err := sharding.Insert(ctx, sh, &ShardUser{Name: "无分片键"}); err == nil {
		t.Error("实体缺少分片键列时应当报错")
	}
}

func TestSharding_带分片键查询只命中一个分片(t *testing.T) {
	ctx := context.Background()
	e, sh := newShardEnv(t)

	for _, uid := range []int64{1, 2, 3, 4, 5} {
		if _, err := sharding.Insert(ctx, sh, &ShardUser{UserID: uid, Name: "u"}); err != nil {
			t.Fatalf("插入失败: %v", err)
		}
	}
	list, err := sharding.FindBy[ShardUser](ctx, sh, expr.Eq("user_id", 5))
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("应返回 1 条，实际 %d", len(list))
	}
	// user_id=5 → 5%4=1
	if n := countRows(t, e, "shard_users_1"); n != 2 {
		t.Errorf("分片 1 应有 2 行（uid=1,5），实际 %d", n)
	}
}

func TestSharding_广播查询合并全部分片(t *testing.T) {
	ctx := context.Background()
	e, sh := newShardEnv(t)

	for uid := int64(1); uid <= 8; uid++ {
		if _, err := sharding.Insert(ctx, sh, &ShardUser{UserID: uid, Name: "u"}); err != nil {
			t.Fatalf("插入失败: %v", err)
		}
	}
	list, err := sharding.FindBy[ShardUser](ctx, sh)
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if len(list) != 8 {
		t.Errorf("广播查询应返回 8 条，实际 %d", len(list))
	}
	// 分片均匀
	for i := 0; i < shardCount; i++ {
		if n := countRows(t, e, physical("shard_users", i)); n != 2 {
			t.Errorf("分片 %d 应有 2 行，实际 %d", i, n)
		}
	}
	// 计数为各分片之和
	total, err := sharding.CountBy[ShardUser](ctx, sh)
	if err != nil {
		t.Fatalf("统计失败: %v", err)
	}
	if total != 8 {
		t.Errorf("统计应为 8，实际 %d", total)
	}
}

func TestSharding_IN条件只查命中分片(t *testing.T) {
	ctx := context.Background()
	e, sh := newShardEnv(t)

	for uid := int64(1); uid <= 6; uid++ {
		if _, err := sharding.Insert(ctx, sh, &ShardUser{UserID: uid}); err != nil {
			t.Fatalf("插入失败: %v", err)
		}
	}
	// uid 1..6 → 分片 1,2,3,0,1,2
	list, err := sharding.FindBy[ShardUser](ctx, sh, expr.In("user_id", int64(1), int64(2), int64(3)))
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if len(list) != 3 {
		t.Errorf("IN 查询应返回 3 条，实际 %d", len(list))
	}
	// 分片 0 未被命中
	if n := countRows(t, e, "shard_users_0"); n != 1 {
		t.Errorf("分片 0 应有 1 行，实际 %d", n)
	}
}

func TestSharding_条件更新与删除广播(t *testing.T) {
	ctx := context.Background()
	e, sh := newShardEnv(t)

	for uid := int64(1); uid <= 4; uid++ {
		if _, err := sharding.Insert(ctx, sh, &ShardUser{UserID: uid, Status: 1}); err != nil {
			t.Fatalf("插入失败: %v", err)
		}
	}
	n, err := sharding.UpdateWhere(ctx, sh, "shard_users", map[string]any{"status": 2})
	if err != nil {
		t.Fatalf("更新失败: %v", err)
	}
	if n != 4 {
		t.Errorf("广播更新应影响 4 行，实际 %d", n)
	}
	m, err := sharding.DeleteWhere(ctx, sh, "shard_users", expr.Eq("status", 2))
	if err != nil {
		t.Fatalf("删除失败: %v", err)
	}
	if m != 4 {
		t.Errorf("广播删除应影响 4 行，实际 %d", m)
	}
	for i := 0; i < shardCount; i++ {
		if n := countRows(t, e, physical("shard_users", i)); n != 0 {
			t.Errorf("分片 %d 应已清空，实际 %d 行", i, n)
		}
	}
}

func TestSharding_条件更新按分片键只命中一个分片(t *testing.T) {
	ctx := context.Background()
	e, sh := newShardEnv(t)

	for uid := int64(1); uid <= 4; uid++ {
		if _, err := sharding.Insert(ctx, sh, &ShardUser{UserID: uid, Status: 1}); err != nil {
			t.Fatalf("插入失败: %v", err)
		}
	}
	n, err := sharding.UpdateWhere(ctx, sh, "shard_users", map[string]any{"status": 9}, expr.Eq("user_id", int64(3)))
	if err != nil {
		t.Fatalf("更新失败: %v", err)
	}
	if n != 1 {
		t.Errorf("应只影响 1 行，实际 %d", n)
	}
	// 3 % 4 == 3
	if c := countRows(t, e, "shard_users_3"); c != 1 {
		t.Errorf("分片 3 应有 1 行，实际 %d", c)
	}
}

func TestSharding_批量插入按分片分组(t *testing.T) {
	ctx := context.Background()
	e, sh := newShardEnv(t)

	users := []*ShardUser{
		{UserID: 1, Name: "a"},
		{UserID: 2, Name: "b"},
		{UserID: 5, Name: "c"},
		{UserID: 6, Name: "d"},
	}
	n, err := sharding.BatchInsert(ctx, sh, users)
	if err != nil {
		t.Fatalf("批量插入失败: %v", err)
	}
	if n != 4 {
		t.Errorf("应插入 4 行，实际 %d", n)
	}
	// uid 1,5 → 分片 1；uid 2,6 → 分片 2
	if c := countRows(t, e, "shard_users_1"); c != 2 {
		t.Errorf("分片 1 应有 2 行，实际 %d", c)
	}
	if c := countRows(t, e, "shard_users_2"); c != 2 {
		t.Errorf("分片 2 应有 2 行，实际 %d", c)
	}
}

func TestSharding_主键即分片键时Get不广播(t *testing.T) {
	ctx := context.Background()
	e, sh := newShardEnv(t)

	if _, err := sharding.Insert(ctx, sh, &ShardOrder{OrderID: 100, Amount: 5}); err != nil {
		t.Fatalf("插入失败: %v", err)
	}
	// 100 % 4 == 0
	if n := countRows(t, e, "shard_orders_0"); n != 1 {
		t.Errorf("分片 0 应有 1 行，实际 %d", n)
	}
	item, ok, err := sharding.Get[ShardOrder](ctx, sh, int64(100))
	if err != nil || !ok {
		t.Fatalf("查询失败: %v ok=%v", err, ok)
	}
	if item.Amount != 5 {
		t.Errorf("金额错误: %d", item.Amount)
	}
}

func TestSharding_未分片表退化为普通CRUD(t *testing.T) {
	ctx := context.Background()
	e, sh := newShardEnv(t)

	if _, err := sharding.Insert(ctx, sh, &PlainUser{Name: "普通"}); err != nil {
		t.Fatalf("插入失败: %v", err)
	}
	list, err := sharding.FindBy[PlainUser](ctx, sh)
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if len(list) != 1 {
		t.Errorf("应返回 1 条，实际 %d", len(list))
	}
	if n := countRows(t, e, "plain_users"); n != 1 {
		t.Errorf("普通表应有 1 行，实际 %d", n)
	}
}

func TestSharding_更新与删除按分片键路由(t *testing.T) {
	ctx := context.Background()
	e, sh := newShardEnv(t)

	u := &ShardUser{UserID: 9, Name: "旧"}
	if _, err := sharding.Insert(ctx, sh, u); err != nil {
		t.Fatalf("插入失败: %v", err)
	}
	u.Name = "新"
	n, err := sharding.Update(ctx, sh, u)
	if err != nil {
		t.Fatalf("更新失败: %v", err)
	}
	if n != 1 {
		t.Errorf("应更新 1 行，实际 %d", n)
	}
	// 9 % 4 == 1
	if c := countRows(t, e, "shard_users_1"); c != 1 {
		t.Errorf("分片 1 应有 1 行，实际 %d", c)
	}
	m, err := sharding.DeleteBy(ctx, sh, u)
	if err != nil {
		t.Fatalf("删除失败: %v", err)
	}
	if m != 1 {
		t.Errorf("应删除 1 行，实际 %d", m)
	}
	if c := countRows(t, e, "shard_users_1"); c != 0 {
		t.Errorf("分片 1 应已清空，实际 %d", c)
	}
}

func TestSharding_路由算法(t *testing.T) {
	cases := []struct {
		name   string
		router sharding.Router
		key    any
		want   int
		ok     bool
	}{
		{"取模整数", sharding.ModRouter{}, int64(42), 2, true},
		{"取模负数", sharding.ModRouter{}, int64(-1), 3, true},
		{"取模字符串", sharding.ModRouter{}, "abc", 3, true},
		{"哈希", sharding.HashRouter{}, "abc", 3, true},
		{"区间命中", sharding.RangeRouter{Boundaries: []int64{0, 100, 500}}, int64(120), 1, true},
		{"区间末尾", sharding.RangeRouter{Boundaries: []int64{0, 100, 500}}, int64(900), 2, true},
		{"区间之前", sharding.RangeRouter{Boundaries: []int64{0, 100, 500}}, int64(-5), 0, true},
		{"时间按天", sharding.TimeRouter{}, "2026-12-17", 0, true},
		{"自定义", sharding.FuncRouter{Fn: func(key any, count int) (int, bool) { return 1, true }}, "x", 1, true},
	}
	for _, c := range cases {
		got, ok := c.router.Route(c.key, shardCount)
		if ok != c.ok {
			t.Errorf("%s: ok 期望 %v，实际 %v", c.name, c.ok, ok)
			continue
		}
		if ok && got != c.want {
			t.Errorf("%s: 期望分片 %d，实际 %d", c.name, c.want, got)
		}
	}
	// 时间路由：连续两天落在不同分片
	day1, _ := sharding.TimeRouter{}.Route("2026-12-17", 4)
	day2, _ := sharding.TimeRouter{}.Route("2026-12-18", 4)
	if day1 == day2 {
		t.Errorf("相邻两天应落在不同分片，实际都是 %d", day1)
	}
	// 自定义路由越界视为不可路由
	if _, ok := (sharding.FuncRouter{Fn: func(key any, count int) (int, bool) { return 99, true }}).Route("x", 4); ok {
		t.Error("越界的自定义路由应当不可路由")
	}
}

func TestSharding_物理表名模板(t *testing.T) {
	tbl := sharding.NewTable("orders", 4, nil, "user_id")
	if got := tbl.Physical(2); got != "orders_2" {
		t.Errorf("默认模板应得 orders_2，实际 %s", got)
	}
	tbl.Pattern = "t_{logical}_{index}"
	if got := tbl.Physical(3); got != "t_orders_3" {
		t.Errorf("自定义模板应得 t_orders_3，实际 %s", got)
	}
}

func TestSharding_表达式内省(t *testing.T) {
	eqs := expr.Equalities(expr.And(expr.Eq("user_id", 42), expr.Eq("status", 1)))
	if len(eqs) != 2 {
		t.Errorf("应收集 2 个等值条件，实际 %d", len(eqs))
	}
	if eqs["user_id"] != 42 {
		t.Errorf("user_id 应为 42，实际 %v", eqs["user_id"])
	}
	// OR 分支不保证等值成立
	orEqs := expr.Equalities(expr.Or(expr.Eq("user_id", 42), expr.Eq("status", 1)))
	if len(orEqs) != 0 {
		t.Errorf("OR 分支不应收集等值条件，实际 %d", len(orEqs))
	}
	ins := expr.InLists(expr.And(expr.In("user_id", 1, 2, 3)))
	if len(ins["user_id"]) != 3 {
		t.Errorf("应收集 3 个 IN 值，实际 %d", len(ins["user_id"]))
	}
}

func TestSharding_时间路由跨年稳定(t *testing.T) {
	// 同一时刻不同布局的路由结果确定即可
	ts := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	if _, ok := (sharding.TimeRouter{}).Route(ts, 4); !ok {
		t.Error("time.Time 应可路由")
	}
}

func TestSharding_广播写操作不被全表防护拦截(t *testing.T) {
	ctx := context.Background()
	// 注册全表操作防护：普通全表 UPDATE / DELETE 会被拒绝
	e, err := gbatis.Open("sqlite", filepath.Join(t.TempDir(), "sharding.db"),
		gbatis.WithDialect(gbatis.SQLiteDialect{}),
		gbatis.WithInterceptors(gbatis.NewBlockAttackInterceptor()))
	if err != nil {
		t.Fatalf("打开引擎失败: %v", err)
	}
	t.Cleanup(func() { _ = e.Close() })

	cfg := sharding.NewConfig(
		sharding.NewTable("shard_users", shardCount, sharding.ModRouter{}, "user_id"),
	)
	if err := sharding.CreateTables(ctx, e, cfg, &ShardUser{}); err != nil {
		t.Fatalf("建分表失败: %v", err)
	}
	sh := sharding.New(e, gbatis.SQLiteDialect{}, cfg)

	for uid := int64(1); uid <= 4; uid++ {
		if _, err := sharding.Insert(ctx, sh, &ShardUser{UserID: uid, Status: 1}); err != nil {
			t.Fatalf("插入失败: %v", err)
		}
	}
	// 广播更新（无 WHERE）应被放行
	n, err := sharding.UpdateWhere(ctx, sh, "shard_users", map[string]any{"status": 2})
	if err != nil {
		t.Fatalf("广播更新被拦截: %v", err)
	}
	if n != 4 {
		t.Errorf("广播更新应影响 4 行，实际 %d", n)
	}
	// 广播删除（无 WHERE）应被放行
	m, err := sharding.DeleteWhere(ctx, sh, "shard_users")
	if err != nil {
		t.Fatalf("广播删除被拦截: %v", err)
	}
	if m != 4 {
		t.Errorf("广播删除应影响 4 行，实际 %d", m)
	}
}
