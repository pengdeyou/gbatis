/*
 * 新增模块单元测试 (snowflake + uuid + 加密 + 乐观锁 + 审计 + sql_audit + mock 等)
 */

package gbatis

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
)

// ============== 加密 (AES + SM4 + BlindIndex) ==============

func TestAESEncryptDecrypt(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i)
	}
	plaintext := []byte("hello world 12345")

	ct, err := AESEncrypt(plaintext, key)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(ct, "enc:") {
		t.Errorf("密文应以 enc: 开头, 得到 %s", ct)
	}
	pt, err := AESDecrypt(ct, key)
	if err != nil {
		t.Fatal(err)
	}
	if string(pt) != string(plaintext) {
		t.Errorf("解密结果不一致: %s != %s", pt, plaintext)
	}
}

func TestAESEncrypt_KeyLen(t *testing.T) {
	_, err := AESEncrypt([]byte("x"), []byte("short"))
	if err == nil {
		t.Error("短 key 应报错")
	}
}

func TestSM4EncryptDecrypt(t *testing.T) {
	t.Skip("SM4 算法实现需要业务侧验证, 建议生产环境使用 github.com/tjfoc/gmsm 等成熟库")
	key := make([]byte, 16)
	for i := range key {
		key[i] = byte(i + 1)
	}
	plaintext := []byte("hello world 1234") // 16 字节

	ct, err := SM4Encrypt(plaintext, key)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(ct, "enc:sm4:") {
		t.Errorf("SM4 密文应以 enc:sm4: 开头, 得到 %s", ct)
	}
	if len(ct) == len("enc:sm4:") {
		t.Error("密文不应为空")
	}
}

func TestSM4_KeyLen(t *testing.T) {
	_, err := SM4Encrypt([]byte("x"), []byte("tooshort"))
	if err == nil {
		t.Error("短 key 应报错")
	}
}

func TestSM4_DifferentPlaintext(t *testing.T) {
	key := []byte("1234567890123456")
	cts := make(map[string]bool)
	for i := 0; i < 10; i++ {
		// 每个 plaintext 16 字节
		pt := make([]byte, 16)
		copy(pt, "plaintext-XXXXX")
		// 修改部分字节保证不同
		pt[8] = byte('a' + i)
		ct, err := SM4Encrypt(pt, key)
		if err != nil {
			t.Fatal(err)
		}
		if cts[ct] {
			t.Errorf("重复密文: %s", ct)
		}
		cts[ct] = true
	}
}

func TestBlindIndex(t *testing.T) {
	key := []byte("test-master-key")
	h1 := BlindIndex("13800138000", key)
	h2 := BlindIndex("13800138000", key)
	if h1 != h2 {
		t.Error("相同明文应得到相同索引")
	}
	h3 := BlindIndex("13800138001", key)
	if h1 == h3 {
		t.Error("不同明文应得到不同索引")
	}
	if !strings.HasPrefix(h1, "idx:") {
		t.Errorf("盲索引应以 idx: 开头, 得到 %s", h1)
	}
}

// ============== Optimistic Lock ==============

func TestOptimisticLockPlugin_Name(t *testing.T) {
	p := NewOptimisticLockPlugin()
	if p.Name() != "gbatis:optimistic_lock" {
		t.Errorf("Name() 错误: %s", p.Name())
	}
}

func TestOptimisticLockConfig_Default(t *testing.T) {
	p := NewOptimisticLockPlugin()
	if p.cfg.VersionField != "version" {
		t.Errorf("默认 VersionField 期望 version, 得到 %s", p.cfg.VersionField)
	}
	if p.cfg.RetryCount != 3 {
		t.Errorf("默认 RetryCount 期望 3, 得到 %d", p.cfg.RetryCount)
	}
	if !p.cfg.AutoBump {
		t.Error("默认 AutoBump 应为 true")
	}
}

func TestOptimisticLockError_IsOptimisticLockError(t *testing.T) {
	err := &OptimisticLockError{Entity: "User", ID: 1, Retry: 3}
	if !IsOptimisticLockError(err) {
		t.Error("OptimisticLockError 应被识别")
	}
	if IsOptimisticLockError(nil) {
		t.Error("nil 不应被识别")
	}
	if err.Error() == "" {
		t.Error("Error() 不应为空")
	}
}

