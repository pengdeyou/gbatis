package sharding

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"

	"gitee.com/gbatis/gbatis/v2/expr"
	"gitee.com/gbatis/gbatis/v2/internal"
	"gitee.com/gbatis/gbatis/v2/metadata"
)

// SortKey 描述一个排序键（按列名排序）。
type SortKey struct {
	// Column 排序列名（数据库列名）。
	Column string
	// Desc 是否倒序。
	Desc bool
}

// FindByOrder 跨分片查询并按指定列排序。
//
// 带分片键时只查命中的分片（排序无意义但语义一致）；不带分片键时广播全部分片，
// 合并后做**全局排序** —— 这是分片场景下唯一正确的排序语义。
//
//	list, err := sharding.FindByOrder[User](ctx, sh, sharding.SortKey{Column: "age", Desc: true})
func FindByOrder[T any](ctx context.Context, s *Sharding, key SortKey, exprs ...expr.Expr) ([]T, error) {
	rows, err := FindBy[T](ctx, s, exprs...)
	if err != nil {
		return nil, err
	}
	if err := sortRows(rows, key); err != nil {
		return nil, err
	}
	return rows, nil
}

// FindByPage 跨分片查询 → 全局排序 → 分页，返回当页数据与总条数。
//
//	page 从 1 开始；size 为每页条数。
func FindByPage[T any](ctx context.Context, s *Sharding, key SortKey, page, size int, exprs ...expr.Expr) ([]T, int64, error) {
	rows, err := FindByOrder[T](ctx, s, key, exprs...)
	if err != nil {
		return nil, 0, err
	}
	total := int64(len(rows))
	if page < 1 {
		page = 1
	}
	if size <= 0 {
		return rows, total, nil
	}
	start := (page - 1) * size
	if start >= len(rows) {
		return []T{}, total, nil
	}
	end := start + size
	if end > len(rows) {
		end = len(rows)
	}
	return rows[start:end], total, nil
}

// sortRows 按排序键对结果集排序（原地、稳定排序）。
func sortRows[T any](rows []T, key SortKey) error {
	if len(rows) < 2 || key.Column == "" {
		return nil
	}
	meta, err := metadata.MetaOf(new(T))
	if err != nil {
		return err
	}
	field := meta.Field(key.Column)
	if field == nil {
		return fmt.Errorf("gbatis: 分片排序列不存在：%s", key.Column)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a := columnValue(meta, rows[i], field.Name)
		b := columnValue(meta, rows[j], field.Name)
		c := compareValues(a, b)
		if key.Desc {
			return c > 0
		}
		return c < 0
	})
	return nil
}

// columnValue 读取实体某字段的值（解引用指针，去掉类型包装）。
func columnValue[T any](meta *metadata.ModelMeta, item T, fieldName string) any {
	rv := reflect.ValueOf(item)
	for rv.Kind() == reflect.Ptr {
		if rv.IsNil() {
			return nil
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct {
		return nil
	}
	fv := rv.FieldByName(fieldName)
	if !fv.IsValid() {
		return nil
	}
	return internal.DerefValue(fv)
}

// compareValues 比较两个值：数值按大小、字符串按字典序、时间按先后，其它按字符串比较。
func compareValues(a, b any) int {
	if a == nil && b == nil {
		return 0
	}
	if a == nil {
		return -1
	}
	if b == nil {
		return 1
	}
	if at, ok := a.(time.Time); ok {
		if bt, ok := b.(time.Time); ok {
			switch {
			case at.Before(bt):
				return -1
			case at.After(bt):
				return 1
			default:
				return 0
			}
		}
	}
	if af, aok := toFloat(a); aok {
		if bf, bok := toFloat(b); bok {
			switch {
			case af < bf:
				return -1
			case af > bf:
				return 1
			default:
				return 0
			}
		}
	}
	return strings.Compare(fmt.Sprint(a), fmt.Sprint(b))
}

// toFloat 尝试把值转成浮点数（用于数值比较）。
func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int8:
		return float64(n), true
	case int16:
		return float64(n), true
	case int32:
		return float64(n), true
	case int64:
		return float64(n), true
	case uint:
		return float64(n), true
	case uint8:
		return float64(n), true
	case uint16:
		return float64(n), true
	case uint32:
		return float64(n), true
	case uint64:
		return float64(n), true
	case float32:
		return float64(n), true
	case float64:
		return n, true
	}
	return 0, false
}
