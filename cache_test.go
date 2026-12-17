package gbatis

import (
	"context"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

// CacheUser 用于缓存测试的实体。
type CacheUser struct {
	ID   uint   `gbatis:"column:id;primaryKey;autoIncrement"`
	Name string `gbatis:"column:name;size:100"`
}

// CacheOrder 同样映射到 users 表 —— 用于验证「缓存键必须含实体类型」。
type CacheOrder struct {
	ID   uint `gbatis:"column:id;primaryKey"`
	Name string
}

// TableName 让两个实体映射到同一张表。
func (c *CacheOrder) TableName() string { return "cache_users" }

func newCacheEngine(t *testing.T) *Engine {
	t.Helper()
	e, err := Open("sqlite", "file:cache?mode=memory&cache=shared",
		WithDialect(SQLiteDialect{}), WithCache(NewMemoryCache(0)))
	if err != nil {
		t.Fatalf("打开引擎失败: %v", err)
	}
	t.Cleanup(func() { _ = e.Close() })
	if err := NewMigrator(e).CreateTable(context.Background(), &CacheUser{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}
	return e
}

func TestCache_SessionL1(t *testing.T) {
	ctx := context.Background()
	e := newCacheEngine(t)
	Insert(ctx, e, SQLiteDialect{}, &CacheUser{Name: "a"})

	s := e.NewSession()
	defer s.Close()

	// 第一次查库，第二次应命中一级缓存
	_, err := SessionFindBy[CacheUser](ctx, s, Eq("name", "a"))
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if s.l1.Len() == 0 {
		t.Error("一级缓存未写入")
	}
	// 直接改库，缓存应仍返回旧值（说明命中了缓存）
	Update(ctx, e, SQLiteDialect{}, &CacheUser{ID: 1, Name: "b"})
	users, err := SessionFindBy[CacheUser](ctx, s, Eq("name", "a"))
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if len(users) != 1 || users[0].Name != "a" {
		t.Errorf("一级缓存未命中: %+v", users)
	}
}

func TestCache_L2InvalidateOnWrite(t *testing.T) {
	ctx := context.Background()
	e := newCacheEngine(t)
	Insert(ctx, e, SQLiteDialect{}, &CacheUser{Name: "a"})

	// 会话1 填充二级缓存
	s1 := e.NewSession()
	defer s1.Close()
	if _, err := SessionFindBy[CacheUser](ctx, s1, Eq("name", "a")); err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if e.Cache().Len() == 0 {
		t.Fatal("二级缓存未写入")
	}

	// 写入后该表缓存应被整表清空
	Update(ctx, e, SQLiteDialect{}, &CacheUser{ID: 1, Name: "b"})
	if e.Cache().Len() != 0 {
		t.Errorf("写入后二级缓存未失效，剩余 %d 条", e.Cache().Len())
	}

	// 新会话应查到新值
	s2 := e.NewSession()
	defer s2.Close()
	users, err := SessionFindBy[CacheUser](ctx, s2, Eq("name", "b"))
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if len(users) != 1 || users[0].Name != "b" {
		t.Errorf("缓存失效后未读到新值: %+v", users)
	}
}

func TestCache_KeyIncludesEntityType(t *testing.T) {
	// 同一张表、同一 SQL，但实体类型不同 → 缓存键必须不同
	meta1, _ := MetaOf(&CacheUser{})
	meta2, _ := MetaOf(&CacheOrder{})
	k1 := cacheKey(meta1.Table, meta1.Type.String(), "SELECT * FROM cache_users", nil)
	k2 := cacheKey(meta2.Table, meta2.Type.String(), "SELECT * FROM cache_users", nil)
	if k1 == k2 {
		t.Error("缓存键未包含实体类型，不同实体会串数据")
	}
}

func TestCache_MemoryCacheLRU(t *testing.T) {
	c := NewMemoryCache(2)
	c.Set("a", 1, 0)
	c.Set("b", 2, 0)
	c.Set("c", 3, 0) // 触发淘汰
	if _, ok := c.Get("a"); ok {
		t.Error("最久未使用的键应被淘汰")
	}
	if _, ok := c.Get("c"); !ok {
		t.Error("新键应存在")
	}
	if c.Len() != 2 {
		t.Errorf("缓存大小错误: %d", c.Len())
	}
}

func TestCache_MemoryCacheTTL(t *testing.T) {
	c := NewMemoryCache(0)
	now := time.Now()
	c.now = func() time.Time { return now }
	c.Set("k", "v", time.Second)
	if _, ok := c.Get("k"); !ok {
		t.Error("未过期的键应存在")
	}
	now = now.Add(2 * time.Second)
	if _, ok := c.Get("k"); ok {
		t.Error("过期的键应失效")
	}
}

func TestCache_NamespaceClearTable(t *testing.T) {
	nc := NewNamespaceCache(NewMemoryCache(0))
	nc.Set("t1", "k1", "v", 0)
	nc.Set("t1", "k2", "v", 0)
	nc.Set("t2", "k3", "v", 0)
	if nc.Len() != 3 {
		t.Errorf("缓存条目数错误: %d", nc.Len())
	}
	nc.ClearTable("t1")
	if nc.Len() != 1 {
		t.Errorf("清表后应剩 1 条，实际 %d", nc.Len())
	}
	if _, ok := nc.Get("t2", "k3"); !ok {
		t.Error("其它表的缓存不应被清掉")
	}
}

func TestCache_SessionWithTx(t *testing.T) {
	ctx := context.Background()
	e := newCacheEngine(t)
	tx, err := e.Begin(ctx)
	if err != nil {
		t.Fatalf("开启事务失败: %v", err)
	}
	s := e.NewSessionWithTx(tx)
	defer s.Close()

	Insert(ctx, tx, SQLiteDialect{}, &CacheUser{Name: "tx"})
	users, err := SessionFindBy[CacheUser](ctx, s, Eq("name", "tx"))
	if err != nil {
		t.Fatalf("事务内查询失败: %v", err)
	}
	if len(users) != 1 {
		t.Errorf("事务内查询结果错误: %d", len(users))
	}
	if err := tx.Rollback(); err != nil {
		t.Fatalf("回滚失败: %v", err)
	}
}
