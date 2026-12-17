package sharding

import (
	"fmt"
	"hash/fnv"
	"strconv"
	"strings"
	"time"
)

// Router 是分片路由算法：由分片键计算分片下标。
//
// 内置实现：
//
//	ModRouter    取模（整数直接取模，字符串按哈希取模）
//	HashRouter   哈希（统一按 FNV-1a 取模，字符串分布更均匀）
//	RangeRouter  区间（按边界把键划入区间）
//	TimeRouter   时间窗口（按天 / 月 / 年切片）
//	FuncRouter   自定义
type Router interface {
	// Route 计算分片下标，取值范围 [0, count)。
	//
	// ok 为 false 表示该分片键无法路由（例如类型不支持），
	// 此时读操作会广播到全部分片，写操作会报错。
	Route(key any, count int) (int, bool)
}

// ModRouter 取模路由：整数直接取模，字符串按 FNV 哈希取模。
type ModRouter struct{}

// Route 计算分片下标。
func (ModRouter) Route(key any, count int) (int, bool) {
	if count <= 0 {
		return 0, false
	}
	if v, ok := toInt64(key); ok {
		return normIndex(v, count), true
	}
	if s, ok := toString(key); ok {
		return normIndex(int64(hashString(s)), count), true
	}
	return 0, false
}

// HashRouter 哈希路由：任意键统一按 FNV-1a 哈希取模。
type HashRouter struct{}

// Route 计算分片下标。
func (HashRouter) Route(key any, count int) (int, bool) {
	if count <= 0 {
		return 0, false
	}
	s, ok := toString(key)
	if !ok {
		return 0, false
	}
	return normIndex(int64(hashString(s)), count), true
}

// RangeRouter 区间路由：按升序边界把键划入区间，区间序号即分片下标。
//
// 例如 Boundaries 为 [0, 100, 500} 时：
//
//	[0,100)   → 分片 0
//	[100,500) → 分片 1
//	[500,∞)   → 分片 2
type RangeRouter struct {
	// Boundaries 区间起点，必须升序；长度即区间数。
	Boundaries []int64
}

// Route 计算分片下标。
func (r RangeRouter) Route(key any, count int) (int, bool) {
	if count <= 0 || len(r.Boundaries) == 0 {
		return 0, false
	}
	v, ok := toInt64(key)
	if !ok {
		return 0, false
	}
	idx := 0
	for i, b := range r.Boundaries {
		if v >= b {
			idx = i
		}
	}
	if idx >= count {
		return 0, false
	}
	return idx, true
}

// TimeRouter 时间路由：把时间按窗口切片，窗口序号取模得到分片。
//
// 典型用法是按天分表：Layout 保持默认的 "2006-01-02"。
type TimeRouter struct {
	// Layout 时间格式，默认 "2006-01-02"（按天）。
	Layout string
	// Windows 每个分片覆盖的窗口数，默认 1。
	Windows int
}

// Route 计算分片下标。
func (r TimeRouter) Route(key any, count int) (int, bool) {
	if count <= 0 {
		return 0, false
	}
	layout := r.Layout
	if layout == "" {
		layout = "2006-01-02"
	}
	t, ok := toTime(key, layout)
	if !ok {
		return 0, false
	}
	windows := r.Windows
	if windows <= 0 {
		windows = 1
	}
	period := timePeriod(t, layout)
	return normIndex(period/int64(windows), count), true
}

// FuncRouter 自定义路由。
type FuncRouter struct {
	// Fn 由分片键与分片数计算分片下标。
	Fn func(key any, count int) (int, bool)
}

// Route 计算分片下标。
func (r FuncRouter) Route(key any, count int) (int, bool) {
	if r.Fn == nil || count <= 0 {
		return 0, false
	}
	idx, ok := r.Fn(key, count)
	if !ok {
		return 0, false
	}
	if idx < 0 || idx >= count {
		return 0, false
	}
	return idx, true
}

// ---------- 工具 ----------

// normIndex 把任意整数规整到 [0, count)。
func normIndex(v int64, count int) int {
	if count <= 0 {
		return 0
	}
	m := v % int64(count)
	if m < 0 {
		m += int64(count)
	}
	return int(m)
}

// hashString 计算 FNV-1a 哈希。
func hashString(s string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return h.Sum32()
}

// toInt64 尝试把键转换为整数。
func toInt64(key any) (int64, bool) {
	switch v := key.(type) {
	case int:
		return int64(v), true
	case int8:
		return int64(v), true
	case int16:
		return int64(v), true
	case int32:
		return int64(v), true
	case int64:
		return v, true
	case uint:
		return int64(v), true
	case uint8:
		return int64(v), true
	case uint16:
		return int64(v), true
	case uint32:
		return int64(v), true
	case uint64:
		return int64(v), true
	case string:
		if n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
			return n, true
		}
	}
	return 0, false
}

// toString 尝试把键转换为字符串。
func toString(key any) (string, bool) {
	switch v := key.(type) {
	case string:
		return v, true
	case []byte:
		return string(v), true
	case fmt.Stringer:
		return v.String(), true
	}
	if n, ok := toInt64(key); ok {
		return strconv.FormatInt(n, 10), true
	}
	return "", false
}

// toTime 尝试把键解析为时间。
func toTime(key any, layout string) (time.Time, bool) {
	if layout == "" {
		layout = "2006-01-02"
	}
	switch v := key.(type) {
	case time.Time:
		return v, true
	case *time.Time:
		if v == nil {
			return time.Time{}, false
		}
		return *v, true
	case string:
		if t, err := time.Parse(layout, v); err == nil {
			return t, true
		}
		// 退化为常见格式
		for _, l := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02"} {
			if t, err := time.Parse(l, v); err == nil {
				return t, true
			}
		}
	}
	return time.Time{}, false
}

// timePeriod 计算时间所在的周期序号（按布局粒度：年 / 月 / 日）。
func timePeriod(t time.Time, layout string) int64 {
	switch {
	case strings.Contains(layout, "01-02"):
		return t.Unix() / 86400
	case strings.Contains(layout, "-01"):
		return int64(t.Year())*12 + int64(t.Month()-1)
	default:
		return int64(t.Year())
	}
}
