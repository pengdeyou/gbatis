package sharding

import (
	"math/rand"
	"sync/atomic"

	"gitee.com/gbatis/gbatis"
)

type Policy interface {
	Resolve([]gbatis.ConnPool) gbatis.ConnPool
}

type PolicyFunc func([]gbatis.ConnPool) gbatis.ConnPool

func (f PolicyFunc) Resolve(connPools []gbatis.ConnPool) gbatis.ConnPool {
	return f(connPools)
}

type RandomPolicy struct {
}

func (RandomPolicy) Resolve(connPools []gbatis.ConnPool) gbatis.ConnPool {
	return connPools[rand.Intn(len(connPools))]
}

func RoundRobinPolicy() Policy {
	var i int
	return PolicyFunc(func(connPools []gbatis.ConnPool) gbatis.ConnPool {
		i = (i + 1) % len(connPools)
		return connPools[i]
	})
}

func StrictRoundRobinPolicy() Policy {
	var i int64
	return PolicyFunc(func(connPools []gbatis.ConnPool) gbatis.ConnPool {
		return connPools[int(atomic.AddInt64(&i, 1))%len(connPools)]
	})
}
