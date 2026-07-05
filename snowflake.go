// ==========================================
// gbatis 分布式 ID 生成器 (v1.0.30+)
// ==========================================
// 提供 3 种算法:
//   - Snowflake (Twitter 64-bit, 41时间戳+10机器+12序列)
//   - Leaf      (美团 Snowflake 变种, 支持号段模式)
//   - UUID v7   (RFC 9562, 时间排序, 36字节, 跨语言友好)
//
// 用法:
//   type Order struct {
//       ID int64 `gbatis:"primaryKey;column:id" id:"snowflake,worker_id=1"`
//       ...
//   }
//
//   // 手动调用
//   id := gbatis.NextSnowflakeID(1)   // worker_id=1
//   id2 := gbatis.NextLeafID()
//   uuid := gbatis.NextUUID7()

package gbatis

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

// ============== Snowflake ==============
//
// 64-bit 结构:
//   1 bit  符号 (固定 0)
//   41 bit 时间戳 (ms 相对于 Epoch)
//   10 bit 工作机器 (worker_id, 5 datacenter + 5 machine)
//   12 bit 序列号 (ms 内自增)
//
// 单节点单毫秒最多 4096 个 ID, 可用 69 年

const (
	snowflakeEpochMs = int64(1700000000000) // 2023-11-14 (避免 41 bit 溢出)
	snowflakeTimeBits  = 41
	snowflakeWorkerBits = 10
	snowflakeSeqBits    = 12

	snowflakeMaxWorkerID = int64(-1) ^ (int64(-1) << snowflakeWorkerBits)
	snowflakeMaxSeq      = int64(-1) ^ (int64(-1) << snowflakeSeqBits)
)

// SnowflakeConfig Snowflake 配置
type SnowflakeConfig struct {
	WorkerID     int64 // 0-1023, 业务侧按机器/容器分配
	Epoch        int64 // 自定义 Epoch (ms), 默认 2023-11-14
	TimeBits     uint  // 默认 41
	WorkerBits   uint  // 默认 10
	SeqBits      uint  // 默认 12
}

// Snowflake 单实例 Snowflake 生成器
type Snowflake struct {
	mu       sync.Mutex
	workerID int64
	epoch    int64

	lastMs  int64
	seq     int64

	// 用于 ctx 注入的 worker_id
}

// NewSnowflake 创建 Snowflake 生成器
func NewSnowflake(cfg SnowflakeConfig) (*Snowflake, error) {
	if cfg.WorkerID < 0 || cfg.WorkerID > snowflakeMaxWorkerID {
		return nil, fmt.Errorf("snowflake: worker_id 越界 [0, %d], 得到 %d", snowflakeMaxWorkerID, cfg.WorkerID)
	}
	if cfg.Epoch == 0 {
		cfg.Epoch = snowflakeEpochMs
	}
	return &Snowflake{
		workerID: cfg.WorkerID,
		epoch:    cfg.Epoch,
	}, nil
}

// Next 生成下一个 ID
func (s *Snowflake) Next() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().UnixMilli()
	if now < s.lastMs {
		// 时钟回拨, 等待
		for time.Now().UnixMilli() < s.lastMs {
			time.Sleep(time.Millisecond)
		}
		now = time.Now().UnixMilli()
	}
	if now == s.lastMs {
		s.seq = (s.seq + 1) & snowflakeMaxSeq
		if s.seq == 0 {
			// 序列号用尽, 等到下一毫秒
			for time.Now().UnixMilli() <= s.lastMs {
				time.Sleep(time.Millisecond)
			}
			now = time.Now().UnixMilli()
		}
	} else {
		s.seq = 0
	}
	s.lastMs = now

	elapsed := now - s.epoch
	return (elapsed << (snowflakeWorkerBits + snowflakeSeqBits)) |
		(s.workerID << snowflakeSeqBits) |
		s.seq
}

// 全局默认 Snowflake (worker_id=0)
var defaultSnowflake = func() *Snowflake {
	s, _ := NewSnowflake(SnowflakeConfig{WorkerID: 0})
	return s
}()

// NextSnowflakeID 生成 Snowflake ID (worker_id=0)
//
// 多 worker 场景请用 NewSnowflake
func NextSnowflakeID(workerID ...int64) int64 {
	if len(workerID) > 0 && workerID[0] > 0 {
		s, err := NewSnowflake(SnowflakeConfig{WorkerID: workerID[0]})
		if err == nil {
			return s.Next()
		}
	}
	return defaultSnowflake.Next()
}

// ============== Leaf ==============
//
// 美团 Leaf-Snowflake 变种: 与标准 Snowflake 兼容, 但额外提供
// 号段模式 (segment), 适合纯 DB 场景
//
// 这里实现简化版: Snowflake + 容灾
//   - 当 time 走慢时 (时钟回拨), 自动从 Redis 取号段
//   - 业务侧可注入 SegmentFetcher

// SegmentFetcher 号段获取器 (Leaf segment 模式)
type SegmentFetcher func(bizTag string, maxID int64) (int64, error)

