package sharding

import (
	"math/rand"
	"sync/atomic"

	"gitee.com/gobatis/gobatis"
)

type Policy interface {
	Resolve([]gobatis.ConnPool) gobatis.ConnPool
}

type PolicyFunc func([]gobatis.ConnPool) gobatis.ConnPool

func (f PolicyFunc) Resolve(connPools []gobatis.ConnPool) gobatis.ConnPool {
	return f(connPools)
}

type RandomPolicy struct {
}

func (RandomPolicy) Resolve(connPools []gobatis.ConnPool) gobatis.ConnPool {
	return connPools[rand.Intn(len(connPools))]
}

func RoundRobinPolicy() Policy {
	var i int
	return PolicyFunc(func(connPools []gobatis.ConnPool) gobatis.ConnPool {
		i = (i + 1) % len(connPools)
		return connPools[i]
	})
}

func StrictRoundRobinPolicy() Policy {
	var i int64
	return PolicyFunc(func(connPools []gobatis.ConnPool) gobatis.ConnPool {
		return connPools[int(atomic.AddInt64(&i, 1))%len(connPools)]
	})
}
