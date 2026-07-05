/*
 * ext 包测试：slow SQL 检测 + trace 透传 + 零开销兼容
 */

package ext

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"gitee.com/gbatis/gbatis"
	"gitee.com/gbatis/gbatis/baseMapper"
	"gitee.com/gbatis/gbatis/driver/sqlite"
	"gitee.com/gbatis/gbatis/metadata"
)

type ObsUser struct {
	ID   uint   `gbatis:"field:id;primaryKey;autoIncrement"`
	Name string `gbatis:"field:name;size:50"`
}

func setupObsDB(t *testing.T) {
	t.Helper()
	db, err := gbatis.Open(sqlite.Open(":memory:"), &gbatis.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := db.AutoMigrate(&ObsUser{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	for i := 0; i < 5; i++ {
		db.Create(&ObsUser{Name: "user-" + string(rune('a'+i))})
	}
	baseMapper.Init(db)
}

// 测试 1：不传 Option → 零开销路径，与 baseMapper 行为一致
func TestObs_BackwardCompat_NoOptions(t *testing.T) {
	setupObsDB(t)
	q, _ := baseMapper.QueryWrapper[ObsUser]()
	list, db := SelectList[ObsUser](q)
	if db.Error != nil {
		t.Fatalf("query failed: %v", db.Error)
	}
	if len(list) != 5 {
		t.Fatalf("want 5 users, got %d", len(list))
	}
}

// 测试 2：慢 SQL 阈值 + 回调触发
func TestObs_SlowThreshold_Fires(t *testing.T) {
	setupObsDB(t)

	var calls atomic.Int32
	var captured QueryMetric

	q, _ := baseMapper.QueryWrapper[ObsUser]()
	_, db := SelectList[ObsUser](q,
		WithSlowThreshold(1*time.Microsecond), // 极小阈值，sqlite 内存查询也会触发
		WithSlowCallback(func(m QueryMetric) {
			calls.Add(1)
			captured = m
		}),
	)
	if db.Error != nil {
		t.Fatalf("query failed: %v", db.Error)
	}

	// 异步回调，等一下
	time.Sleep(50 * time.Millisecond)

	if calls.Load() == 0 {
		t.Fatalf("slow callback should fire")
	}
	if captured.Op != "SelectList" {
		t.Fatalf("want Op=SelectList, got %q", captured.Op)
	}
	if captured.Elapsed <= 0 {
		t.Fatalf("elapsed should be > 0, got %v", captured.Elapsed)
	}
	if captured.Rows != 5 {
		t.Fatalf("want Rows=5, got %d", captured.Rows)
	}
}

// 测试 3：阈值很大时不应触发
func TestObs_SlowThreshold_NotFires(t *testing.T) {
	setupObsDB(t)
	var calls atomic.Int32
	q, _ := baseMapper.QueryWrapper[ObsUser]()
	_, _ = SelectList[ObsUser](q,
		WithSlowThreshold(10*time.Second), // 阈值很大
		WithSlowCallback(func(m QueryMetric) { calls.Add(1) }),
	)
	time.Sleep(20 * time.Millisecond)
	if calls.Load() != 0 {
		t.Fatalf("slow callback should NOT fire, got %d calls", calls.Load())
	}
}

// 测试 4：TraceID 透传
func TestObs_TraceID(t *testing.T) {
	setupObsDB(t)
	var captured QueryMetric
	q, _ := baseMapper.QueryWrapper[ObsUser]()
	_, _ = SelectList[ObsUser](q,
		WithSlowThreshold(1*time.Microsecond),
		WithTrace("req-abc-123"),
		WithSlowCallback(func(m QueryMetric) { captured = m }),
	)
	time.Sleep(50 * time.Millisecond)
	if captured.TraceID != "req-abc-123" {
		t.Fatalf("want trace=req-abc-123, got %q", captured.TraceID)
	}
}

// 测试 5：context 透传 trace
func TestObs_ContextTrace(t *testing.T) {
	ctx := NewContext(context.Background(), "from-ctx-xyz")
	got := TraceFromContext(ctx)
	if got != "from-ctx-xyz" {
		t.Fatalf("want from-ctx-xyz, got %q", got)
	}
	if TraceFromContext(nil) != "" {
		t.Fatalf("nil ctx should return empty")
	}
	if TraceFromContext(context.Background()) != "" {
		t.Fatalf("empty ctx should return empty")
	}
}

// 测试 6：SelectOne / SelectById / SelectCount 等都支持观测
func TestObs_AllOps_SupportMetrics(t *testing.T) {
	setupObsDB(t)
	var captured QueryMetric
	opts := []OptionFunc{
		WithSlowThreshold(1 * time.Microsecond),
		WithSlowCallback(func(m QueryMetric) { captured = m }),
	}

	// SelectById
	_, _ = SelectById[ObsUser](1, opts...)
	time.Sleep(20 * time.Millisecond)
	if captured.Op != "SelectById" {
		t.Fatalf("SelectById: want Op=SelectById, got %q", captured.Op)
	}

	// SelectOne
	q, _ := baseMapper.QueryWrapper[ObsUser]()
	q.Eq("id", 1)
	_, _ = SelectOne[ObsUser](q, opts...)
	time.Sleep(20 * time.Millisecond)
	if captured.Op != "SelectOne" {
		t.Fatalf("SelectOne: want Op=SelectOne, got %q", captured.Op)
	}

	// SelectCount
	q2, _ := baseMapper.QueryWrapper[ObsUser]()
	_, _ = SelectCount[ObsUser](q2, opts...)
	time.Sleep(20 * time.Millisecond)
	if captured.Op != "SelectCount" {
		t.Fatalf("SelectCount: want Op=SelectCount, got %q", captured.Op)
	}

	// Insert
	dbInsert := Insert[ObsUser](&ObsUser{Name: "new"}, opts...)
	time.Sleep(20 * time.Millisecond)
	if captured.Op != "Insert" {
		t.Fatalf("Insert: want Op=Insert, got %q (rows=%d err=%v)", captured.Op, dbInsert.RowsAffected, dbInsert.Error)
	}

	// UpdateById
	u := &ObsUser{ID: 1, Name: "updated"}
	_ = UpdateById[ObsUser](u, opts...)
	time.Sleep(20 * time.Millisecond)
	if captured.Op != "UpdateById" {
		t.Fatalf("UpdateById: want Op=UpdateById, got %q", captured.Op)
	}

	// DeleteById
	_ = DeleteById[ObsUser](2, opts...)
	time.Sleep(20 * time.Millisecond)
	if captured.Op != "DeleteById" {
		t.Fatalf("DeleteById: want Op=DeleteById, got %q", captured.Op)
	}
}

// 测试 7：SelectPage 也支持
func TestObs_SelectPage_SupportMetrics(t *testing.T) {
	setupObsDB(t)
	var captured QueryMetric
	q, _ := baseMapper.QueryWrapper[ObsUser]()
	page := &metadata.Page[ObsUser]{Current: 1, Size: 10}
	_, _ = SelectPage[ObsUser](page, q,
		WithSlowThreshold(1*time.Microsecond),
		WithSlowCallback(func(m QueryMetric) { captured = m }),
	)
	time.Sleep(50 * time.Millisecond)
	if captured.Op != "SelectPage" {
		t.Fatalf("SelectPage: want Op=SelectPage, got %q", captured.Op)
	}
}

// 测试 8：回调 panic 不影响主流程
func TestObs_CallbackPanic_NoCrash(t *testing.T) {
	setupObsDB(t)
	q, _ := baseMapper.QueryWrapper[ObsUser]()
	_, db := SelectList[ObsUser](q,
		WithSlowThreshold(1*time.Microsecond),
		WithSlowCallback(func(m QueryMetric) {
			panic("callback panic test")
		}),
	)
	if db.Error != nil {
		t.Fatalf("query failed: %v", db.Error)
	}
	if len(db.Statement.Vars) == 0 && len(db.Statement.SQL.String()) == 0 {
		t.Logf("(SQL capture may be empty for sqlite in-memory)")
	}
	// 等待 panic recover 完成
	time.Sleep(50 * time.Millisecond)
}