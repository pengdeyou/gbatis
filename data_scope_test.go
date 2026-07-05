package gbatis

import (
	"context"
	"testing"
)

// TestDataScopePlugin 验证 DataScopePlugin 行为
func TestDataScopePlugin(t *testing.T) {
	plugin := &DataScopePlugin{}
	if plugin.Name() != "gbatis:data_scope" {
		t.Errorf("Name 期望 'gbatis:data_scope', 得到 '%s'", plugin.Name())
	}
}

// TestDataScopeConstants 检查 dataScope 常量
func TestDataScopeConstants(t *testing.T) {
	if DataScopeAll != 1 {
		t.Errorf("DataScopeAll 期望 1, 得到 %d", DataScopeAll)
	}
	if DataScopeTenant != 5 {
		t.Errorf("DataScopeTenant 期望 5, 得到 %d", DataScopeTenant)
	}
	if DataScopeOrg != 6 {
		t.Errorf("DataScopeOrg 期望 6, 得到 %d", DataScopeOrg)
	}
	// 旧版兼容
	if DataScopeMerchant != 6 {
		t.Errorf("DataScopeMerchant (deprecated) 期望 6, 得到 %d", DataScopeMerchant)
	}
}

// TestWithDataScope 检查 ctx 注入 (新 API)
func TestWithDataScope(t *testing.T) {
	ctx := WithDataScope(context.Background(), DataScopeOrg, 1, 100, 2)
	scope, tenant, org, user := GetDataScope(ctx)
	if scope != DataScopeOrg {
		t.Errorf("scope 期望 %d, 得到 %d", DataScopeOrg, scope)
	}
	if tenant != 1 {
		t.Errorf("tenant 期望 1, 得到 %d", tenant)
	}
	if org != 100 {
		t.Errorf("org 期望 100, 得到 %d", org)
	}
	if user != 2 {
		t.Errorf("user 期望 2, 得到 %d", user)
	}
}

// TestGetDataScopeNil 处理 nil ctx
func TestGetDataScopeNil(t *testing.T) {
	scope, tenant, org, user := GetDataScope(nil)
	if scope != 0 || tenant != 0 || org != 0 || user != 0 {
		t.Errorf("nil ctx 应返回全 0, 得到 scope=%d tenant=%d org=%d user=%d", scope, tenant, org, user)
	}
}

// TestSetDataScopeColumns 验证自定义字段名 (新 API)
func TestSetDataScopeColumns(t *testing.T) {
	originalTenant := DataScopeConfig.TenantColumn
	originalOrg := DataScopeConfig.OrgColumn

	SetDataScopeColumns("custom_tenant", "custom_org")
	if DataScopeConfig.TenantColumn != "custom_tenant" {
		t.Errorf("TenantColumn 配置失败")
	}
	if DataScopeConfig.OrgColumn != "custom_org" {
		t.Errorf("OrgColumn 配置失败")
	}

	DataScopeConfig.TenantColumn = originalTenant
	DataScopeConfig.OrgColumn = originalOrg
}

// TestDataScopeMetrics 验证指标收集 (新 API: org_queries)
func TestDataScopeMetrics(t *testing.T) {
	plugin := &DataScopePlugin{}
	plugin.ResetMetrics()

	plugin.TotalQueries.Add(5)
	plugin.TenantQueries.Add(2)
	plugin.OrgQueries.Add(3)

	m := plugin.GetMetrics()
	if m["total_queries"] != 5 {
		t.Errorf("total_queries 期望 5, 得到 %d", m["total_queries"])
	}
	if m["tenant_queries"] != 2 {
		t.Errorf("tenant_queries 期望 2, 得到 %d", m["tenant_queries"])
	}
	if m["org_queries"] != 3 {
		t.Errorf("org_queries 期望 3, 得到 %d", m["org_queries"])
	}
}

// TestDataScopeBackwardCompat 验证旧版 API 仍可用
func TestDataScopeBackwardCompat(t *testing.T) {
	// 旧版 WithDataScopeMerchant
	ctx := WithDataScopeMerchant(context.Background(), DataScopeMerchant, 1, 100, 2)
	scope, tenant, org, _ := GetDataScope(ctx)
	if scope != DataScopeOrg { // 等价
		t.Errorf("旧版 scope 期望 %d, 得到 %d", DataScopeOrg, scope)
	}
	if tenant != 1 {
		t.Errorf("旧版 tenant 期望 1, 得到 %d", tenant)
	}
	if org != 100 {
		t.Errorf("旧版 org 期望 100, 得到 %d", org)
	}

	// 旧版 SetDataScopeConfig 仍可用
	SetDataScopeConfig("t", "o")
	if DataScopeConfig.TenantColumn != "t" {
		t.Errorf("SetDataScopeConfig 不工作")
	}
	if DataScopeConfig.OrgColumn != "o" {
		t.Errorf("SetDataScopeConfig 不工作")
	}
	// 还原
	SetDataScopeColumns("tenant_id", "org_id")
}

// TestDataScopeCallback 验证 callback 注册不 panic
func TestDataScopeCallback(t *testing.T) {
	_ = &DataScopePlugin{}
	t.Skip("需要真实数据库, 集成测试覆盖")
}