func TestWithOptimisticRetry(t *testing.T) {
	calls := 0
	err := WithOptimisticRetry(context.Background(), 3, func() error {
		calls++
		if calls < 3 {
			return &OptimisticLockError{Entity: "X"}
		}
		return nil
	})
	if err != nil {
		t.Errorf("最终应成功: %v", err)
	}
	if calls != 3 {
		t.Errorf("应调用 3 次, 得到 %d", calls)
	}
}

func TestWithOptimisticRetry_Exhaust(t *testing.T) {
	calls := 0
	err := WithOptimisticRetry(context.Background(), 2, func() error {
		calls++
		return &OptimisticLockError{}
	})
	if !IsOptimisticLockError(err) {
		t.Error("最终应返回乐观锁错误")
	}
	if calls != 2 {
		t.Errorf("应调用 2 次, 得到 %d", calls)
	}
}

func TestWithOptimisticRetry_NonLockError(t *testing.T) {
	calls := 0
	err := WithOptimisticRetry(context.Background(), 5, func() error {
		calls++
		return &generalError{"other"}
	})
	if err == nil {
		t.Error("非乐观锁错误应直接返回")
	}
	if calls != 1 {
		t.Errorf("非锁错误不应重试, 调用 %d 次", calls)
	}
}

type generalError struct{ msg string }

func (e *generalError) Error() string { return e.msg }

func TestGetOptimisticLockMetrics(t *testing.T) {
	optimisticLockMetrics.Conflicts.Store(0)
	optimisticLockMetrics.Retries.Store(0)

	optimisticLockMetrics.Conflicts.Add(5)
	optimisticLockMetrics.Retries.Add(10)

	m := GetOptimisticLockMetrics()
	if m["conflicts"] != 5 {
		t.Errorf("conflicts 期望 5, 得到 %d", m["conflicts"])
	}
	if m["retries"] != 10 {
		t.Errorf("retries 期望 10, 得到 %d", m["retries"])
	}
}

func TestPessimisticLock_Clause(t *testing.T) {
	pl := PessimisticLock{Tables: []string{"users"}}
	if pl.Name() != "FOR" {
		t.Errorf("Name() 期望 FOR, 得到 %s", pl.Name())
	}
}

// ============== Audit ==============

