/*
 * Snowflake / Leaf / UUID v7 / ID Plugin 单元测试
 */

package gbatis

import (
	"context"
	"reflect"
	"sync"
	"testing"
	"time"
)

// ============== Snowflake ==============

func TestSnowflake_Basic(t *testing.T) {
	s, err := NewSnowflake(SnowflakeConfig{WorkerID: 1})
	if err != nil {
		t.Fatal(err)
	}
	id1 := s.Next()
	id2 := s.Next()
	if id1 == id2 {
		t.Error("相邻两次 ID 应不同")
	}
	if id1 <= 0 {
		t.Errorf("Snowflake ID 应为正数, 得到 %d", id1)
	}
}

func TestSnowflake_WorkerIDOutOfRange(t *testing.T) {
	_, err := NewSnowflake(SnowflakeConfig{WorkerID: 1024})
	if err == nil {
		t.Error("worker_id=1024 应报错")
	}
	_, err = NewSnowflake(SnowflakeConfig{WorkerID: -1})
	if err == nil {
		t.Error("worker_id=-1 应报错")
	}
}

func TestSnowflake_Concurrent(t *testing.T) {
	s, _ := NewSnowflake(SnowflakeConfig{WorkerID: 5})
	const n = 10000
	ids := make([]int64, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			ids[idx] = s.Next()
		}(i)
	}
	wg.Wait()

	seen := make(map[int64]bool)
	for _, id := range ids {
		if seen[id] {
			t.Errorf("重复 ID: %d", id)
		}
		seen[id] = true
	}
}

func TestSnowflake_Uniqueness_DifferentWorker(t *testing.T) {
	s1, _ := NewSnowflake(SnowflakeConfig{WorkerID: 1})
	s2, _ := NewSnowflake(SnowflakeConfig{WorkerID: 2})
	id1 := s1.Next()
	id2 := s2.Next()
	if (id1 >> 12) == (id2 >> 12) && (id1&0x3FF) == (id2&0x3FF) {
		// 可能冲突, 但概率极低
		t.Logf("warning: 不同 worker 生成相近 ID: %d vs %d", id1, id2)
	}
}

func TestNextSnowflakeID(t *testing.T) {
	id := NextSnowflakeID()
	if id <= 0 {
		t.Errorf("NextSnowflakeID 应为正数, 得到 %d", id)
	}
	id2 := NextSnowflakeID(10) // worker_id=10
	if id2 <= 0 {
		t.Errorf("NextSnowflakeID(10) 应为正数, 得到 %d", id2)
	}
}

// ============== UUID v7 ==============

func TestNewUUID7_Basic(t *testing.T) {
	u := NewUUID7()
	s := u.String()
	if len(s) != 36 {
		t.Errorf("UUID v7 string 长度应为 36, 得到 %d (%s)", len(s), s)
	}
	// 检查分隔符
	if s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
		t.Errorf("UUID 格式错误: %s", s)
	}
	// version 应为 7
	if s[14] != '7' {
		t.Errorf("UUID version 应为 7, 得到 %c (UUID=%s)", s[14], s)
	}
}

func TestNewUUID7_TimeOrder(t *testing.T) {
	// UUID v7 按时间排序
	u1 := NewUUID7()
	time.Sleep(2 * time.Millisecond)
	u2 := NewUUID7()
	if u1.Time().After(u2.Time()) {
		t.Errorf("UUID v7 时间戳应递增: %v > %v", u1.Time(), u2.Time())
	}
}

func TestNewUUID7_Uniqueness(t *testing.T) {
	seen := make(map[string]bool)
	for i := 0; i < 1000; i++ {
		u := NewUUID7().String()
		if seen[u] {
			t.Errorf("UUID v7 重复: %s", u)
		}
		seen[u] = true
	}
}

