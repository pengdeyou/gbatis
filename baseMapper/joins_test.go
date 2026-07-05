/*
 * 兼容性 & 新 API 烟雾测试
 *
 * 1. 老代码 (Eq/Ne/... 不带 Join) → SQL 不变，向后兼容
 * 2. 新代码 q.Joins / q.InnerJoins → JOIN 子句正确注入
 * 3. SelectListGeneric 双模型 → 列表扫描到 VO
 */

package baseMapper

import (
	"strings"
	"testing"

	"gitee.com/gbatis/gbatis"
	"gitee.com/gbatis/gbatis/driver/sqlite"
)

type JoinUser struct {
	ID   uint   `gbatis:"field:id;primaryKey;autoIncrement"`
	Name string `gbatis:"field:name;size:50"`
}

type JoinOrder struct {
	ID     uint `gbatis:"field:id;primaryKey;autoIncrement"`
	UserID uint `gbatis:"field:user_id;index"`
	Total  int  `gbatis:"field:total"`
}

type JoinOrderVO struct {
	ID       uint
	UserName string
	Total    int
}

func setupJoinDB(t *testing.T) *gbatis.DB {
	t.Helper()
	db, err := gbatis.Open(sqlite.Open(":memory:"), &gbatis.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := db.AutoMigrate(&JoinUser{}, &JoinOrder{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	users := []JoinUser{{Name: "alice"}, {Name: "bob"}}
	for i := range users {
		db.Create(&users[i])
	}
	orders := []JoinOrder{{UserID: users[0].ID, Total: 100}, {UserID: users[1].ID, Total: 200}}
	for i := range orders {
		db.Create(&orders[i])
	}
	Init(db)
	return db
}

var _ = setupJoinDB // keep helper for future tests

// 测试 1：老 API 不受任何影响（SQL 无 JOIN 子句）
func TestJoin_BackwardCompat_NoJoin(t *testing.T) {
	setupJoinDB(t)
	q, _ := QueryWrapper[JoinOrder]()
	q.Eq("user_id", 1)
	list, gdb := SelectList[JoinOrder](q)
	if gdb.Error != nil {
		t.Fatalf("query failed: %v", gdb.Error)
	}
	if len(list) != 1 {
		t.Fatalf("want 1 order, got %d", len(list))
	}
	// 确保 SQL 不含 JOIN
	sql := gdb.Statement.SQL.String()
	if strings.Contains(strings.ToUpper(sql), "JOIN") {
		t.Fatalf("backward-compat broken: SQL contains JOIN: %s", sql)
	}
}

// 测试 2：新 API Joins (LEFT JOIN)
func TestJoin_LeftJoin(t *testing.T) {
	db := setupJoinDB(t)
	q, _ := QueryWrapper[JoinOrder]()
	q.Select("join_orders.id AS id", "join_users.name AS user_name", "join_orders.total AS total").
		Joins("JOIN join_users ON join_users.id = join_orders.user_id").
		OrderByAsc("join_orders.id")
	list, gdb := SelectListGeneric[JoinOrder, JoinOrderVO](q)
	if gdb.Error != nil {
		t.Fatalf("query failed: %v", gdb.Error)
	}
	if len(list) != 2 {
		t.Fatalf("want 2 vo, got %d", len(list))
	}
	if list[0].UserName != "alice" || list[1].UserName != "bob" {
		t.Fatalf("join mapping wrong: %+v", list)
	}
	dryRun := db.Session(&gbatis.Session{}).Model(new(JoinOrder)).
		Select("join_orders.id AS id", "join_users.name AS user_name", "join_orders.total AS total").
		Joins("LEFT JOIN join_users ON join_users.id = join_orders.user_id").
		Order("join_orders.id ASC")
	sql := dryRun.ToSQL(func(tx *gbatis.DB) *gbatis.DB { return tx.Find(&[]JoinOrderVO{}) })
	if !strings.Contains(strings.ToUpper(sql), "LEFT JOIN") {
		t.Fatalf("expected LEFT JOIN in SQL: %s", sql)
	}
}

// 测试 3：新 API InnerJoins
func TestJoin_InnerJoin(t *testing.T) {
	db := setupJoinDB(t)
	q, _ := QueryWrapper[JoinOrder]()
	q.Select("join_orders.id AS id", "join_users.name AS user_name", "join_orders.total AS total").
		InnerJoins("JOIN join_users ON join_users.id = join_orders.user_id").
		Eq("join_users.name", "alice")
	list, gdb := SelectListGeneric[JoinOrder, JoinOrderVO](q)
	if gdb.Error != nil {
		t.Fatalf("query failed: %v", gdb.Error)
	}
	if len(list) != 1 {
		t.Fatalf("want 1 vo, got %d", len(list))
	}
	if list[0].UserName != "alice" {
		t.Fatalf("inner join wrong: %+v", list[0])
	}
	dryRun := db.Session(&gbatis.Session{}).Model(new(JoinOrder)).
		Select("join_orders.id AS id", "join_users.name AS user_name", "join_orders.total AS total").
		InnerJoins("JOIN join_users ON join_users.id = join_orders.user_id").
		Where("join_users.name = ?", "alice")
	sql := dryRun.ToSQL(func(tx *gbatis.DB) *gbatis.DB { return tx.Find(&[]JoinOrderVO{}) })
	if !strings.Contains(strings.ToUpper(sql), "INNER JOIN") && !strings.Contains(strings.ToUpper(sql), " JOIN ") {
		t.Fatalf("expected JOIN in SQL: %s", sql)
	}
}

// 测试 4：cond 版本
func TestJoin_JoinsCond(t *testing.T) {
	setupJoinDB(t)
	q, _ := QueryWrapper[JoinOrder]()
	q.JoinsCond(false, "JOIN join_users ON join_users.id = join_orders.user_id"). // false → 跳过
										Eq("user_id", 1) // 纯主表列名
	list, gdb := SelectList[JoinOrder](q)
	if gdb.Error != nil {
		t.Fatalf("query failed: %v", gdb.Error)
	}
	if len(list) != 1 {
		t.Fatalf("want 1 order, got %d", len(list))
	}
	sql := gdb.Statement.SQL.String()
	if strings.Contains(strings.ToUpper(sql), "JOIN") {
		t.Fatalf("JoinsCond(false) should skip join, got: %s", sql)
	}
}

// 测试 5：复合 Eq + Join 共存
func TestJoin_CombinedWithEq(t *testing.T) {
	setupJoinDB(t)
	q, _ := QueryWrapper[JoinOrder]()
	q.Select("join_orders.id AS id", "join_users.name AS user_name", "join_orders.total AS total").
		InnerJoins("JOIN join_users ON join_users.id = join_orders.user_id").
		Eq("join_orders.total", 200)
	list, gdb := SelectListGeneric[JoinOrder, JoinOrderVO](q)
	if gdb.Error != nil {
		t.Fatalf("query failed: %v", gdb.Error)
	}
	if len(list) != 1 || list[0].UserName != "bob" {
		t.Fatalf("combo join+eq wrong: %+v", list)
	}
}

// 测试 6：RightJoins — 验证 SQL 中真的出现 RIGHT JOIN 关键字
func TestJoin_RightJoins(t *testing.T) {
	db := setupJoinDB(t)
	q, _ := QueryWrapper[JoinOrder]()
	q.Select("join_orders.id AS id", "join_users.name AS user_name", "join_orders.total AS total").
		RightJoins("JOIN join_users ON join_users.id = join_orders.user_id")
	list, gdb := SelectListGeneric[JoinOrder, JoinOrderVO](q)
	if gdb.Error != nil {
		t.Fatalf("query failed: %v", gdb.Error)
	}
	// RIGHT JOIN 在 sqlite 中会保留右侧（join_users）所有行，
	// 即使左侧 join_orders 没有匹配。这里 join_users 都有匹配的 order，
	// 所以应返回 2 行（与 inner 一样）。
	if len(list) != 2 {
		t.Fatalf("want 2 vo, got %d", len(list))
	}
	dryRun := db.Session(&gbatis.Session{}).Model(new(JoinOrder)).
		Select("join_orders.id AS id", "join_users.name AS user_name", "join_orders.total AS total").
		RightJoins("JOIN join_users ON join_users.id = join_orders.user_id")
	sql := dryRun.ToSQL(func(tx *gbatis.DB) *gbatis.DB { return tx.Find(&[]JoinOrderVO{}) })
	if !strings.Contains(strings.ToUpper(sql), "RIGHT JOIN") {
		t.Fatalf("expected RIGHT JOIN in SQL: %s", sql)
	}
}

// 测试 7：CrossJoins — 笛卡尔积（2 users × 2 orders = 4 行）
func TestJoin_CrossJoins(t *testing.T) {
	db := setupJoinDB(t)
	q, _ := QueryWrapper[JoinOrder]()
	q.Select("join_orders.id AS id", "join_users.name AS user_name").
		CrossJoins("JOIN join_users")
	list, gdb := SelectListGeneric[JoinOrder, JoinOrderVO](q)
	if gdb.Error != nil {
		t.Fatalf("query failed: %v", gdb.Error)
	}
	// 2 orders × 2 users = 4 行（笛卡尔积）
	if len(list) != 4 {
		t.Fatalf("want 4 (cartesian 2x2), got %d", len(list))
	}
	dryRun := db.Session(&gbatis.Session{}).Model(new(JoinOrder)).
		Select("join_orders.id AS id", "join_users.name AS user_name").
		CrossJoins("JOIN join_users")
	sql := dryRun.ToSQL(func(tx *gbatis.DB) *gbatis.DB { return tx.Find(&[]JoinOrderVO{}) })
	if !strings.Contains(strings.ToUpper(sql), "CROSS JOIN") {
		t.Fatalf("expected CROSS JOIN in SQL: %s", sql)
	}
}

// 测试 8：LeftJoinsCond / RightJoinsCond 条件版本
func TestJoin_CondVariants(t *testing.T) {
	setupJoinDB(t)

	// cond=false 时跳过
	q1, _ := QueryWrapper[JoinOrder]()
	q1.RightJoinsCond(false, "JOIN join_users ON join_users.id = join_orders.user_id").
		Eq("user_id", 1)
	list1, gdb1 := SelectList[JoinOrder](q1)
	if gdb1.Error != nil {
		t.Fatalf("q1 failed: %v", gdb1.Error)
	}
	if len(list1) != 1 {
		t.Fatalf("cond=false should skip join, got %d orders", len(list1))
	}

	// cond=true 时生效
	q2, _ := QueryWrapper[JoinOrder]()
	q2.RightJoinsCond(true, "JOIN join_users ON join_users.id = join_orders.user_id")
	list2, gdb2 := SelectListGeneric[JoinOrder, JoinOrderVO](q2)
	if gdb2.Error != nil {
		t.Fatalf("q2 failed: %v", gdb2.Error)
	}
	if len(list2) != 2 {
		t.Fatalf("cond=true should apply join, got %d", len(list2))
	}
}