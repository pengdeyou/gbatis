package sharding_test

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"gitee.com/gbatis/gbatis/v2"
	"gitee.com/gbatis/gbatis/v2/expr"
	"gitee.com/gbatis/gbatis/v2/sharding"
)

// ShardSortUser 是排序测试实体。
type ShardSortUser struct {
	ID     int64  `gbatis:"column:id;primaryKey;autoIncrement"`
	UserID int64  `gbatis:"column:user_id"`
	Age    int    `gbatis:"column:age"`
	Name   string `gbatis:"column:name"`
}

// newSortEnv 搭建排序测试环境（独立逻辑表 shard_sort_users）。
func newSortEnv(t *testing.T) (*gbatis.Engine, *sharding.Sharding) {
	t.Helper()
	e, err := gbatis.Open("sqlite", filepath.Join(t.TempDir(), "sort.db"),
		gbatis.WithDialect(gbatis.SQLiteDialect{}))
	if err != nil {
		t.Fatalf("打开引擎失败: %v", err)
	}
	t.Cleanup(func() { _ = e.Close() })
	cfg := sharding.NewConfig(
		sharding.NewTable("shard_sort_users", shardCount, sharding.ModRouter{}, "user_id"))
	if err := sharding.CreateTables(context.Background(), e, cfg, &ShardSortUser{}); err != nil {
		t.Fatalf("建分表失败: %v", err)
	}
	return e, sharding.New(e, gbatis.SQLiteDialect{}, cfg)
}

func TestSharding_跨分片全局排序(t *testing.T) {
	ctx := context.Background()
	e, sh := newSortEnv(t)

	for _, u := range []*ShardSortUser{
		{UserID: 1, Age: 30, Name: "c"},
		{UserID: 2, Age: 10, Name: "a"},
		{UserID: 3, Age: 20, Name: "b"},
		{UserID: 4, Age: 25, Name: "d"},
	} {
		if _, err := sharding.Insert(ctx, sh, u); err != nil {
			t.Fatalf("插入失败: %v", err)
		}
	}
	// 物理表确认数据确实分散在多个分片
	shards := 0
	for i := 0; i < shardCount; i++ {
		if countRows(t, e, fmt.Sprintf("shard_sort_users_%d", i)) > 0 {
			shards++
		}
	}
	if shards < 2 {
		t.Fatalf("测试前提不成立：数据应分散在多个分片，实际 %d", shards)
	}

	// 升序
	rows, err := sharding.FindByOrder[ShardSortUser](ctx, sh, sharding.SortKey{Column: "age"})
	if err != nil {
		t.Fatalf("排序查询失败: %v", err)
	}
	if len(rows) != 4 {
		t.Fatalf("应返回 4 条，实际 %d", len(rows))
	}
	for i, want := range []int{10, 20, 25, 30} {
		if rows[i].Age != want {
			t.Errorf("升序第 %d 条应为 age=%d，实际 %d", i, want, rows[i].Age)
		}
	}

	// 倒序
	desc, err := sharding.FindByOrder[ShardSortUser](ctx, sh, sharding.SortKey{Column: "age", Desc: true})
	if err != nil {
		t.Fatalf("倒序查询失败: %v", err)
	}
	for i, want := range []int{30, 25, 20, 10} {
		if desc[i].Age != want {
			t.Errorf("倒序第 %d 条应为 age=%d，实际 %d", i, want, desc[i].Age)
		}
	}

	// 排序列不存在 → 报错
	if _, err := sharding.FindByOrder[ShardSortUser](ctx, sh, sharding.SortKey{Column: "no_such_col"}); err == nil {
		t.Error("排序列不存在时应当报错")
	}
}

func TestSharding_跨分片分页(t *testing.T) {
	ctx := context.Background()
	_, sh := newSortEnv(t)

	for uid := int64(1); uid <= 5; uid++ {
		if _, err := sharding.Insert(ctx, sh, &ShardSortUser{UserID: uid, Age: int(uid * 10)}); err != nil {
			t.Fatalf("插入失败: %v", err)
		}
	}

	page, total, err := sharding.FindByPage[ShardSortUser](ctx, sh, sharding.SortKey{Column: "age"}, 2, 2)
	if err != nil {
		t.Fatalf("分页查询失败: %v", err)
	}
	if total != 5 {
		t.Errorf("总条数应为 5，实际 %d", total)
	}
	if len(page) != 2 {
		t.Fatalf("每页应为 2 条，实际 %d", len(page))
	}
	if page[0].Age != 30 || page[1].Age != 40 {
		t.Errorf("第 2 页应为 age 30,40，实际 %d,%d", page[0].Age, page[1].Age)
	}

	// 超出范围的页 → 空页但总数不变
	empty, total, err := sharding.FindByPage[ShardSortUser](ctx, sh, sharding.SortKey{Column: "age"}, 9, 2)
	if err != nil {
		t.Fatalf("分页查询失败: %v", err)
	}
	if len(empty) != 0 || total != 5 {
		t.Errorf("越界页应为空且总数为 5，实际 %d 条 / 总数 %d", len(empty), total)
	}

	// 带分片键条件时只查命中的分片
	one, total, err := sharding.FindByPage[ShardSortUser](ctx, sh, sharding.SortKey{Column: "age"}, 1, 10,
		expr.Eq("user_id", int64(3)))
	if err != nil {
		t.Fatalf("分页查询失败: %v", err)
	}
	if len(one) != 1 || total != 1 {
		t.Errorf("带分片键应只返回 1 条，实际 %d 条 / 总数 %d", len(one), total)
	}
}
