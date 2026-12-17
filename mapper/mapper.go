// Package mapper 负责数据库结果到实体的映射。
//
// 处理 NULL、类型转换、时间解析与嵌入结构体字段定位。
package mapper

import (
	"database/sql"
	"fmt"
	"reflect"
	"strings"
	"time"

	"gitee.com/gbatis/gbatis/v2/internal"
	"gitee.com/gbatis/gbatis/v2/metadata"
)

// Scanner 是可复用的结果集扫描器。
//
// 复用扫描缓冲区，避免**每行**都新建 values / ptrs 切片
// （大结果集下这是主要的分配来源）。
type Scanner struct {
	rows   *sql.Rows
	cols   []string
	values []any
	ptrs   []any
}

// NewScanner 创建扫描器。
func NewScanner(rows *sql.Rows) (*Scanner, error) {
	cols, err := rows.Columns()
	if err != nil {
		return nil, fmt.Errorf("gbatis: 读取列信息失败: %w", err)
	}
	s := &Scanner{
		rows:   rows,
		cols:   cols,
		values: make([]any, len(cols)),
		ptrs:   make([]any, len(cols)),
	}
	for i := range s.values {
		s.ptrs[i] = &s.values[i]
	}
	return s, nil
}

// Columns 返回列名列表。
func (s *Scanner) Columns() []string { return s.cols }

// Scan 扫描下一行并写入实体。
func (s *Scanner) Scan(dest any, meta *metadata.ModelMeta) error {
	// 清零上一次的引用，避免大对象滞留造成内存占用
	for i := range s.values {
		s.values[i] = nil
	}
	if err := s.rows.Scan(s.ptrs...); err != nil {
		return fmt.Errorf("gbatis: 扫描结果集失败: %w", err)
	}
	return AssignRow(dest, meta, s.cols, s.values)
}

// scanRow 把一行结果映射到实体指针。
func ScanRow(rows *sql.Rows, dest any, meta *metadata.ModelMeta) error {
	cols, err := rows.Columns()
	if err != nil {
		return fmt.Errorf("gbatis: 读取列信息失败: %w", err)
	}
	values := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range values {
		ptrs[i] = &values[i]
	}
	if err := rows.Scan(ptrs...); err != nil {
		return fmt.Errorf("gbatis: 扫描结果集失败: %w", err)
	}
	return AssignRow(dest, meta, cols, values)
}

// assignRow 按列名把值写入结构体字段。
func AssignRow(dest any, meta *metadata.ModelMeta, cols []string, values []any) error {
	rv := reflect.ValueOf(dest)
	if rv.Kind() != reflect.Ptr || rv.IsNil() {
		return fmt.Errorf("gbatis: 目标必须是可写的结构体指针")
	}
	rv = rv.Elem()
	if rv.Kind() != reflect.Struct {
		return fmt.Errorf("gbatis: 目标必须是结构体指针，得到 %s", rv.Kind())
	}

	for i, col := range cols {
		val := values[i]
		field, ok := resolveField(rv, meta, col)
		if !ok {
			continue // 查询列与实体字段不匹配时忽略
		}
		// 自定义类型转换器优先
		if meta != nil {
			if fm := meta.Field(col); fm != nil && fm.TypeHandler != nil {
				if err := fm.TypeHandler.FromDB(val, field); err != nil {
					return fmt.Errorf("gbatis: 列 %s 转换失败: %w", col, err)
				}
				continue
			}
		}
		if err := setFieldValue(field, val); err != nil {
			return fmt.Errorf("gbatis: 赋值列 %s 失败: %w", col, err)
		}
	}
	return nil
}

// resolveField 定位目标结构体中与列名对应的字段。
func resolveField(rv reflect.Value, meta *metadata.ModelMeta, col string) (reflect.Value, bool) {
	if meta != nil {
		if fm := meta.Field(col); fm != nil {
			if f := rv.FieldByName(fm.Name); f.IsValid() {
				return f, true
			}
		}
	}
	// 兜底：按列名直接匹配字段名（不区分大小写）
	if f := rv.FieldByName(col); f.IsValid() {
		return f, true
	}
	lower := strings.ToLower(col)
	t := rv.Type()
	for i := 0; i < t.NumField(); i++ {
		if strings.ToLower(t.Field(i).Name) == lower {
			return rv.Field(i), true
		}
	}
	// 兜底：嵌入结构体里找
	t = rv.Type()
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		if !sf.Anonymous {
			continue
		}
		ft := sf.Type
		for ft.Kind() == reflect.Ptr {
			ft = ft.Elem()
		}
		if ft.Kind() != reflect.Struct {
			continue
		}
		embedded := rv.Field(i)
		if embedded.Kind() == reflect.Ptr {
			if embedded.IsNil() {
				if !embedded.CanSet() {
					continue
				}
				embedded.Set(reflect.New(ft))
			}
			embedded = embedded.Elem()
		}
		if f, ok := resolveField(embedded, nil, col); ok {
			return f, true
		}
	}
	return reflect.Value{}, false
}

