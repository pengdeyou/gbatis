// ==========================================
// gbatis Mock (v1.0.30+)
// ==========================================
// 测试工具: 基于 sqlite 内存 + 断言 helper
//
// 注意: 主包内只放断言 helper (不依赖具体驱动),
// NewMockDB 放在独立子包 gbatis/mockdb, 避免 import cycle

package gbatis

import (
	"reflect"
	"testing"
)

// ============== 断言 helper (主包内, 无外部依赖) ==============

// AssertRowCount 断言表行数
func AssertRowCount(t *testing.T, db *DB, model interface{}, expected int64) {
	t.Helper()
	var got int64
	if err := db.Model(model).Count(&got).Error; err != nil {
		t.Fatalf("count failed: %v", err)
	}
	if got != expected {
		t.Fatalf("expected %d rows, got %d", expected, got)
	}
}

// AssertExists 断言至少一行
//
//   gbatis.AssertExists(t, db, &User{}, "name = ?", "alice")
func AssertExists(t *testing.T, db *DB, model interface{}, conds ...interface{}) {
	t.Helper()
	if len(conds) == 0 {
		t.Fatal("conds 不能为空")
	}
	var got int64
	q := db.Model(model).Where(conds[0].(string), conds[1:]...)
	if err := q.Count(&got).Error; err != nil {
		t.Fatalf("count failed: %v", err)
	}
	if got == 0 {
		t.Fatalf("expected at least 1 row, got 0")
	}
}

// AssertNotExists 断言 0 行
//
//   gbatis.AssertNotExists(t, db, &User{}, "name = ?", "bob")
func AssertNotExists(t *testing.T, db *DB, model interface{}, conds ...interface{}) {
	t.Helper()
	if len(conds) == 0 {
		t.Fatal("conds 不能为空")
	}
	var got int64
	q := db.Model(model).Where(conds[0].(string), conds[1:]...)
	if err := q.Count(&got).Error; err != nil {
		t.Fatalf("count failed: %v", err)
	}
	if got > 0 {
		t.Fatalf("expected 0 rows, got %d", got)
	}
}

// ModelName 取 type 名称
func ModelName(model interface{}) string {
	t := reflect.TypeOf(model)
	if t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	return t.Name()
}

// MustNoError 断言无错
func MustNoError(t *testing.T, err error, msg ...string) {
	t.Helper()
	if err != nil {
		if len(msg) > 0 {
			t.Fatalf("%s: %v", msg[0], err)
		}
		t.Fatal(err)
	}
}

// ============== MockConnPool: 纯 in-memory (无 sqlite) ==============

// MockConnPool 不依赖 sqlite 的纯 mock ConnPool
//
// 适合完全单元测试, 不需要任何 C 依赖
// 不实现 ConnPool 接口的 4 个方法, 仅作为业务侧测试数据源
type MockConnPool struct {
	Tables map[string][]map[string]interface{}
}

// NewMockConnPool 创建纯 mock 池
func NewMockConnPool() *MockConnPool {
	return &MockConnPool{Tables: make(map[string][]map[string]interface{})}
}

// Table 注册表 (rows)
func (m *MockConnPool) Table(name string, rows ...map[string]interface{}) *MockConnPool {
	m.Tables[name] = append(m.Tables[name], rows...)
	return m
}

// Reset 清空
func (m *MockConnPool) Reset() {
	m.Tables = make(map[string][]map[string]interface{})
}

// FindFirst mock Find First
func (m *MockConnPool) FindFirst(table string, predicate func(map[string]interface{}) bool) (map[string]interface{}, bool) {
	rows, ok := m.Tables[table]
	if !ok {
		return nil, false
	}
	for _, r := range rows {
		if predicate(r) {
			return r, true
		}
	}
	return nil, false
}