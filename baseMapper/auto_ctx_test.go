package baseMapper

import (
	"context"
	"testing"
)

// TestRegisterCtxProvider 验证注册/注销
func TestRegisterCtxProvider(t *testing.T) {
	UnregisterCtxProvider()
	if CtxProvider() != nil {
		t.Errorf("注销后 CtxProvider 应为 nil")
	}

	RegisterCtxProvider(func() context.Context {
		return context.WithValue(context.Background(), "test_key", "test_value")
	})
	defer UnregisterCtxProvider()

	if CtxProvider() == nil {
		t.Errorf("注册后 CtxProvider 不应为 nil")
	}

	ctx := currentCtx()
	if v, ok := ctx.Value("test_key").(string); !ok || v != "test_value" {
		t.Errorf("ctx 应携带 test_value, 得到 %v", ctx.Value("test_key"))
	}
}

// TestCurrentCtxNil 未注册时返回 Background
func TestCurrentCtxNil(t *testing.T) {
	UnregisterCtxProvider()
	ctx := currentCtx()
	if ctx == nil {
		t.Errorf("未注册时也应有 ctx (Background)")
	}
	if _, ok := ctx.Deadline(); ok {
		// Background() 不应有 deadline
	}
}

// TestCurrentCtxProviderNil provider 返回 nil 时
func TestCurrentCtxProviderNil(t *testing.T) {
	UnregisterCtxProvider()
	RegisterCtxProvider(func() context.Context {
		return nil
	})
	defer UnregisterCtxProvider()

	ctx := currentCtx()
	if ctx == nil {
		t.Errorf("provider 返回 nil 时也应返回 Background")
	}
}

// TestAutoCtxFunc 验证 AutoCtx 返回的是 OptionFunc
func TestAutoCtxFunc(t *testing.T) {
	UnregisterCtxProvider()
	RegisterCtxProvider(func() context.Context {
		return context.WithValue(context.Background(), "userId", int64(42))
	})
	defer UnregisterCtxProvider()

	fn := AutoCtx()
	if fn == nil {
		t.Fatal("AutoCtx 返回 nil")
	}
	// 实际执行需要 globalDb, 跳过集成测试
	t.Log("AutoCtx() 返回 OptionFunc 正常")
}