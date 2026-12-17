package cache

import (
	"gitee.com/gbatis/gbatis/v2/metadata"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

// KeyUser 与 KeyOrder 是两个不同的实体类型（用于验证缓存键含实体类型）。
type KeyUser struct {
	ID uint `gbatis:"column:id;primaryKey"`
}

// KeyOrder 与 KeyUser 结构相同但类型不同。
type KeyOrder struct {
	ID uint `gbatis:"column:id;primaryKey"`
}

func TestCache_KeyIncludesEntityType(t *testing.T) {
	// 同一张表、同一 SQL，但实体类型不同 → 缓存键必须不同
	meta1, _ := metadata.MetaOf(&KeyUser{})
	meta2, _ := metadata.MetaOf(&KeyOrder{})
	k1 := Key(meta1.Table, meta1.Type.String(), "SELECT * FROM cache_users", nil)
	k2 := Key(meta2.Table, meta2.Type.String(), "SELECT * FROM cache_users", nil)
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
