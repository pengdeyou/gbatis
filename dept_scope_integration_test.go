/*
 * DeptScope Plugin 集成测试 (sqlite 真实查询)
 * 放在 gbatis_test 包避免 import cycle
 */

package gbatis_test

import (
	"context"
	"testing"

	"gitee.com/gbatis/gbatis"
	"gitee.com/gbatis/gbatis/driver/sqlite"
)

type DeptOrder struct {
	ID        uint   `gbatis:"primarykey;autoIncrement"`
	Title     string `gbatis:"size:100"`
	DeptID    int64  `gbatis:"column:dept_id;index"`
	CreatedBy int64  `gbatis:"column:created_by;index"`
}

func setupDeptDB(t *testing.T) *gbatis.DB {
	t.Helper()
	tmpFile := t.TempDir() + "/dept_test.db"
	db, err := gbatis.Open(sqlite.Open(tmpFile), &gbatis.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := db.Use(&gbatis.DeptScopePlugin{}); err != nil {
		t.Fatalf("use plugin: %v", err)
	}
	if err := db.AutoMigrate(&DeptOrder{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	orders := []*DeptOrder{
		{ID: 1, Title: "dept-100-by-alice", DeptID: 100, CreatedBy: 1},
		{ID: 2, Title: "dept-200-by-alice", DeptID: 200, CreatedBy: 1},
		{ID: 3, Title: "dept-100-by-bob", DeptID: 100, CreatedBy: 2},
		{ID: 4, Title: "dept-300-by-bob", DeptID: 300, CreatedBy: 2},
	}
	for _, o := range orders {
		db.Create(o)
	}
	return db
}

// TestDeptScope_Dept 本部门 — 仅 dept_id=100 的 2 条
func TestDeptScope_Dept(t *testing.T) {
	db := setupDeptDB(t)
	ctx := gbatis.WithDeptScope(context.Background(), gbatis.DeptScopeDept, 100, 0)
	var list []*DeptOrder
	if err := db.WithContext(ctx).Find(&list).Error; err != nil {
		t.Fatalf("query failed: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("DeptScopeDept=100 应返 2 条, got %d", len(list))
	}
	for _, o := range list {
		if o.DeptID != 100 {
			t.Errorf("应只返 dept_id=100, got %d", o.DeptID)
		}
	}
}

// TestDeptScope_Subtree 本部门及子部门 — 注入 [100, 200, 300] 应返 4 条
func TestDeptScope_Subtree(t *testing.T) {
	db := setupDeptDB(t)
	ctx := gbatis.WithDeptScope(context.Background(), gbatis.DeptScopeSubtree, 100, 0)
	ctx = gbatis.WithDeptSubtreeIds(ctx, []int64{100, 200, 300})
	var list []*DeptOrder
	if err := db.WithContext(ctx).Find(&list).Error; err != nil {
		t.Fatalf("query failed: %v", err)
	}
	if len(list) != 4 {
		t.Fatalf("DeptScopeSubtree=[100,200,300] 应返 4 条, got %d", len(list))
	}
}

// TestDeptScope_Subtree_Fallback 业务侧没注入子部门列表 → 退化为本部门
func TestDeptScope_Subtree_Fallback(t *testing.T) {
	db := setupDeptDB(t)
	ctx := gbatis.WithDeptScope(context.Background(), gbatis.DeptScopeSubtree, 100, 0)
	// 不调 WithDeptSubtreeIds
	var list []*DeptOrder
	if err := db.WithContext(ctx).Find(&list).Error; err != nil {
		t.Fatalf("query failed: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("fallback 应只返 dept_id=100 (2 条), got %d", len(list))
	}
}

// TestDeptScope_Subtree_AutoIncludeRoot 业务侧只注入子部门没包含自己 → 自动补 root
func TestDeptScope_Subtree_AutoIncludeRoot(t *testing.T) {
	db := setupDeptDB(t)
	ctx := gbatis.WithDeptScope(context.Background(), gbatis.DeptScopeSubtree, 100, 0)
	ctx = gbatis.WithDeptSubtreeIds(ctx, []int64{200, 300}) // 没包含 root 100
	var list []*DeptOrder
	if err := db.WithContext(ctx).Find(&list).Error; err != nil {
		t.Fatalf("query failed: %v", err)
	}
	if len(list) != 4 {
		t.Fatalf("auto-include root 应返 4 条, got %d", len(list))
	}
}

// TestDeptScope_Self 仅本人 — 仅 created_by=1 的 2 条
func TestDeptScope_Self(t *testing.T) {
	db := setupDeptDB(t)
	ctx := gbatis.WithDeptScope(context.Background(), gbatis.DeptScopeSelf, 0, 1)
	var list []*DeptOrder
	if err := db.WithContext(ctx).Find(&list).Error; err != nil {
		t.Fatalf("query failed: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("DeptScopeSelf=1 应返 2 条, got %d", len(list))
	}
	for _, o := range list {
		if o.CreatedBy != 1 {
			t.Errorf("应只返 created_by=1, got %d", o.CreatedBy)
		}
	}
}

// TestDeptScope_All 全部 — 不过滤
func TestDeptScope_All(t *testing.T) {
	db := setupDeptDB(t)
	ctx := gbatis.WithDeptScope(context.Background(), gbatis.DeptScopeAll, 0, 0)
	var list []*DeptOrder
	if err := db.WithContext(ctx).Find(&list).Error; err != nil {
		t.Fatalf("query failed: %v", err)
	}
	if len(list) != 4 {
		t.Fatalf("DeptScopeAll 应返全部 4 条, got %d", len(list))
	}
}

// TestDeptScope_NoCtx 缺 ctx → 返全部 (与未注册 plugin 行为一致)
func TestDeptScope_NoCtx(t *testing.T) {
	db := setupDeptDB(t)
	var list []*DeptOrder
	if err := db.Find(&list).Error; err != nil {
		t.Fatalf("query failed: %v", err)
	}
	if len(list) != 4 {
		t.Fatalf("缺 ctx 应返全部 4 条, got %d", len(list))
	}
}

// TestDeptScope_UpdateDelete 验证 update/delete 也受 plugin 控制
func TestDeptScope_UpdateDelete(t *testing.T) {
	db := setupDeptDB(t)

	// DeptScopeSelf: 只能更新自己的
	ctx := gbatis.WithDeptScope(context.Background(), gbatis.DeptScopeSelf, 0, 1)
	res := db.WithContext(ctx).Model(&DeptOrder{}).
		Where("1=1").Update("title", "updated-by-self")
	if res.Error != nil {
		t.Fatalf("update failed: %v", res.Error)
	}
	// alice 创建了 2 条, 应该更新 2 条
	if res.RowsAffected != 2 {
		t.Errorf("Self update 应影响 2 条 (alice 的), got %d", res.RowsAffected)
	}

	// DeptScopeDept=100: 只能删除 100 部门的
	ctx = gbatis.WithDeptScope(context.Background(), gbatis.DeptScopeDept, 100, 0)
	res = db.WithContext(ctx).Where("1=1").Delete(&DeptOrder{})
	if res.Error != nil {
		t.Fatalf("delete failed: %v", res.Error)
	}
	if res.RowsAffected != 2 {
		t.Errorf("Dept=100 delete 应影响 2 条, got %d", res.RowsAffected)
	}
}