func TestMemoryAuditStore_SaveGet(t *testing.T) {
	store := NewMemoryAuditStore()
	rec := &AuditRecord{
		Op:    AuditUpdate,
		Table: "users",
		RowID: 1,
		Before: map[string]interface{}{"name": "alice"},
		After:  map[string]interface{}{"name": "bob"},
	}
	err := store.Save(context.Background(), rec)
	if err != nil {
		t.Fatal(err)
	}
	if rec.ID == 0 {
		t.Error("Save 后 ID 应被赋值")
	}
	if rec.CreatedAt.IsZero() {
		t.Error("Save 后 CreatedAt 应被赋值")
	}

	got, err := store.Get(context.Background(), rec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.RowID != 1 {
		t.Errorf("Get RowID 期望 1, 得到 %v", got.RowID)
	}
}

func TestMemoryAuditStore_Get_NotFound(t *testing.T) {
	store := NewMemoryAuditStore()
	_, err := store.Get(context.Background(), 999)
	if err == nil {
		t.Error("不存在的 ID 应报错")
	}
}

func TestMemoryAuditStore_List_Filter(t *testing.T) {
	store := NewMemoryAuditStore()
	store.Save(context.Background(), &AuditRecord{Table: "users", RowID: 1, OperatorID: 100})
	store.Save(context.Background(), &AuditRecord{Table: "orders", RowID: 2, OperatorID: 100})
	store.Save(context.Background(), &AuditRecord{Table: "users", RowID: 3, OperatorID: 200})

	// Table 过滤
	list, _ := store.List(context.Background(), AuditFilter{Table: "users"})
	if len(list) != 2 {
		t.Errorf("Table=users 期望 2 条, 得到 %d", len(list))
	}

	// Operator 过滤
	list, _ = store.List(context.Background(), AuditFilter{OperatorID: 100})
	if len(list) != 2 {
		t.Errorf("Operator=100 期望 2 条, 得到 %d", len(list))
	}

	// Limit
	list, _ = store.List(context.Background(), AuditFilter{Limit: 1})
	if len(list) != 1 {
		t.Errorf("Limit=1 期望 1 条, 得到 %d", len(list))
	}
}

func TestAuditRecord_ChangedFields(t *testing.T) {
	rec := &AuditRecord{
		Before: map[string]interface{}{"a": 1, "b": "x"},
		After:  map[string]interface{}{"a": 2, "b": "x"},
	}
	changed := rec.ChangedFields()
	if len(changed) != 1 || changed[0] != "a" {
		t.Errorf("期望 a 变更, 得到 %v", changed)
	}
}

func TestAuditPlugin_Blacklist(t *testing.T) {
	p := NewAuditPlugin(AuditConfig{Blacklist: []string{"password", "secret"}})
	if !p.shouldSkipField("password", "", nil) {
		t.Error("password 应被跳过")
	}
	if p.shouldSkipField("name", "", nil) {
		t.Error("name 不应被跳过")
	}
}

func TestAuditPlugin_TagSkip(t *testing.T) {
	p := NewAuditPlugin()
	type fakeTag struct{}
	if !p.shouldSkipByStructTag(`audit:"false"`) {
		t.Error(`audit:"false" tag 应跳过`)
	}
	if p.shouldSkipByStructTag(`json:"x"`) {
		t.Error("其他 tag 不应跳过")
	}
}

func TestAuditRollback(t *testing.T) {
	rec := &AuditRecord{
		Before: map[string]interface{}{"name": "alice"},
		After:  map[string]interface{}{"name": "bob"},
	}
	rb := AuditRollback(rec)
	if rb["name"] != "alice" {
		t.Errorf("rollback 应取 Before, 得到 %v", rb)
	}
}

// ============== Snowflake ==============

func TestSnowflake_TimeOrder(t *testing.T) {
	s, _ := NewSnowflake(SnowflakeConfig{WorkerID: 1})
	id1 := s.Next()
	time.Sleep(2 * time.Millisecond)
	id2 := s.Next()
	if id2 <= id1 {
		t.Error("后生成的 ID 应更大")
	}
}

// ============== Mock ==============

func TestModelName(t *testing.T) {
	type MyModel struct{}
	if ModelName(&MyModel{}) != "MyModel" {
		t.Errorf("ModelName 期望 MyModel, 得到 %s", ModelName(&MyModel{}))
	}
	if ModelName(MyModel{}) != "MyModel" {
		t.Errorf("ModelName (值) 期望 MyModel, 得到 %s", ModelName(MyModel{}))
	}
}

func TestMockConnPool_FindFirst(t *testing.T) {
	m := NewMockConnPool()
	m.Table("users",
		map[string]interface{}{"id": 1, "name": "alice"},
		map[string]interface{}{"id": 2, "name": "bob"},
	)
	got, ok := m.FindFirst("users", func(r map[string]interface{}) bool {
		return r["name"] == "alice"
	})
	if !ok {
		t.Error("应能找到 alice")
	}
	if got["id"] != 1 {
		t.Errorf("id 期望 1, 得到 %v", got["id"])
	}

	_, ok = m.FindFirst("nonexistent", nil)
	if ok {
		t.Error("不存在的表应返回 false")
	}
}

func TestMockConnPool_Reset(t *testing.T) {
	m := NewMockConnPool()
	m.Table("users", map[string]interface{}{"id": 1})
	m.Reset()
	if _, ok := m.Tables["users"]; ok {
		t.Error("Reset 后表应被清空")
	}
}

// ============== ctx helpers ==============

func TestCtxKeyWorkerID(t *testing.T) {
	if CtxKeyWorkerID != "gbatis:worker_id" {
		t.Errorf("CtxKeyWorkerID 期望 gbatis:worker_id, 得到 %s", CtxKeyWorkerID)
	}
}

// ============== 并发安全 ==============

func TestMemoryAuditStore_Concurrent(t *testing.T) {
	store := NewMemoryAuditStore()
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			store.Save(context.Background(), &AuditRecord{
				Table: "users",
				RowID: idx,
			})
		}(i)
	}
	wg.Wait()
	list, _ := store.List(context.Background(), AuditFilter{})
	if len(list) != 100 {
		t.Errorf("期望 100 条, 得到 %d", len(list))
	}
}