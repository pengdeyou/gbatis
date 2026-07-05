// ==========================================
// gbatis Field Types (v1.0.30+)
// ==========================================
// 自定义字段类型: 自动 marshal/unmarshal, 与原生 SQL 兼容
//
// 提供:
//   - JSON     : 自动 serialize (struct/map/slice → string)
//   - Enum     : 白名单校验 (string 限定取值)
//   - TimeRange: [start, end] 复合时间段
//
// 用法:
//
//   type Product struct {
//       ID      int64                       `gbatis:"primaryKey;column:id"`
//       Tags    gbatis.JSON[[]string]       `gbatis:"column:tags"`         // DB TEXT
//       Status  gbatis.Enum[OrderStatus]    `gbatis:"column:status"`       // DB VARCHAR
//       Active  gbatis.TimeRange            `gbatis:"column:active_period"`
//   }
//
//   p := Product{
//       Tags:   gbatis.JSONOf([]string{"a", "b"}),
//       Status: gbatis.EnumOf(OrderStatusPending),
//   }
//   db.Create(&p)   // 自动转字符串

package gbatis

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"time"
)

// ============== JSON[T] ==============

// JSON 自动 JSON 序列化的泛型字段
type JSON[T any] struct {
	Data  T      // 内部存储
	Valid bool   // 是否有效 (非 NULL)
	Raw   string // 原始字符串 (从 DB 读出时)
}

// JSONOf 构造 JSON 字段
func JSONOf[T any](v T) JSON[T] {
	return JSON[T]{Data: v, Valid: true}
}

// JSONNull 构造空 JSON
func JSONNull[T any]() JSON[T] {
	var zero T
	return JSON[T]{Data: zero, Valid: false}
}

// MarshalJSON
func (j JSON[T]) MarshalJSON() ([]byte, error) {
	if !j.Valid {
		return []byte("null"), nil
	}
	return json.Marshal(j.Data)
}

// UnmarshalJSON
func (j *JSON[T]) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		j.Valid = false
		var zero T
		j.Data = zero
		return nil
	}
	if err := json.Unmarshal(data, &j.Data); err != nil {
		return err
	}
	j.Valid = true
	return nil
}

// Scan 实现 sql.Scanner
func (j *JSON[T]) Scan(src interface{}) error {
	if src == nil {
		j.Valid = false
		var zero T
		j.Data = zero
		return nil
	}
	var s string
	switch v := src.(type) {
	case string:
		s = v
	case []byte:
		s = string(v)
	default:
		return fmt.Errorf("gbatis: JSON.Scan 不支持类型 %T", src)
	}
	j.Raw = s
	if s == "" {
		j.Valid = false
		return nil
	}
	if err := json.Unmarshal([]byte(s), &j.Data); err != nil {
		return fmt.Errorf("gbatis: JSON.Scan 反序列化失败: %w", err)
	}
	j.Valid = true
	return nil
}

// Value 实现 driver.Valuer
func (j JSON[T]) Value() (driver.Value, error) {
	if !j.Valid {
		return nil, nil
	}
	b, err := json.Marshal(j.Data)
	if err != nil {
		return nil, err
	}
	return string(b), nil
}

// String
func (j JSON[T]) String() string {
	b, _ := json.Marshal(j.Data)
	return string(b)
}

// Get 取内部值
func (j JSON[T]) Get() T {
	return j.Data
}

// ============== Enum[T] ==============

// Enum 枚举类型 (string-based)
type Enum[T ~string] struct {
	Data  T // 内部值
	Valid bool
}

// EnumOf 构造枚举值
func EnumOf[T ~string](v T) Enum[T] {
	return Enum[T]{Data: v, Valid: true}
}

// Scan
func (e *Enum[T]) Scan(src interface{}) error {
	if src == nil {
		e.Valid = false
		return nil
	}
	var s string
	switch v := src.(type) {
	case string:
		s = v
	case []byte:
		s = string(v)
	default:
		return fmt.Errorf("gbatis: Enum.Scan 不支持类型 %T", src)
	}
	e.Data = T(s)
	e.Valid = true
	return nil
}

// Value
func (e Enum[T]) Value() (driver.Value, error) {
	if !e.Valid {
		return nil, nil
	}
	return string(e.Data), nil
}

// String
func (e Enum[T]) String() string {
	return string(e.Data)
}

// Get 取内部值
func (e Enum[T]) Get() T {
	return e.Data
}

// ============== TimeRange ==============

// TimeRange 时间段 [Start, End]
//
// 用法: 优惠券有效期、订单活动期、用户试用期限等
//   DB: 存为 JSON {start:..., end:...}
type TimeRange struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

// NewTimeRange 创建时间段
func NewTimeRange(start, end time.Time) TimeRange {
	return TimeRange{Start: start, End: end}
}

// Contains 判断 t 是否在区间内
func (r TimeRange) Contains(t time.Time) bool {
	return !t.Before(r.Start) && !t.After(r.End)
}

// Overlaps 判断两个区间是否重叠
func (r TimeRange) Overlaps(other TimeRange) bool {
	return !r.End.Before(other.Start) && !other.End.Before(r.Start)
}

// Duration 区间长度
func (r TimeRange) Duration() time.Duration {
	return r.End.Sub(r.Start)
}

// IsZero 是否为零值
func (r TimeRange) IsZero() bool {
	return r.Start.IsZero() && r.End.IsZero()
}

// Scan
func (r *TimeRange) Scan(src interface{}) error {
	if src == nil {
		*r = TimeRange{}
		return nil
	}
	var s string
	switch v := src.(type) {
	case string:
		s = v
	case []byte:
		s = string(v)
	default:
		return fmt.Errorf("gbatis: TimeRange.Scan 不支持 %T", src)
	}
	return json.Unmarshal([]byte(s), r)
}

// Value
func (r TimeRange) Value() (driver.Value, error) {
	if r.IsZero() {
		return nil, nil
	}
	b, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	return string(b), nil
}

// ============== 便利别名 ==============

// JSONObject = JSON[map[string]interface{}]
type JSONObject = JSON[map[string]interface{}]

// JSONArray = JSON[[]interface{}]
type JSONArray = JSON[[]interface{}]

// JSONStringMap = JSON[map[string]string]
type JSONStringMap = JSON[map[string]string]