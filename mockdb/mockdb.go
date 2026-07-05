// ==========================================
// gbatis/mockdb 测试辅助 (v1.0.30+)
// ==========================================
// 基于 sqlite 内存的零依赖单元测试 helper
//
// 用法:
//
//   import "gitee.com/gbatis/gbatis/mockdb"
//
//   func TestMyService(t *testing.T) {
//       db := mockdb.New(t, &User{}, &Order{})
//
//       db.Create(&User{Name: "alice"})
//       var u User
//       db.First(&u, "name = ?", "alice")
//       assert.Equal(t, "alice", u.Name)
//   }
//
// 特点:
//   - 一行创建 :memory: sqlite DB
//   - 自动 AutoMigrate 传入的 models
//   - t.Cleanup 自动注册 Close
//   - 不依赖业务侧全局状态

package mockdb

import (
	"fmt"
	"testing"
	"time"

	"gitee.com/gbatis/gbatis"
	"gitee.com/gbatis/gbatis/driver/sqlite"
)

// New 创建测试用 sqlite 内存 DB
func New(t *testing.T, models ...interface{}) *gbatis.DB {
	t.Helper()
	return NewWithName(t, "", models...)
}

// NewWithName 创建指定名字的测试 DB
func NewWithName(t *testing.T, name string, models ...interface{}) *gbatis.DB {
	t.Helper()
	if name == "" {
		name = fmt.Sprintf("file:mockdb_%d?mode=memory&cache=shared", time.Now().UnixNano())
	}
	db, err := gbatis.Open(sqlite.Open(name), &gbatis.Config{})
	if err != nil {
		t.Fatalf("mockdb: open sqlite failed: %v", err)
	}
	if len(models) > 0 {
		if err := db.AutoMigrate(models...); err != nil {
			t.Fatalf("mockdb: automigrate failed: %v", err)
		}
	}
	t.Cleanup(func() {
		sqlDB, err := db.DB()
		if err == nil {
			_ = sqlDB.Close()
		}
	})
	return db
}

// NewReadOnly 创建只读 mock DB (用于测试查询路径)
func NewReadOnly(t *testing.T, models ...interface{}) *gbatis.DB {
	t.Helper()
	return NewWithName(t, "file::memory:?cache=shared&mode=ro", models...)
}

// ============== 常用 fixture ==============

// UserFixture 通用 user fixture
type UserFixture struct {
	ID    int64  `gbatis:"primaryKey;autoIncrement;column:id"`
	Name  string `gbatis:"column:name"`
	Email string `gbatis:"column:email,unique"`
	Age   int    `gbatis:"column:age"`
}

// TableName override
func (UserFixture) TableName() string { return "users" }