package gbatis

import (
	"context"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

// SnowUser 演示雪花 ID 主键（长整型）。
type SnowUser struct {
	ID        int64  `gbatis:"column:id;primaryKey;snowflake"`
	Name      string `gbatis:"column:name;size:100"`
	CreatedAt int64  `gbatis:"column:created_at"`
}

func TestSnowflake_Uniqueness(t *testing.T) {
	s := NewSnowflake(1)
	seen := map[int64]bool{}
	for i := 0; i < 10000; i++ {
		id := s.NextID()
		if id <= 0 {
			t.Fatalf("雪花 ID 应为正数: %d", id)
		}
		if seen[id] {
			t.Fatalf("雪花 ID 重复: %d", id)
		}
		seen[id] = true
	}
}

func TestSnowflake_Concurrency(t *testing.T) {
	s := NewSnowflake(2)
	var wg sync.WaitGroup
	var mu sync.Mutex
	seen := map[int64]bool{}
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 500; j++ {
				id := s.NextID()
				mu.Lock()
				if seen[id] {
					t.Errorf("并发下 ID 重复: %d", id)
				}
				seen[id] = true
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if len(seen) != 4000 {
		t.Errorf("生成数量错误: %d", len(seen))
	}
}

func TestSnowflake_DifferentNodes(t *testing.T) {
	s1 := NewSnowflake(1)
	s2 := NewSnowflake(2)
	id1 := s1.NextID()
	id2 := s2.NextID()
	if id1 == id2 {
		t.Error("不同节点的 ID 不应相同")
	}
	_, node1 := ParseSnowflake(id1, snowflakeEpoch)
	_, node2 := ParseSnowflake(id2, snowflakeEpoch)
	if node1 != 1 || node2 != 2 {
		t.Errorf("节点 ID 解析错误: %d, %d", node1, node2)
	}
}

func TestSnowflake_Parse(t *testing.T) {
	s := NewSnowflake(5)
	id := s.NextID()
	ts, node := ParseSnowflake(id, snowflakeEpoch)
	if node != 5 {
		t.Errorf("节点 ID 错误: %d", node)
	}
	if ts.UnixMilli() <= 0 {
		t.Errorf("时间戳解析错误: %v", ts)
	}
}

func TestSnowflake_EntityPrimaryKey(t *testing.T) {
	ctx := context.Background()
	e, err := Open("sqlite", "file:snow?mode=memory&cache=shared", WithDialect(SQLiteDialect{}))
	if err != nil {
		t.Fatalf("打开引擎失败: %v", err)
	}
	defer e.Close()
	if err := NewMigrator(e).CreateTable(ctx, &SnowUser{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}

	u := &SnowUser{Name: "a"}
	if _, err := Insert(ctx, e, SQLiteDialect{}, u); err != nil {
		t.Fatalf("插入失败: %v", err)
	}
	if u.ID == 0 {
		t.Fatal("雪花主键未自动生成")
	}
	// 主键应已落库
	got, ok, err := Get[SnowUser](ctx, e, SQLiteDialect{}, u.ID)
	if err != nil || !ok {
		t.Fatalf("查询失败: ok=%v err=%v", ok, err)
	}
	if got.Name != "a" {
		t.Errorf("查询结果错误: %+v", got)
	}
}

func TestSnowflake_ClockInjection(t *testing.T) {
	s := NewSnowflake(1)
	base := int64(1700000000000)
	s.SetClock(func() int64 { return base })
	id1 := s.NextID()
	s.SetClock(func() int64 { return base })
	id2 := s.NextID()
	if id1 == id2 {
		t.Error("同一毫秒内序列号应递增")
	}
	if id2 <= id1 {
		t.Errorf("序列号未递增: %d, %d", id1, id2)
	}
	// 时间回拨不应产生重复
	s.SetClock(func() int64 { return base - 1000 })
	id3 := s.NextID()
	if id3 == id1 || id3 == id2 {
		t.Error("时钟回拨产生了重复 ID")
	}
}

func TestSnowflake_DefaultNodeID(t *testing.T) {
	if DefaultSnowflake() == nil {
		t.Fatal("默认生成器不应为 nil")
	}
	id := DefaultSnowflake().NextID()
	if id <= 0 {
		t.Errorf("默认生成器 ID 错误: %d", id)
	}
}

func TestNodeIDFromEnv(t *testing.T) {
	t.Setenv("GBATIS_NODE_ID", "77")
	if got := nodeIDFromEnv(1); got != 77 {
		t.Errorf("环境变量节点 ID 错误: %d", got)
	}
	t.Setenv("GBATIS_NODE_ID", "abc")
	if got := nodeIDFromEnv(3); got != 3 {
		t.Errorf("非法环境变量应回退默认值: %d", got)
	}
}

func TestSnowflake_TimeProgression(t *testing.T) {
	s := NewSnowflake(1)
	now := time.Now()
	s.SetClock(func() int64 { return now.UnixMilli() })
	first := s.NextID()
	now = now.Add(time.Second)
	second := s.NextID()
	if second <= first {
		t.Errorf("时间推进后 ID 应增大: %d, %d", first, second)
	}
}
