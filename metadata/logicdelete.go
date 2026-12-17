package metadata

import (
	"strconv"
	"sync"
	"time"
)

// LogicDeleteConfig 逻辑删除全局配置（对齐 MyBatis-Plus 的 logic-delete-* 配置项）。
//
//	// 全局指定逻辑删除字段与取值
//	gbatis.SetLogicDeleteConfig(gbatis.LogicDeleteConfig{
//	    Field:         "deleted",
//	    DeleteValue:   1,
//	    NotDeleteValue: 0,
//	})
//
// 实体级可用 tag 覆盖：
//
//	Deleted int `gbatis:"column:deleted;softDelete;deleteValue:2;notDeleteValue:0"`
type LogicDeleteConfig struct {
	// Field 逻辑删除字段的**列名**（全局指定后，实体中该列自动视为软删除字段）。
	Field string
	// DeleteValue 已删除的值，默认 1。
	DeleteValue any
	// NotDeleteValue 未删除的值，默认 0。
	NotDeleteValue any
	// Timestamp 为 true 时删除时写入当前时间戳（而不是 DeleteValue）。
	Timestamp bool
	// TimestampUnit 时间戳单位：s（秒）或 ms（毫秒），默认 ms。
	TimestampUnit string
}

// logicDeleteCfg 是全局逻辑删除配置。
var (
	logicDeleteCfg   LogicDeleteConfig
	logicDeleteMutex sync.RWMutex
	// autoLogicDelete 控制删除操作是否自动转为逻辑删除。
	autoLogicDelete = true
)

// SetLogicDeleteConfig 设置全局逻辑删除配置。
func SetLogicDeleteConfig(cfg LogicDeleteConfig) {
	logicDeleteMutex.Lock()
	defer logicDeleteMutex.Unlock()
	logicDeleteCfg = cfg
}

// GetLogicDeleteConfig 返回全局逻辑删除配置。
func GetLogicDeleteConfig() LogicDeleteConfig {
	logicDeleteMutex.RLock()
	defer logicDeleteMutex.RUnlock()
	return logicDeleteCfg
}

// SetAutoLogicDelete 设置是否自动把删除操作转为逻辑删除（默认开启）。
//
// 开启后，实体含软删除字段时 DeleteBy / DeleteWhere 会转成 UPDATE。
func SetAutoLogicDelete(enabled bool) {
	logicDeleteMutex.Lock()
	defer logicDeleteMutex.Unlock()
	autoLogicDelete = enabled
}

// AutoLogicDeleteEnabled 返回是否自动逻辑删除。
func AutoLogicDeleteEnabled() bool {
	logicDeleteMutex.RLock()
	defer logicDeleteMutex.RUnlock()
	return autoLogicDelete
}

// resolveLogicDelete 解析字段的逻辑删除配置。
//
// 返回值：是否为软删除字段、删除值、未删除值。
func resolveLogicDelete(f *FieldMeta, opts map[string]string) (bool, any, any) {
	global := GetLogicDeleteConfig()

	deleteValue := global.DeleteValue
	if deleteValue == nil {
		deleteValue = 1
	}
	notDeleteValue := global.NotDeleteValue
	if notDeleteValue == nil {
		notDeleteValue = 0
	}

	// 实体级覆盖
	if v, ok := opts["deleteValue"]; ok {
		deleteValue = parseLogicValue(v)
	}
	if v, ok := opts["notDeleteValue"]; ok {
		notDeleteValue = parseLogicValue(v)
	}

	// 实体自身已标记软删除（tag 写了 softDelete）
	if f.SoftDelete {
		return true, deleteValue, notDeleteValue
	}
	// 全局按列名指定：实体中该列自动视为软删除字段
	if global.Field != "" && f.Column == global.Field {
		return true, deleteValue, notDeleteValue
	}
	return false, deleteValue, notDeleteValue
}

// parseLogicValue 解析逻辑删除值（支持数字、布尔、字符串）。
func parseLogicValue(s string) any {
	if v, err := strconv.ParseInt(s, 10, 64); err == nil {
		return v
	}
	if v, err := strconv.ParseBool(s); err == nil {
		return v
	}
	return s
}

// LogicDeleteTimestamp 返回删除时的时间戳值（按全局配置的单位）。
func LogicDeleteTimestamp() int64 {
	cfg := GetLogicDeleteConfig()
	if cfg.TimestampUnit == "s" {
		return time.Now().Unix()
	}
	return time.Now().UnixMilli()
}
