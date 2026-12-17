// Package cache 提供一级与二级缓存实现。
//
// 一级缓存（Session 级）：MemoryCache，带 LRU 淘汰与 TTL。
// 二级缓存（Engine 级）：NamespaceCache，按表命名空间组织，写入时整表失效。
//
// **缓存键必须包含实体类型**：同一张表可能映射到不同的实体类型，
// 若只用表名会串数据。
package cache

import (
	"container/list"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sync"
	"time"
)

// Cache 是缓存接口。
type Cache interface {
	// Get 读取缓存值。
	Get(key string) (any, bool)
	// Set 写入缓存值，ttl 为 0 表示永不过期。
	Set(key string, value any, ttl time.Duration)
	// Delete 删除指定键。
	Delete(key string)
	// Clear 清空缓存。
	Clear()
	// Len 返回缓存条目数。
	Len() int
}

// cacheEntry 是缓存条目。
type cacheEntry struct {
	key      string
	value    any
	expireAt time.Time // 零值表示不过期
	element  *list.Element
}

// MemoryCache 是带 LRU 淘汰与 TTL 的内存缓存。
type MemoryCache struct {
	mu      sync.Mutex
	entries map[string]*cacheEntry
	order   *list.List // 最近使用在前
	maxSize int
	// now 可注入，便于测试 TTL 行为。
	now func() time.Time
}

// NewMemoryCache 创建内存缓存，maxSize <= 0 表示不限制。
func NewMemoryCache(maxSize int) *MemoryCache {
	return &MemoryCache{
		entries: map[string]*cacheEntry{},
		order:   list.New(),
		maxSize: maxSize,
		now:     time.Now,
	}
}

// Get 读取缓存值，过期的条目会被惰性清理。
func (c *MemoryCache) Get(key string) (any, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok {
		return nil, false
	}
	if e.expireAt.IsZero() == false && c.now().After(e.expireAt) {
		c.removeLocked(e)
		return nil, false
	}
	c.order.MoveToFront(e.element)
	return e.value, true
}

// Set 写入缓存值。
func (c *MemoryCache) Set(key string, value any, ttl time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.entries[key]; ok {
		e.value = value
		e.element.Value = e
		if ttl > 0 {
			e.expireAt = c.now().Add(ttl)
		} else {
			e.expireAt = time.Time{}
		}
		c.order.MoveToFront(e.element)
		return
	}
	e := &cacheEntry{key: key, value: value}
	if ttl > 0 {
		e.expireAt = c.now().Add(ttl)
	}
	e.element = c.order.PushFront(e)
	c.entries[key] = e
	c.evictLocked()
}

// Delete 删除指定键。
func (c *MemoryCache) Delete(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.entries[key]; ok {
		c.removeLocked(e)
	}
}

// Clear 清空缓存。
func (c *MemoryCache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = map[string]*cacheEntry{}
	c.order.Init()
}

// Len 返回缓存条目数。
func (c *MemoryCache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}

// removeLocked 删除条目（调用方需持有锁）。
func (c *MemoryCache) removeLocked(e *cacheEntry) {
	delete(c.entries, e.key)
	c.order.Remove(e.element)
}

// evictLocked 按 LRU 淘汰超量条目（调用方需持有锁）。
func (c *MemoryCache) evictLocked() {
	if c.maxSize <= 0 {
		return
	}
	for len(c.entries) > c.maxSize {
		back := c.order.Back()
		if back == nil {
			return
		}
		e := back.Value.(*cacheEntry)
		c.removeLocked(e)
	}
}

// NamespaceCache 是按表命名空间组织的二级缓存。
//
// 写入某张表时，该表命名空间下的**全部**缓存都会被清空
// （与 jBatis 的整表失效策略一致，避免脏读）。
type NamespaceCache struct {
	cache Cache
	mu    sync.RWMutex
	// tables 记录每个表命名空间用到的键。
	tables map[string]map[string]struct{}
}

// NewNamespaceCache 创建命名空间缓存。
func NewNamespaceCache(cache Cache) *NamespaceCache {
	if cache == nil {
		cache = NewMemoryCache(0)
	}
	return &NamespaceCache{cache: cache, tables: map[string]map[string]struct{}{}}
}

// Set 写入某表命名空间的缓存。
func (n *NamespaceCache) Set(table, key string, value any, ttl time.Duration) {
	n.mu.Lock()
	if _, ok := n.tables[table]; !ok {
		n.tables[table] = map[string]struct{}{}
	}
	n.tables[table][key] = struct{}{}
	n.mu.Unlock()
	n.cache.Set(key, value, ttl)
}

// Get 读取某表命名空间的缓存。
func (n *NamespaceCache) Get(table, key string) (any, bool) {
	n.mu.RLock()
	_, ok := n.tables[table][key]
	n.mu.RUnlock()
	if !ok {
		return nil, false
	}
	return n.cache.Get(key)
}

// ClearTable 清空某张表的全部缓存（写入操作后调用）。
func (n *NamespaceCache) ClearTable(table string) {
	n.mu.Lock()
	keys, ok := n.tables[table]
	if !ok {
		n.mu.Unlock()
		return
	}
	delete(n.tables, table)
	n.mu.Unlock()
	for k := range keys {
		n.cache.Delete(k)
	}
}

// Clear 清空全部缓存。
func (n *NamespaceCache) Clear() {
	n.mu.Lock()
	n.tables = map[string]map[string]struct{}{}
	n.mu.Unlock()
	n.cache.Clear()
}

// Len 返回缓存条目总数。
func (n *NamespaceCache) Len() int { return n.cache.Len() }

// CacheKey 生成缓存键（对外暴露，便于测试与自定义缓存实现）。
//
// **键中必须包含实体类型**：同一张表可能映射到不同的实体类型，
// 若只用表名会串数据（这是 jBatis 踩过的坑）。
func Key(table, entityType, sql string, args ...any) string {
	h := sha256.New()
	h.Write([]byte(entityType))
	h.Write([]byte{0})
	h.Write([]byte(sql))
	for _, a := range args {
		h.Write([]byte{0})
		fmt.Fprintf(h, "%v", a)
	}
	return table + ":" + hex.EncodeToString(h.Sum(nil))
}