func TestUUID_BytesAndBack(t *testing.T) {
	u := NewUUID7()
	b := u.Bytes()
	if len(b) != 16 {
		t.Errorf("UUID bytes 应为 16, 得到 %d", len(b))
	}
	if u.Time().IsZero() {
		t.Error("Time() 不应为零")
	}
}

// ============== ID Tag 解析 ==============

func TestParseIDTag(t *testing.T) {
	tests := []struct {
		tag      string
		algo     string
		workerID int64
	}{
		{"snowflake,worker_id=5", "snowflake", 5},
		{"uuid7", "uuid7", -1},
		{"leaf,worker_id=10", "leaf", 10},
		{"snowflake", "snowflake", -1},
		{"", "", -1},
	}
	for _, tc := range tests {
		s := ParseIDTag(tc.tag)
		if s.algo != tc.algo {
			t.Errorf("tag=%q 期望 algo=%q, 得到 %q", tc.tag, tc.algo, s.algo)
		}
		if s.workerID != tc.workerID {
			t.Errorf("tag=%q 期望 worker_id=%d, 得到 %d", tc.tag, tc.workerID, s.workerID)
		}
	}
}

// ============== Ctx 注入 ==============

func TestSetGetWorkerIDFromCtx(t *testing.T) {
	ctx := SetWorkerIDToCtx(context.Background(), 42)
	wid, ok := GetWorkerIDFromCtx(ctx)
	if !ok || wid != 42 {
		t.Errorf("期望 worker_id=42, 得到 %d (ok=%v)", wid, ok)
	}
	// 空 ctx
	if _, ok := GetWorkerIDFromCtx(nil); ok {
		t.Error("nil ctx 不应取到 worker_id")
	}
}

func TestNextSnowflakeIDFromCtx(t *testing.T) {
	ctx := SetWorkerIDToCtx(context.Background(), 7)
	id := NextSnowflakeIDFromCtx(ctx)
	if id <= 0 {
		t.Errorf("NextSnowflakeIDFromCtx 应为正数, 得到 %d", id)
	}
	// worker_id 在 bit 12-21 区间
	workerBits := (id >> snowflakeSeqBits) & snowflakeMaxWorkerID
	if workerBits != 7 {
		t.Errorf("ctx 中 worker_id=7, 但 ID worker 段 = %d, 期望 7", workerBits)
	}
}

// ============== 反射 helper ==============

func TestSetFieldValue(t *testing.T) {
	type S struct {
		ID    int64
		UID   string
		Hash  [16]byte
	}
	s := S{}
	rv := reflect.ValueOf(&s).Elem()

	setFieldValue(rv, "ID", int64(999), reflect.TypeOf(int64(0)))
	if s.ID != 999 {
		t.Errorf("ID 期望 999, 得到 %d", s.ID)
	}

	setFieldValue(rv, "UID", "abc-123", reflect.TypeOf(""))
	if s.UID != "abc-123" {
		t.Errorf("UID 期望 abc-123, 得到 %s", s.UID)
	}

	hashBytes := NewUUID7().Bytes()
	setFieldValue(rv, "Hash", hashBytes, reflect.TypeOf([16]byte{}))
	if !reflect.DeepEqual(s.Hash[:], hashBytes) {
		t.Error("Hash 写入失败")
	}
}

func TestGetFieldValueAndZero(t *testing.T) {
	type S struct {
		ID int64
	}
	s := S{}
	rv := reflect.ValueOf(&s).Elem()

	val, isZero := getFieldValueAndZero(rv, "ID")
	if !isZero {
		t.Error("空字段应判为 zero")
	}
	if val.(int64) != 0 {
		t.Errorf("期望 0, 得到 %v", val)
	}

	s.ID = 100
	val, isZero = getFieldValueAndZero(rv, "ID")
	if isZero {
		t.Error("非空字段不应判为 zero")
	}
	if val.(int64) != 100 {
		t.Errorf("期望 100, 得到 %v", val)
	}
}