// setFieldValue 将数据库值写入字段，处理 NULL 与类型转换。
func setFieldValue(field reflect.Value, val any) error {
	if !field.CanSet() {
		return nil
	}
	if val == nil {
		field.Set(reflect.Zero(field.Type()))
		return nil
	}

	// time.Time 直接赋值
	if field.Type() == timeType {
		switch v := val.(type) {
		case time.Time:
			field.Set(reflect.ValueOf(v))
			return nil
		case []byte:
			t, err := parseTimeBytes(v)
			if err != nil {
				return err
			}
			field.Set(reflect.ValueOf(t))
			return nil
		case string:
			t, err := parseTimeString(v)
			if err != nil {
				return err
			}
			field.Set(reflect.ValueOf(t))
			return nil
		}
	}

	if field.Kind() == reflect.Ptr {
		elem := reflect.New(field.Type().Elem())
		if err := setFieldValue(elem.Elem(), val); err != nil {
			return err
		}
		field.Set(elem)
		return nil
	}

	switch field.Kind() {
	case reflect.String:
		field.SetString(internal.ToString(val))
	case reflect.Bool:
		b, err := internal.ToBool(val)
		if err != nil {
			return err
		}
		field.SetBool(b)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, err := internal.ToInt(val)
		if err != nil {
			return err
		}
		field.SetInt(n)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		n, err := internal.ToInt(val)
		if err != nil {
			return err
		}
		field.SetUint(uint64(n))
	case reflect.Float32, reflect.Float64:
		f, err := internal.ToFloat(val)
		if err != nil {
			return err
		}
		field.SetFloat(f)
	case reflect.Slice:
		if field.Type().Elem().Kind() == reflect.Uint8 {
			b, err := internal.ToBytes(val)
			if err != nil {
				return err
			}
			field.SetBytes(b)
			return nil
		}
		return fmt.Errorf("gbatis: 不支持的切片类型 %s", field.Type())
	case reflect.Interface:
		field.Set(reflect.ValueOf(val))
	default:
		return fmt.Errorf("gbatis: 不支持的字段类型 %s", field.Type())
	}
	return nil
}

func toString(val any) string {
	switch v := val.(type) {
	case string:
		return v
	case []byte:
		return string(v)
	case nil:
		return ""
	default:
		return fmt.Sprintf("%v", v)
	}
}

func toBytes(val any) ([]byte, error) {
	switch v := val.(type) {
	case []byte:
		return v, nil
	case string:
		return []byte(v), nil
	default:
		return nil, fmt.Errorf("无法转换为字节切片: %T", val)
	}
}

func toBool(val any) (bool, error) {
	switch v := val.(type) {
	case bool:
		return v, nil
	case int64:
		return v != 0, nil
	case float64:
		return v != 0, nil
	case []byte:
		return internal.ToBool(string(v))
	case string:
		return internal.ToBool(v)
	default:
		return false, fmt.Errorf("无法转换为布尔值: %T", val)
	}
}

func toInt(val any) (int64, error) {
	switch v := val.(type) {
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
		return internal.ToInt(string(v))
	case string:
		return internal.ToInt(v)
	default:
		return 0, fmt.Errorf("无法转换为整数: %T", val)
	}
}

func toFloat(val any) (float64, error) {
	switch v := val.(type) {
	case float64:
		return v, nil
	case float32:
		return float64(v), nil
	case int64:
		return float64(v), nil
	case []byte:
		return internal.ToFloat(string(v))
	case string:
		return internal.ToFloat(v)
	default:
		return 0, fmt.Errorf("无法转换为浮点数: %T", val)
	}
}

// timeType 是 time.Time 的反射类型。
var timeType = reflect.TypeOf(time.Time{})

// timeLayouts 是常见的时间格式，按优先级尝试。
var timeLayouts = []string{
	time.RFC3339Nano,
	time.RFC3339,
	"2006-01-02 15:04:05.999999999 -0700 MST",
	"2006-01-02 15:04:05.999999999",
	"2006-01-02 15:04:05",
	"2006-01-02",
	"15:04:05",
}

func parseTimeBytes(b []byte) (time.Time, error) {
	return parseTimeString(string(b))
}

func parseTimeString(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, nil
	}
	for _, layout := range timeLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("无法解析时间: %q", s)
}
