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
	if DataScopeMerchant != 6 {
		t.Errorf("DataScopeMerchant 期望 6, 得到 %d", DataScopeMerchant)
	}
}

// TestWithDataScope 检查 ctx 注入
func TestWithDataScope(t *testing.T) {
	ctx := WithDataScope(context.Background(), DataScopeMerchant, 1, 100, 2)
	scope, tenant, mer, user := GetDataScope(ctx)
	if scope != DataScopeMerchant {
		t.Errorf("scope 期望 %d, 得到 %d", DataScopeMerchant, scope)
	}
	if tenant != 1 {
		t.Errorf("tenant 期望 1, 得到 %d", tenant)
	}
	if mer != 100 {
		t.Errorf("mer 期望 100, 得到 %d", mer)
	}
	if user != 2 {
		t.Errorf("user 期望 2, 得到 %d", user)
	}
}

// TestGetDataScopeNil 处理 nil ctx
func TestGetDataScopeNil(t *testing.T) {
	scope, tenant, mer, user := GetDataScope(nil)
	if scope != 0 || tenant != 0 || mer != 0 || user != 0 {
		t.Errorf("nil ctx 应返回全 0, 得到 scope=%d tenant=%d mer=%d user=%d", scope, tenant, mer, user)
	}
}

// TestSetDataScopeConfig 验证自定义字段名
func TestSetDataScopeConfig(t *testing.T) {
	originalTenant := DataScopeConfig.TenantColumn
	originalMer := DataScopeConfig.MerColumn

	SetDataScopeConfig("custom_tenant", "custom_mer")
	if DataScopeConfig.TenantColumn != "custom_tenant" {
		t.Errorf("TenantColumn 配置失败")
	}
	if DataScopeConfig.MerColumn != "custom_mer" {
		t.Errorf("MerColumn 配置失败")
	}

	DataScopeConfig.TenantColumn = originalTenant
	DataScopeConfig.MerColumn = originalMer
}

// TestDataScopeMetrics 验证指标收集
func TestDataScopeMetrics(t *testing.T) {
	plugin := &DataScopePlugin{}
	plugin.ResetMetrics()

	plugin.TotalQueries.Add(5)
	plugin.TenantQueries.Add(2)
	plugin.MerchantQueries.Add(3)

	m := plugin.GetMetrics()
	if m["total_queries"] != 5 {
		t.Errorf("total_queries 期望 5, 得到 %d", m["total_queries"])
	}
	if m["tenant_queries"] != 2 {
		t.Errorf("tenant_queries 期望 2, 得到 %d", m["tenant_queries"])
	}
	if m["merchant_queries"] != 3 {
		t.Errorf("merchant_queries 期望 3, 得到 %d", m["merchant_queries"])
	}
}

// TestDataScopeCallback 验证 callback 注册不 panic
// 真实 callback 行为需要 db 连接, 集成测试覆盖
func TestDataScopeCallback(t *testing.T) {
	_ = &DataScopePlugin{}
	// 真实测试需要 sqlmock 或 sqlite
	t.Skip("需要真实数据库, 集成测试覆盖")
}