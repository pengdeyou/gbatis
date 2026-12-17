package gbatis

import (
	"os"
	"strconv"
)

// hostIdentity 返回用于推导节点 ID 的主机标识。
func hostIdentity() (string, error) {
	h, err := os.Hostname()
	if err != nil {
		return "", err
	}
	return h, nil
}

// processID 返回当前进程号。
func processID() int {
	return os.Getpid()
}

// nodeIDFromEnv 从环境变量读取节点 ID，未设置时返回默认值。
//
//	GBATIS_NODE_ID=3
func nodeIDFromEnv(def int64) int64 {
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
