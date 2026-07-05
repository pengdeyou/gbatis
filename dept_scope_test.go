/*
 * DeptScope Plugin 测试 — 覆盖 4 级 scope + ctx 注入
 * 集成测试 (sqlite) 在 dept_scope_integration_test.go 中
 */

package gbatis

import (
	"context"
	"testing"
)

// TestDeptScopeConstants 检查 deptScope 常量
func TestDeptScopeConstants(t *testing.T) {
	if DeptScopeAll != 1 {
		t.Errorf("DeptScopeAll 期望 1, 得到 %d", DeptScopeAll)
	}
	if DeptScopeDept != 2 {
		t.Errorf("DeptScopeDept 期望 2, 得到 %d", DeptScopeDept)
	}
	if DeptScopeSubtree != 3 {
		t.Errorf("DeptScopeSubtree 期望 3, 得到 %d", DeptScopeSubtree)
	}
	if DeptScopeSelf != 4 {
		t.Errorf("DeptScopeSelf 期望 4, 得到 %d", DeptScopeSelf)
	}
}

// TestWithDeptScope 检查 ctx 注入
func TestWithDeptScope(t *testing.T) {
	ctx := WithDeptScope(context.Background(), DeptScopeDept, 100, 7)
	scope, deptId, userId := GetDeptScope(ctx)
	if scope != DeptScopeDept {
		t.Errorf("scope 期望 %d, 得到 %d", DeptScopeDept, scope)
	}
	if deptId != 100 {
		t.Errorf("deptId 期望 100, 得到 %d", deptId)
	}
	if userId != 7 {
		t.Errorf("userId 期望 7, 得到 %d", userId)
	}
}

// TestGetDeptScopeNil 处理 nil ctx
func TestGetDeptScopeNil(t *testing.T) {
	scope, deptId, userId := GetDeptScope(nil)
	if scope != 0 || deptId != 0 || userId != 0 {
		t.Errorf("nil ctx 应返回全 0, got scope=%d dept=%d user=%d", scope, deptId, userId)
	}
}

// TestWithDeptSubtreeIds 检查子部门列表注入
func TestWithDeptSubtreeIds(t *testing.T) {
	ctx := WithDeptSubtreeIds(context.Background(), []int64{1, 2, 3})
	ids := GetDeptSubtreeIds(ctx)
	if len(ids) != 3 || ids[0] != 1 || ids[2] != 3 {
		t.Errorf("subtree ids 期望 [1,2,3], 得到 %v", ids)
	}
}

// TestGetDeptSubtreeIdsNil 处理 nil ctx
func TestGetDeptSubtreeIdsNil(t *testing.T) {
	if ids := GetDeptSubtreeIds(nil); ids != nil {
		t.Errorf("nil ctx 应返回 nil, got %v", ids)
	}
}

// TestSetDeptScopeColumns 验证自定义字段名
func TestSetDeptScopeColumns(t *testing.T) {
	originalDept := DeptScopeConfig.DeptColumn
	originalCreatedBy := DeptScopeConfig.CreatedByCol

	SetDeptScopeColumns("custom_dept", "custom_user")
	if DeptScopeConfig.DeptColumn != "custom_dept" {
		t.Errorf("DeptColumn 配置失败")
	}
	if DeptScopeConfig.CreatedByCol != "custom_user" {
		t.Errorf("CreatedByCol 配置失败")
	}

	DeptScopeConfig.DeptColumn = originalDept
	DeptScopeConfig.CreatedByCol = originalCreatedBy
}

// TestDeptScopePlugin 检查 plugin 元数据
func TestDeptScopePlugin(t *testing.T) {
	plugin := &DeptScopePlugin{}
	if plugin.Name() != "gbatis:dept_scope" {
		t.Errorf("Name 期望 'gbatis:dept_scope', 得到 '%s'", plugin.Name())
	}
}

// TestDeptScopeMetrics 验证指标收集
func TestDeptScopeMetrics(t *testing.T) {
	plugin := &DeptScopePlugin{}
	plugin.ResetMetrics()

	plugin.TotalQueries.Add(10)
	plugin.DeptQueries.Add(4)
	plugin.SubtreeQueries.Add(3)
	plugin.SelfQueries.Add(2)
	plugin.BypassedQueries.Add(1)

	m := plugin.GetMetrics()
	if m["total_queries"] != 10 {
		t.Errorf("total_queries 期望 10, 得到 %d", m["total_queries"])
	}
	if m["dept_queries"] != 4 {
		t.Errorf("dept_queries 期望 4, 得到 %d", m["dept_queries"])
	}
	if m["subtree_queries"] != 3 {
		t.Errorf("subtree_queries 期望 3, 得到 %d", m["subtree_queries"])
	}
	if m["self_queries"] != 2 {
		t.Errorf("self_queries 期望 2, 得到 %d", m["self_queries"])
	}
	if m["bypassed_queries"] != 1 {
		t.Errorf("bypassed_queries 期望 1, 得到 %d", m["bypassed_queries"])
	}
}

// TestDeptScopeCallback 验证 callback 注册不 panic
func TestDeptScopeCallback(t *testing.T) {
	_ = &DeptScopePlugin{}
	t.Skip("需要真实数据库, 集成测试在 dept_scope_integration_test.go")
}