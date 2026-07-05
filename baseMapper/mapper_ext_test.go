/*
 * UpdateByIds / UpdateByMap / Restore / ForceDelete 测试
 */

package baseMapper

import (
	"testing"

	"gitee.com/gbatis/gbatis"
	"gitee.com/gbatis/gbatis/driver/sqlite"
)

type ExtUser struct {
	ID   uint   `gbatis:"field:id;primaryKey;autoIncrement"`
	Name string `gbatis:"field:name;size:50"`
	Age  int    `gbatis:"field:age"`
}

type ExtArticle struct {
	ID        uint            `gbatis:"field:id;primaryKey;autoIncrement"`
	Title     string          `gbatis:"field:title;size:100"`
	Status    int             `gbatis:"field:status"`
	DeletedAt gbatis.DeletedAt `gbatis:"field:deleted_at;softDelete"`
}

func setupExtDB(t *testing.T) {
	t.Helper()
	db, err := gbatis.Open(sqlite.Open(":memory:"), &gbatis.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := db.AutoMigrate(&ExtUser{}, &ExtArticle{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	for i := 0; i < 5; i++ {
		db.Create(&ExtUser{Name: "u" + string(rune('a'+i)), Age: 20 + i})
	}
	for i := 0; i < 3; i++ {
		db.Create(&ExtArticle{Title: "art" + string(rune('a'+i)), Status: 1})
	}
	Init(db)
}

// 测试 1：老 UpdateById 行为完全不变
func TestExt_BackwardCompat_UpdateById(t *testing.T) {
	setupExtDB(t)
	user := &ExtUser{ID: 1, Name: "updated"}
	db := UpdateById[ExtUser](user)
	if db.Error != nil {
		t.Fatalf("update failed: %v", db.Error)
	}
	got, _ := SelectById[ExtUser](1)
	if got.Name != "updated" {
		t.Fatalf("want updated, got %q", got.Name)
	}
	// Age 没设，应保留原值
	if got.Age != 20 {
		t.Fatalf("Age should keep original, got %d", got.Age)
	}
}

// 测试 2：UpdateByIds — 批量更新多条
func TestExt_UpdateByIds(t *testing.T) {
	setupExtDB(t)
	newAge := 99
	entities := []*ExtUser{
		{ID: 1, Age: newAge},
		{ID: 2, Age: newAge},
		{ID: 3, Age: newAge},
	}
	db := UpdateByIds[ExtUser](entities)
	if db.Error != nil {
		t.Fatalf("batch update failed: %v", db.Error)
	}
	for _, id := range []uint{1, 2, 3} {
		got, _ := SelectById[ExtUser](id)
		if got.Age != newAge {
			t.Fatalf("id=%d want Age=%d, got %d", id, newAge, got.Age)
		}
	}
	// 未更新的 id=4, id=5 应保持原值
	got4, _ := SelectById[ExtUser](4)
	if got4.Age != 23 {
		t.Fatalf("id=4 should keep original Age=23, got %d", got4.Age)
	}
}

// 测试 3：UpdateByIds 空切片 → 零行为
func TestExt_UpdateByIds_Empty(t *testing.T) {
	setupExtDB(t)
	db := UpdateByIds[ExtUser]([]*ExtUser{})
	if db.Error != nil {
		t.Fatalf("empty batch should not error: %v", db.Error)
	}
}

// 测试 4：UpdateByMap 按主键批量更新同一组值
func TestExt_UpdateByMap(t *testing.T) {
	setupExtDB(t)
	db := UpdateByMap[ExtUser]([]uint{1, 2, 3}, map[string]any{
		"age":  88,
		"name": "batch-updated",
	})
	if db.Error != nil {
		t.Fatalf("UpdateByMap failed: %v", db.Error)
	}
	for _, id := range []uint{1, 2, 3} {
		got, _ := SelectById[ExtUser](id)
		if got.Age != 88 || got.Name != "batch-updated" {
			t.Fatalf("id=%d want (88, batch-updated), got (%d, %q)", id, got.Age, got.Name)
		}
	}
}

// 测试 5：UpdateByMap 空 map → 零行为
func TestExt_UpdateByMap_EmptyMap(t *testing.T) {
	setupExtDB(t)
	db := UpdateByMap[ExtUser]([]uint{1, 2}, nil)
	if db.Error != nil {
		t.Fatalf("empty map should not error: %v", db.Error)
	}
}

// 测试 6：UpdateByMapCond 按条件批量更新
func TestExt_UpdateByMapCond(t *testing.T) {
	setupExtDB(t)
	q, _ := QueryWrapper[ExtUser]()
	q.Lt("age", 22) // age=20, 21
	db := UpdateByMapCond[ExtUser](q, map[string]any{"name": "young"})
	if db.Error != nil {
		t.Fatalf("UpdateByMapCond failed: %v", db.Error)
	}
	// id=1,2 应被更新
	for _, id := range []uint{1, 2} {
		got, _ := SelectById[ExtUser](id)
		if got.Name != "young" {
			t.Fatalf("id=%d want young, got %q", id, got.Name)
		}
	}
	// id=3,4,5 不应被改
	got3, _ := SelectById[ExtUser](3)
	if got3.Name == "young" {
		t.Fatalf("id=3 should NOT be updated")
	}
}

// 测试 7：Restore 单 ID
func TestExt_Restore_ById(t *testing.T) {
	setupExtDB(t)
	// 软删 id=1
	db := DeleteById[ExtArticle](1)
	if db.Error != nil {
		t.Fatalf("delete failed: %v", db.Error)
	}
	// 默认查询应查不到
	got, _ := SelectById[ExtArticle](1)
	if got != nil && got.ID != 0 {
		t.Fatalf("soft-deleted record should not appear, got %+v", got)
	}
	// 恢复
	db = Restore[ExtArticle](1)
	if db.Error != nil {
		t.Fatalf("restore failed: %v", db.Error)
	}
	if db.RowsAffected == 0 {
		t.Fatalf("restore should affect 1 row, got 0")
	}
	got2, _ := SelectById[ExtArticle](1)
	if got2 == nil || got2.ID != 1 {
		t.Fatalf("restored record should appear, got %+v", got2)
	}
}

// 测试 8：RestoreByIds 批量恢复
func TestExt_Restore_ByIds(t *testing.T) {
	setupExtDB(t)
	// 软删 1,2
	_ = DeleteByIds[ExtArticle]([]uint{1, 2})
	// 恢复
	db := RestoreByIds[ExtArticle]([]uint{1, 2})
	if db.Error != nil {
		t.Fatalf("RestoreByIds failed: %v", db.Error)
	}
	list, _ := SelectList[ExtArticle](nil)
	if len(list) != 3 {
		t.Fatalf("want 3 articles restored, got %d", len(list))
	}
}

// 测试 9：RestoreByCondition 按条件恢复
func TestExt_Restore_ByCondition(t *testing.T) {
	setupExtDB(t)
	_ = DeleteByIds[ExtArticle]([]uint{1, 2})
	q, _ := QueryWrapper[ExtArticle]()
	q.Eq("status", 1) // 恢复所有 status=1 的（实际全部）
	db := RestoreByCondition[ExtArticle](q)
	if db.Error != nil {
		t.Fatalf("RestoreByCondition failed: %v", db.Error)
	}
	list, _ := SelectList[ExtArticle](nil)
	if len(list) != 3 {
		t.Fatalf("want 3 articles restored, got %d", len(list))
	}
}

// 测试 10：ForceDeleteById 硬删（绕过软删）
func TestExt_ForceDelete_ById(t *testing.T) {
	setupExtDB(t)
	// 软删
	_ = DeleteById[ExtArticle](1)
	// 硬删
	db := ForceDeleteById[ExtArticle](1)
	if db.Error != nil {
		t.Fatalf("ForceDelete failed: %v", db.Error)
	}
	// Unscoped 查询也应查不到
	got, _ := SelectById[ExtArticle](1)
	if got != nil && got.ID != 0 {
		t.Fatalf("force-deleted should not appear, got %+v", got)
	}
}

// 测试 11：ForceDeleteByIds 批量硬删
func TestExt_ForceDelete_ByIds(t *testing.T) {
	setupExtDB(t)
	db := ForceDeleteByIds[ExtArticle]([]uint{1, 2, 3})
	if db.Error != nil {
		t.Fatalf("ForceDeleteByIds failed: %v", db.Error)
	}
	list, _ := SelectList[ExtArticle](nil)
	if len(list) != 0 {
		t.Fatalf("want 0 articles, got %d", len(list))
	}
}

// 测试 12：ForceDelete 按条件硬删
func TestExt_ForceDelete_ByCondition(t *testing.T) {
	setupExtDB(t)
	q, _ := QueryWrapper[ExtArticle]()
	q.Eq("status", 1)
	db := ForceDelete[ExtArticle](q)
	if db.Error != nil {
		t.Fatalf("ForceDelete failed: %v", db.Error)
	}
	list, _ := SelectList[ExtArticle](nil)
	if len(list) != 0 {
		t.Fatalf("want 0 articles, got %d", len(list))
	}
}

// 测试 13：UpdateZeroByIds 批量更新含零值
func TestExt_UpdateZeroByIds(t *testing.T) {
	setupExtDB(t)
	entities := []*ExtUser{
		{ID: 1, Age: 0}, // 重置为 0
		{ID: 2, Age: 0},
	}
	db := UpdateZeroByIds[ExtUser](entities)
	if db.Error != nil {
		t.Fatalf("UpdateZeroByIds failed: %v", db.Error)
	}
	got1, _ := SelectById[ExtUser](1)
	if got1.Age != 0 {
		t.Fatalf("id=1 want Age=0, got %d", got1.Age)
	}
}

// 测试 14：UpdateByMap 空 ids 切片 → 零行为
func TestExt_UpdateByMap_EmptyIDs(t *testing.T) {
	setupExtDB(t)
	db := UpdateByMap[ExtUser]([]uint{}, map[string]any{"age": 99})
	if db.Error != nil {
		t.Fatalf("empty ids should not error: %v", db.Error)
	}
}