package gbatis_test

// 跨语言 SQL 语料对照 · 分片层（Go 侧）。
//
// 语料的 sharding 段描述**分片意图**（写入路由 / 命中查询 / 广播 / 计数 /
// 条件更新删 / 全局排序 / 全局分页），各语言用自己的分片 API 表达，
// 断言**与路由算法无关**的不变量（取模 / 哈希都能过）。
//
// 运行：go test -run TestSQLCorpusSharding_ -v

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"gitee.com/gbatis/gbatis/v2"
	"gitee.com/gbatis/gbatis/v2/expr"
	"gitee.com/gbatis/gbatis/v2/metadata"
	"gitee.com/gbatis/gbatis/v2/sharding"

	_ "modernc.org/sqlite"
)

// ---------- 语料里的分片段 ----------

type shardCorpus struct {
	Table      string           `json:"table"`
	ShardKey   string           `json:"shard_key"`
	ShardCount int              `json:"shard_count"`
	Columns    []string         `json:"columns"`
	Rows       []shardSeedRow   `json:"rows"`
	Cases      []json.RawMessage `json:"cases"`
}

type shardSeedRow struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	UserID int64  `json:"user_id"`
}

// CorpusShardUser 是分片语料实体：分片键 user_id。
//
// 表名用 RegisterTable 显式指定成语料里的逻辑表名（t_user）——
// 默认推导会是结构体名的蛇形 + 复数，与语料对不上。
type CorpusShardUser struct {
	ID     int64  `gbatis:"column:id;primaryKey"`
	Name   string `gbatis:"column:name"`
	UserID int64  `gbatis:"column:user_id"`
}

func init() {
	metadata.RegisterTable[CorpusShardUser]("t_user")
}

func loadShardCorpus(t *testing.T) *shardCorpus {
	t.Helper()
	path := filepath.Join("testdata", "sql_corpus", "corpus.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取语料失败: %v", err)
	}
	var wrapper struct {
		Sharding *shardCorpus `json:"sharding"`
	}
	if err := json.Unmarshal(raw, &wrapper); err != nil {
		t.Fatalf("解析语料失败: %v", err)
	}
	if wrapper.Sharding == nil {
		t.Fatal("语料里没有 sharding 段")
	}
	return wrapper.Sharding
}

// newShardCorpusEnv 搭分片环境：逻辑表 + N 张物理表。
func newShardCorpusEnv(t *testing.T, c *shardCorpus) (*gbatis.Engine, *sharding.Sharding) {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "corpus-sharding.db")
	e, err := gbatis.Open("sqlite", dsn, gbatis.WithDialect(gbatis.SQLiteDialect{}))
	if err != nil {
		t.Fatalf("打开引擎失败: %v", err)
	}
	t.Cleanup(func() { _ = e.Close() })

	ctx := context.Background()
	cfg := sharding.NewConfig(
		sharding.NewTable(c.Table, c.ShardCount, sharding.ModRouter{}, c.ShardKey),
	)
	if err := sharding.CreateTables(ctx, e, cfg, &CorpusShardUser{}); err != nil {
		t.Fatalf("建分表失败: %v", err)
	}
	return e, sharding.New(e, gbatis.SQLiteDialect{}, cfg)
}

// ---------- 用例 ----------

func TestSQLCorpusSharding_MatchesPython(t *testing.T) {
	c := loadShardCorpus(t)
	ctx := context.Background()
	_, sh := newShardCorpusEnv(t, c)

	total := int64(len(c.Rows))

	// 写入按分片键路由
	for _, row := range c.Rows {
		if _, err := sharding.Insert(ctx, sh, &CorpusShardUser{
			ID:     row.ID,
			Name:   row.Name,
			UserID: row.UserID,
		}); err != nil {
			t.Fatalf("写入失败: %v", err)
		}
	}

	// 计数 = 各分片之和
	count, err := sharding.CountBy[CorpusShardUser](ctx, sh)
	if err != nil {
		t.Fatalf("计数失败: %v", err)
	}
	if count != total {
		t.Fatalf("写入后总数不对：期望 %d 实际 %d", total, count)
	}

	// 命中查询：只返回该分片键所在的分片
	hit, err := sharding.FindBy[CorpusShardUser](ctx, sh, expr.Eq(c.ShardKey, 1))
	if err != nil {
		t.Fatalf("命中查询失败: %v", err)
	}
	wantHit := int64(0)
	for _, row := range c.Rows {
		if row.UserID == 1 {
			wantHit++
		}
	}
	if int64(len(hit)) != wantHit {
		t.Fatalf("命中查询行数不对：期望 %d 实际 %d", wantHit, len(hit))
	}

	// 广播查询：全部
	all, err := sharding.FindBy[CorpusShardUser](ctx, sh)
	if err != nil {
		t.Fatalf("广播查询失败: %v", err)
	}
	if int64(len(all)) != total {
		t.Fatalf("广播查询行数不对：期望 %d 实际 %d", total, len(all))
	}

	// 按分片键更新：只影响该键的行
	affected, err := sharding.UpdateWhere(ctx, sh, c.Table,
		map[string]any{"name": "改"}, expr.Eq(c.ShardKey, 1))
	if err != nil {
		t.Fatalf("按键更新失败: %v", err)
	}
	if affected != wantHit {
		t.Fatalf("按键更新影响行数不对：期望 %d 实际 %d", wantHit, affected)
	}

	// 全局排序（合并后排序）
	sorted, err := sharding.FindByOrder[CorpusShardUser](ctx, sh,
		sharding.SortKey{Column: "id", Desc: false})
	if err != nil {
		t.Fatalf("全局排序失败: %v", err)
	}
	if len(sorted) != len(c.Rows) {
		t.Fatalf("排序后行数不对：期望 %d 实际 %d", len(c.Rows), len(sorted))
	}
	for i := 1; i < len(sorted); i++ {
		if sorted[i-1].ID > sorted[i].ID {
			t.Fatalf("合并后不是全局有序：%d 出现在 %d 之前", sorted[i-1].ID, sorted[i].ID)
		}
	}

	// 全局分页：查询 → 排序 → 切片；总数是全部匹配行数
	page, size := 2, 2
	items, pageTotal, err := sharding.FindByPage[CorpusShardUser](ctx, sh,
		sharding.SortKey{Column: "id", Desc: false}, page, size)
	if err != nil {
		t.Fatalf("全局分页失败: %v", err)
	}
	if pageTotal != total {
		t.Fatalf("分页总数不对：期望 %d 实际 %d", total, pageTotal)
	}
	if len(items) != size {
		t.Fatalf("第 2 页条数不对：期望 %d 实际 %d", size, len(items))
	}
	if items[0].ID != 3 || items[1].ID != 4 {
		t.Fatalf("第 2 页内容不对：实际 %d,%d", items[0].ID, items[1].ID)
	}

	// 广播删除：全部
	deleted, err := sharding.DeleteWhere(ctx, sh, c.Table)
	if err != nil {
		t.Fatalf("广播删除失败: %v", err)
	}
	if deleted != total {
		t.Fatalf("广播删除条数不对：期望 %d 实际 %d", total, deleted)
	}
	left, err := sharding.CountBy[CorpusShardUser](ctx, sh)
	if err != nil {
		t.Fatalf("计数失败: %v", err)
	}
	if left != 0 {
		t.Fatalf("删除后应为空：实际 %d", left)
	}

	// 供对照脚本统计（Rust 侧同款）
	fmt.Printf("corpus cases: %d\n", len(c.Cases))
}
