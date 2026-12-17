// Package idgen 提供分布式唯一 ID 生成器。
//
// 雪花算法（Snowflake）：1 位符号 + 41 位时间戳 + 10 位机器 ID + 12 位序列号，
// 单机可支撑每秒百万级 ID，多实例通过不同 nodeID 保证不重复。
package idgen

import (
	"fmt"
	"os"
	"strconv"
	"sync"
	"time"
)

// 雪花 ID 位分配（Twitter 原版，总 64 bit）：
//
//	1 bit  符号位（恒为 0，保证 ID 为正数）
//	41 bit 毫秒时间戳（相对 epoch）
//	10 bit 机器 ID（0~1023）
//	12 bit 序列号（同一毫秒内自增）
const (
	snowflakeEpoch        int64 = 1288834974657 // 2010-11-04T01:42:54.657Z（Twitter 原版）
	snowflakeNodeBits     uint8 = 10
	snowflakeSequenceBits uint8 = 12
	snowflakeMaxNodeID    int64 = -1 ^ (-1 << snowflakeNodeBits)
	snowflakeMaxSequence  int64 = -1 ^ (-1 << snowflakeSequenceBits)
)

// Snowflake 是分布式唯一 ID 生成器（雪花算法）。
//
// 线程安全，可在多实例部署中通过不同的 nodeID 保证不重复。
type Snowflake struct {
	mu sync.Mutex
	// epoch 起始时间戳（毫秒）
	epoch int64
	// nodeID 机器 ID（0~1023）
	nodeID int64
	// lastTimestamp 上一次生成的时间戳
	lastTimestamp int64
	// sequence 当前毫秒内的序列号
	sequence int64
	// now 可注入的时钟，便于测试
	now func() int64
}

// NewSnowflake 创建雪花 ID 生成器，nodeID 取值 0~1023。
func NewSnowflake(nodeID int64) *Snowflake {
	return NewSnowflakeWithEpoch(nodeID, snowflakeEpoch)
}

// NewSnowflakeWithEpoch 创建指定起始时间戳的雪花 ID 生成器。
func NewSnowflakeWithEpoch(nodeID int64, epoch int64) *Snowflake {
	if nodeID < 0 || nodeID > snowflakeMaxNodeID {
		// 越界时取低位，避免直接 panic 导致启动失败
		nodeID &= snowflakeMaxNodeID
	}
	return &Snowflake{
		epoch:         epoch,
		nodeID:        nodeID,
		lastTimestamp: -1,
		now:           func() int64 { return time.Now().UnixMilli() },
	}
}

// SetClock 注入时钟（测试用）。
func (s *Snowflake) SetClock(fn func() int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now = fn
}

// NextID 生成下一个雪花 ID。
func (s *Snowflake) NextID() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()

	ts := s.now()
	if ts < s.lastTimestamp {
		// 时钟回拨：等待追平，避免重复 ID
		ts = s.waitUntil(s.lastTimestamp)
	}
	if ts == s.lastTimestamp {
		s.sequence = (s.sequence + 1) & snowflakeMaxSequence
		if s.sequence == 0 {
			// 当前毫秒序列号耗尽，等待下一毫秒
			ts = s.waitUntil(s.lastTimestamp + 1)
		}
	} else {
		s.sequence = 0
	}
	s.lastTimestamp = ts

	return ((ts - s.epoch) << (snowflakeNodeBits + snowflakeSequenceBits)) |
		(s.nodeID << snowflakeSequenceBits) |
		s.sequence
}

// NextString 生成字符串形式的雪花 ID。
func (s *Snowflake) NextString() string {
	return fmt.Sprintf("%d", s.NextID())
}

// waitUntil 等待时间戳追上目标（毫秒粒度轮询）。
//
// 最多等待 5 毫秒：时钟被回拨或注入固定时钟时不做无限等待，
// 而是直接使用目标值，保证 ID 单调递增且不重复。
func (s *Snowflake) waitUntil(target int64) int64 {
	ts := s.now()
	deadline := time.Now().Add(5 * time.Millisecond)
	for ts < target && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
		ts = s.now()
	}
	if ts < target {
		return target
	}
	return ts
}

// ParseSnowflake 解析雪花 ID 中的时间戳与节点 ID。
func ParseSnowflake(id int64, epoch int64) (timestamp time.Time, nodeID int64) {
	ts := (id >> (snowflakeNodeBits + snowflakeSequenceBits)) + epoch
	node := (id >> snowflakeSequenceBits) & snowflakeMaxNodeID
	return time.UnixMilli(ts), node
}

// 默认雪花生成器（全局单例，nodeID 由进程启动时随机选取）。
var (
	defaultSnowflakeOnce sync.Once
	defaultSnowflake     *Snowflake
)

// DefaultSnowflake 返回默认的雪花 ID 生成器。
func DefaultSnowflake() *Snowflake {
	defaultSnowflakeOnce.Do(func() {
		defaultSnowflake = NewSnowflake(defaultNodeID())
	})
	return defaultSnowflake
}

// SetDefaultSnowflake 替换默认雪花 ID 生成器（多实例部署时按节点设置）。
func SetDefaultSnowflake(s *Snowflake) {
	defaultSnowflakeOnce.Do(func() {})
	defaultSnowflake = s
}

// defaultNodeID 依据主机名与进程号推导节点 ID，避免多实例冲突。
func defaultNodeID() int64 {
	host, err := hostIdentity()
	if err != nil {
		return 1
	}
	var h int64 = 0
	for _, c := range []byte(host) {
		h = h*31 + int64(c)
	}
	if h < 0 {
		h = -h
	}
	return (h + int64(processID())) & snowflakeMaxNodeID
}

// hostIdentity 返回用于推导节点 ID 的主机标识。
func hostIdentity() (string, error) {
	return os.Hostname()
}

// processID 返回当前进程号。
func processID() int {
	return os.Getpid()
}

// NodeIDFromEnv 从环境变量读取节点 ID，未设置时返回默认值。
//
//	GBATIS_NODE_ID=3
func NodeIDFromEnv(def int64) int64 {
	v := os.Getenv("GBATIS_NODE_ID")
	if v == "" {
		return def
	}
	id, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return def
	}
	return id
}
