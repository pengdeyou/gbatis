/*
 * 子查询 API 烟雾测试
 *
 * 1. InSubquery / NotInSubquery
 * 2. ExistsSubquery / NotExistsSubquery
 * 3. CompareSubquery
 * 4. Cond 系列（cond=false 时跳过）
 * 5. 兼容：老 In/NotIn 行为不变
 */

package baseMapper

import (
	"strings"
	"testing"

	"gitee.com/gbatis/gbatis"
	"gitee.com/gbatis/gbatis/clause"
	"gitee.com/gbatis/gbatis/driver/sqlite"
)

type SubUser struct {
	ID    uint   `gbatis:"field:id;primaryKey;autoIncrement"`
	Name  string `gbatis:"field:name;size:50"`
	Level int    `gbatis:"field:level"`
}

type SubOrder struct {
	ID     uint `gbatis:"field:id;primaryKey;autoIncrement"`
	UserID uint `gbatis:"field:user_id;index"`
	Total  int  `gbatis:"field:total"`
}

func setupSubDB(t *testing.T) *gbatis.DB {
	t.Helper()
	db, err := gbatis.Open(sqlite.Open(":memory:"), &gbatis.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := db.AutoMigrate(&SubUser{}, &SubOrder{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	users := []SubUser{
		{Name: "alice", Level: 5},
		{Name: "bob", Level: 2},
		{Name: "carol", Level: 8},
	}
	for i := range users {
		db.Create(&users[i])
	}
	orders := []SubOrder{
		{UserID: users[0].ID, Total: 100},
		{UserID: users[1].ID, Total: 50},
		{UserID: users[2].ID, Total: 300},
	}
	for i := range orders {
		db.Create(&orders[i])
	}
	Init(db)
	return db
}

// 测试 1：老 In/NotIn 行为完全不变
func TestSubQuery_BackwardCompat_In(t *testing.T) {
	setupSubDB(t)
	q, _ := QueryWrapper[SubOrder]()
	q.In("id", []uint{1, 2})
	list, gdb := SelectList[SubOrder](q)
	if gdb.Error != nil {
		t.Fatalf("query failed: %v", gdb.Error)
	}
	if len(list) != 2 {
		t.Fatalf("want 2 orders, got %d", len(list))
	}
}

// 测试 2：InSubquery — 订单来自高等级用户
func TestSubQuery_InSubquery(t *testing.T) {
	db := setupSubDB(t)
	q, _ := QueryWrapper[SubOrder]()
	q.InSubquery("user_id",
		"SELECT id FROM sub_users WHERE level > ?", 3)
	list, gdb := SelectList[SubOrder](q)
	if gdb.Error != nil {
		t.Fatalf("query failed: %v", gdb.Error)
	}
	// alice (level=5) 和 carol (level=8) 各有订单
	if len(list) != 2 {
		t.Fatalf("want 2 orders (alice+carol), got %d", len(list))
	}
	dryRun := db.Session(&gbatis.Session{}).Model(new(SubOrder)).
		Where("user_id IN (SELECT id FROM sub_users WHERE level > ?)", 3)
	sql := dryRun.ToSQL(func(tx *gbatis.DB) *gbatis.DB { return tx.Find(&[]SubOrder{}) })
	if !strings.Contains(strings.ToUpper(sql), "IN (SELECT") {
		t.Fatalf("expected 'IN (SELECT ...' in SQL: %s", sql)
	}
}

// 测试 3：NotInSubquery — 订单不来自低等级用户
func TestSubQuery_NotInSubquery(t *testing.T) {
	setupSubDB(t)
	q, _ := QueryWrapper[SubOrder]()
	q.NotInSubquery("user_id",
		"SELECT id FROM sub_users WHERE level < ?", 3)
	list, gdb := SelectList[SubOrder](q)
	if gdb.Error != nil {
		t.Fatalf("query failed: %v", gdb.Error)
	}
	// alice (5) + carol (8)，bob (2) 排除
	if len(list) != 2 {
		t.Fatalf("want 2 orders, got %d", len(list))
	}
}

// 测试 4：ExistsSubquery — 存在高等级用户的订单
func TestSubQuery_ExistsSubquery(t *testing.T) {
	setupSubDB(t)
	q, _ := QueryWrapper[SubOrder]()
	q.ExistsSubquery(
		"SELECT 1 FROM sub_users WHERE id = sub_orders.user_id AND level > ?", 5)
	list, gdb := SelectList[SubOrder](q)
	if gdb.Error != nil {
		t.Fatalf("query failed: %v", gdb.Error)
	}
	// 只有 carol (level=8) 满足
	if len(list) != 1 {
		t.Fatalf("want 1 order (carol), got %d", len(list))
	}
	sql := gdb.Statement.Clauses["WHERE"].Expression.(clause.Where).Exprs
	if len(sql) == 0 {
		t.Fatalf("expected EXISTS clause, got empty WHERE")
	}
	// 检查 WHERE 子句中包含 EXISTS
	for _, e := range sql {
		if be, ok := e.(clause.Expr); ok {
			if strings.Contains(strings.ToUpper(be.SQL), "EXISTS") {
				return
			}
		}
	}
	t.Fatalf("expected EXISTS in WHERE, got: %+v", sql)
}

// 测试 5：NotExistsSubquery
func TestSubQuery_NotExistsSubquery(t *testing.T) {
	setupSubDB(t)
	q, _ := QueryWrapper[SubOrder]()
	q.NotExistsSubquery(
		"SELECT 1 FROM sub_users WHERE id = sub_orders.user_id AND level < ?", 3)
	list, gdb := SelectList[SubOrder](q)
	if gdb.Error != nil {
		t.Fatalf("query failed: %v", gdb.Error)
	}
	// 排除 bob 后剩 alice + carol 的订单
	if len(list) != 2 {
		t.Fatalf("want 2 orders, got %d", len(list))
	}
}

// 测试 6：CompareSubquery — total 大于平均
func TestSubQuery_CompareSubquery(t *testing.T) {
	setupSubDB(t)
	q, _ := QueryWrapper[SubOrder]()
	q.CompareSubquery("total", ">",
		"SELECT AVG(total) FROM sub_orders")
	list, gdb := SelectList[SubOrder](q)
	if gdb.Error != nil {
		t.Fatalf("query failed: %v", gdb.Error)
	}
	// avg = (100+50+300)/3 = 150，大于 150 的只有 300
	if len(list) != 1 || list[0].Total != 300 {
		t.Fatalf("want order with total=300, got %+v", list)
	}
}

// 测试 7：Cond 版本
func TestSubQuery_CondVariants(t *testing.T) {
	setupSubDB(t)

	// cond=false 时跳过 InSubquery
	q1, _ := QueryWrapper[SubOrder]()
	q1.InSubqueryCond(false, "user_id", "SELECT id FROM sub_users WHERE 1=0")
	q1.Eq("id", 1)
	list1, gdb1 := SelectList[SubOrder](q1)
	if gdb1.Error != nil {
		t.Fatalf("q1 failed: %v", gdb1.Error)
	}
	if len(list1) != 1 {
		t.Fatalf("cond=false should skip subquery, want 1 order, got %d", len(list1))
	}

	// cond=true 时生效
	q2, _ := QueryWrapper[SubOrder]()
	q2.InSubqueryCond(true, "user_id", "SELECT id FROM sub_users WHERE level > ?", 7)
	list2, gdb2 := SelectList[SubOrder](q2)
	if gdb2.Error != nil {
		t.Fatalf("q2 failed: %v", gdb2.Error)
	}
	// 只有 carol level=8 满足
	if len(list2) != 1 {
		t.Fatalf("want 1 order (carol), got %d", len(list2))
	}
}

// 测试 8：InSubquery + ExistsSubquery 链式
func TestSubQuery_Chained(t *testing.T) {
	setupSubDB(t)
	q, _ := QueryWrapper[SubOrder]()
	q.InSubquery("user_id", "SELECT id FROM sub_users WHERE name = ?", "alice").
		ExistsSubquery("SELECT 1 FROM sub_users WHERE level > ?", 3)
	list, gdb := SelectList[SubOrder](q)
	if gdb.Error != nil {
		t.Fatalf("query failed: %v", gdb.Error)
	}
	if len(list) != 1 || list[0].UserID == 0 {
		t.Fatalf("chained subquery wrong: %+v", list)
	}
}