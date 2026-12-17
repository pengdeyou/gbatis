// Package internal 提供 gbatis 内部共享的底层工具。
//
// 该包不对外承诺 API，仅供 gbatis 各子包使用。
package internal

import (
	"fmt"
	"reflect"
	"strings"
)

// DerefValue 解引用指针字段，非指针原样返回。
func DerefValue(v reflect.Value) any {
	if v.Kind() == reflect.Ptr {
		if v.IsNil() {
			return nil
		}
		return v.Elem().Interface()
	}
	return v.Interface()
}

// IsZeroValue 判断字段是否为零值。
func IsZeroValue(v reflect.Value) bool {
	if !v.IsValid() {
		return true
	}
	if v.Kind() == reflect.Ptr {
		return v.IsNil()
	}
	return v.IsZero()
}

// Indirect 解包 interface 与指针，返回结构体值。
func Indirect(v reflect.Value) reflect.Value {
	for v.Kind() == reflect.Interface || v.Kind() == reflect.Ptr {
		if v.IsNil() {
			return v
		}
		v = v.Elem()
	}
	return v
}

// ToInt64 把任意整数类型转为 int64。
func ToInt64(v any) int64 {
	switch n := v.(type) {
	case int:
		return int64(n)
	case int8:
		return int64(n)
	case int16:
		return int64(n)
	case int32:
		return int64(n)
	case int64:
		return n
	case uint:
		return int64(n)
	case uint8:
		return int64(n)
	case uint16:
		return int64(n)
	case uint32:
		return int64(n)
	case uint64:
		return int64(n)
	default:
		return 0
	}
}

// NormalizeKey 把键值归一化为可比较的形式。
//
// 数据库扫描出的值是 int64，而结构体字段可能是 uint/uint64 等，直接比较会失配。
func NormalizeKey(v any) any {
	switch n := v.(type) {
	case int:
		return int64(n)
	case int8:
		return int64(n)
	case int16:
		return int64(n)
	case int32:
		return int64(n)
	case int64:
		return n
	case uint:
		return int64(n)
	case uint8:
		return int64(n)
	case uint16:
		return int64(n)
	case uint32:
		return int64(n)
	case uint64:
		return int64(n)
	case []byte:
		return string(n)
	default:
		return v
	}
}

// ToString 把任意值转为字符串。
func ToString(v any) string {
	switch s := v.(type) {
	case string:
		return s
	case []byte:
		return string(s)
	case nil:
		return ""
	default:
		return fmt.Sprintf("%v", s)
	}
}

// ToBool 把数据库值转为布尔。
func ToBool(v any) (bool, error) {
	switch v := v.(type) {
	case bool:
		return v, nil
	case int64:
		return v != 0, nil
	case float64:
		return v != 0, nil
	case []byte:
		return parseBoolString(string(v))
	case string:
		return parseBoolString(v)
	default:
		return false, fmt.Errorf("无法转换为布尔值: %T", v)
	}
}

func parseBoolString(s string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "t", "yes", "y":
		return true, nil
	case "0", "false", "f", "no", "n", "":
		return false, nil
	default:
		return false, fmt.Errorf("无法解析布尔值: %q", s)
	}
}

// ToInt 把数据库值转为整数。
func ToInt(v any) (int64, error) {
	switch v := v.(type) {
	case int64:
		return v, nil
	case int:
		return int64(v), nil
	case int32:
		return int64(v), nil
	case float64:
		return int64(v), nil
	case float32:
		return int64(v), nil
	case bool:
		if v {
			return 1, nil
		}
		return 0, nil
	case []byte:
		return parseIntString(string(v))
	case string:
		return parseIntString(v)
	default:
		return 0, fmt.Errorf("无法转换为整数: %T", v)
	}
}

func parseIntString(s string) (int64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	var n int64
	if _, err := fmt.Sscanf(s, "%d", &n); err != nil {
		return 0, fmt.Errorf("无法解析整数 %q: %w", s, err)
	}
	return n, nil
}

// ToFloat 把数据库值转为浮点数。
func ToFloat(v any) (float64, error) {
	switch v := v.(type) {
	case float64:
		return v, nil
	case float32:
		return float64(v), nil
	case int64:
		return float64(v), nil
	case []byte:
		return parseFloatString(string(v))
	case string:
		return parseFloatString(v)
	default:
		return 0, fmt.Errorf("无法转换为浮点数: %T", v)
	}
}

func parseFloatString(s string) (float64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	var f float64
	if _, err := fmt.Sscanf(s, "%g", &f); err != nil {
		return 0, fmt.Errorf("无法解析浮点数 %q: %w", s, err)
	}
	return f, nil
}

// ToBytes 把数据库值转为字节切片。
func ToBytes(v any) ([]byte, error) {
	switch v := v.(type) {
	case []byte:
		return v, nil
	case string:
		return []byte(v), nil
	default:
		return nil, fmt.Errorf("无法转换为字节切片: %T", v)
	}
}

// JoinStrings 用分隔符连接字符串切片。
func JoinStrings(parts []string, sep string) string {
	return strings.Join(parts, sep)
}