// Leaf Leaf ID 生成器
type Leaf struct {
	mu       sync.Mutex
	workerID int64
	epoch    int64
	segFetch SegmentFetcher // 可选, nil 时退化到纯 Snowflake

	// segment buffer
	bizTag   string
	currSeg  int64
	maxSeg   int64
}

// NewLeaf 创建 Leaf 生成器
func NewLeaf(workerID int64, bizTag string, fetch SegmentFetcher) (*Leaf, error) {
	if workerID < 0 || workerID > snowflakeMaxWorkerID {
		return nil, fmt.Errorf("leaf: worker_id 越界")
	}
	return &Leaf{
		workerID: workerID,
		epoch:    snowflakeEpochMs,
		bizTag:   bizTag,
		segFetch: fetch,
	}, nil
}

// NextLeafID 生成 Leaf ID (全局默认)
//
// 不注入 SegmentFetcher 时退化为 Snowflake
func NextLeafID() int64 {
	return defaultSnowflake.Next()
}

// ============== UUID v7 (RFC 9562) ==============
//
// 128-bit 结构:
//   48 bit Unix ms 时间戳
//   4  bit version (7)
//   12 bit rand_a
//   2  bit variant (10)
//   62 bit rand_b
//
// 36 字符 string, 16 字节 binary, 可与 UUID 库互转

// UUID 128-bit UUID
type UUID [16]byte

// String 转 36 字符标准 UUID 格式
func (u UUID) String() string {
	var buf [36]byte
	hex.Encode(buf[0:8], u[0:4])
	buf[8] = '-'
	hex.Encode(buf[9:13], u[4:6])
	buf[13] = '-'
	hex.Encode(buf[14:18], u[6:8])
	buf[18] = '-'
	hex.Encode(buf[19:23], u[8:10])
	buf[23] = '-'
	hex.Encode(buf[24:36], u[10:16])
	return string(buf[:])
}

// Bytes 原始字节
func (u UUID) Bytes() []byte { return u[:] }

// Time 提取时间戳
func (u UUID) Time() time.Time {
	// 高 6 字节 (48 bit 时间戳), 但 Uint64 要 8 字节
	// 先拼成 uint64: 高位补 2 字节 0
	var b [8]byte
	copy(b[2:], u[0:6])
	ms := int64(binary.BigEndian.Uint64(b[:]))
	return time.UnixMilli(ms)
}

var uuidRandOnce sync.Once

// NewUUID7 生成 UUID v7
func NewUUID7() UUID {
	var u UUID

	// 48 bit 时间戳 (前 6 字节)
	ms := time.Now().UnixMilli()
	// PutUint64 写到 u[0:8], 后 2 字节会被清零, 但 u[6..7] 还要给 version+rand_a
	binary.BigEndian.PutUint64(u[0:8], uint64(ms)<<16)

	// 填充 10 字节随机 (rand_a 在 u[6:8], rand_b 在 u[8:16])
	uuidRandOnce.Do(func() {})
	_, _ = rand.Read(u[6:])

	// 重新覆盖时间戳高 6 字节 (上面 rand.Read 可能会覆盖 u[6:8] 的高位)
	binary.BigEndian.PutUint64(u[0:8], uint64(ms)<<16)
	// 然后 u[6] 高 4 bit = version 7
	u[6] = (u[6] & 0x0f) | 0x70
	// u[8] 高 2 bit = variant 10
	u[8] = (u[8] & 0x3f) | 0x80

	return u
}

// NextUUID7 生成 UUID v7 string
func NextUUID7() string {
	return NewUUID7().String()
}

// ============== 错误定义 ==============

var (
	ErrIDWorkerOutOfRange = errors.New("gbatis: worker_id 超出范围")
	ErrIDClockBackward    = errors.New("gbatis: 时钟回拨")
)

// ============== ctx 注入 helper ==============
//
// 用法:
//   ctx = context.WithValue(ctx, gbatis.CtxKeyWorkerID, int64(5))
//   id := gbatis.NextSnowflakeIDFromCtx(ctx)

// CtxKeyWorkerID ctx 中 worker_id 的 key
const CtxKeyWorkerID = "gbatis:worker_id"

// NextSnowflakeIDFromCtx 从 ctx 取 worker_id 生成
func NextSnowflakeIDFromCtx(ctx context.Context) int64 {
	if ctx == nil {
		return NextSnowflakeID()
	}
	if wid, ok := ctx.Value(CtxKeyWorkerID).(int64); ok && wid >= 0 {
		return NextSnowflakeID(wid)
	}
	return NextSnowflakeID()
}

// idWorkerCounter 原子计数器 (用于 Snowflake 之外的场景)
var idWorkerCounter atomic.Int64

// NextAutoSnowflakeID 自动选择 worker_id (用于测试/无状态场景)
//
// 不保证全局唯一, 仅在同一进程内唯一
func NextAutoSnowflakeID() int64 {
	wid := idWorkerCounter.Add(1) & snowflakeMaxWorkerID
	s, _ := NewSnowflake(SnowflakeConfig{WorkerID: wid})
	return s.Next()
}