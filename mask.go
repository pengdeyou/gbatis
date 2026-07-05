// ==========================================
// gbatis 数据脱敏 (Data Masking) v1.0.29+
// ==========================================
// 把敏感字段在"展示"时做脱敏处理, 数据库里仍是原文
//
// 内置规则 (10 种):
//   MaskPhone     手机号
//   MaskEmail     邮箱
//   MaskIDCard    身份证
//   MaskName      中文姓名
//   MaskBankCard  银行卡号
//   MaskAddress   地址
//   MaskLicensePlate 车牌
//   MaskIPv4      IP 地址
//   MaskFixedPhone  固定电话
//   MaskPassword  密码 (全打 *)
//
// 使用方式 1: 手动调用 (精细控制)
//   user, _ := baseMapper.SelectById[entity.User](id)
//   gbatis.MaskUser(user)  // 内置规则
//
// 使用方式 2: 反射自动处理 (tag 驱动)
//   user, _ := baseMapper.SelectById[entity.User](id)
//   gbatis.MaskByTag(user)  // 根据 user struct 的 gbatis:"mask:phone" tag
//
// 使用方式 3: 自定义规则
//   masker := gbatis.NewMasker()
//   masker.Register("idcard", gbatis.MaskIDCard)
//   masker.Apply(user, "idcard")  // 手动指定字段 + 规则
//
// 设计原则:
//   - 脱敏只影响"展示", 不动数据库
//   - 不在 SQL 阶段处理, 性能更好 (SQL 不变)
//   - 反射处理, 自动支持嵌套 struct
//   - ctx 控制: 管理员角色 ctx 中加 unmask=true 可看原文

package gbatis

import (
	"reflect"
	"strings"
	"sync"
)

// MaskRule 脱敏函数签名: 输入原值, 输出脱敏值
type MaskRule func(value string) string

// 内置 10 种规则 (纯函数, 不依赖任何全局状态)
var (
	// MaskPhone 手机号: 13812345678 → 138****5678
	MaskPhone MaskRule = func(s string) string {
		if len(s) < 7 {
			return strings.Repeat("*", len(s))
		}
		return s[:3] + strings.Repeat("*", 4) + s[len(s)-4:]
	}

	// MaskEmail 邮箱: alice@gmail.com → a***@gmail.com
	MaskEmail MaskRule = func(s string) string {
		at := strings.Index(s, "@")
		if at <= 1 {
			return s
		}
		if at == 1 {
			return s[:1] + "***" + s[at:]
		}
		return s[:1] + strings.Repeat("*", at-1) + s[at:]
	}

	// MaskIDCard 身份证: 110101199001011234 → 1101**********1234
	MaskIDCard MaskRule = func(s string) string {
		if len(s) < 8 {
			return strings.Repeat("*", len(s))
		}
		return s[:4] + strings.Repeat("*", len(s)-8) + s[len(s)-4:]
	}

	// MaskName 中文姓名: 张三丰 → 张*丰 (保留首末字)
	MaskName MaskRule = func(s string) string {
		runes := []rune(s)
		if len(runes) <= 1 {
			return s
		}
		if len(runes) == 2 {
			return string(runes[:1]) + "*"
		}
		// 3 字及以上: 保留首末
		return string(runes[:1]) + strings.Repeat("*", len(runes)-2) + string(runes[len(runes)-1:])
	}

	// MaskBankCard 银行卡: 6222600000123456789 → 622260*********6789
	MaskBankCard MaskRule = func(s string) string {
		if len(s) < 10 {
			return strings.Repeat("*", len(s))
		}
		return s[:6] + strings.Repeat("*", len(s)-10) + s[len(s)-4:]
	}

	// MaskAddress 地址: 北京市朝阳区xxx街道100号 → 北京市朝阳区***
	MaskAddress MaskRule = func(s string) string {
		// 保留前 6 个字符 (区级), 后面全 *
		runes := []rune(s)
		if len(runes) <= 6 {
			return s
		}
		return string(runes[:6]) + "***"
	}

	// MaskLicensePlate 车牌: 京A12345 → 京A******5
	// 保留前 2 个字符 (省份+字母), 后 1 位
	MaskLicensePlate MaskRule = func(s string) string {
		runes := []rune(s)
		if len(runes) <= 3 {
			return strings.Repeat("*", len(s))
		}
		// 保留前 2 个字符 + 后 1 个字符
		return string(runes[:2]) + strings.Repeat("*", len(runes)-3) + string(runes[len(runes)-1:])
	}

	// MaskIPv4 IP 地址: 192.168.1.100 → 192.168.*.*
	MaskIPv4 MaskRule = func(s string) string {
		parts := strings.Split(s, ".")
		if len(parts) != 4 {
			return s
		}
		return parts[0] + "." + parts[1] + ".*.*"
	}

	// MaskFixedPhone 固定电话: 010-12345678 → 010-****5678
	MaskFixedPhone MaskRule = func(s string) string {
		if len(s) < 8 {
			return strings.Repeat("*", len(s))
		}
		return s[:4] + strings.Repeat("*", len(s)-8) + s[len(s)-4:]
	}

	// MaskPassword 密码: 不论多少位, 全部 6 个 *
	MaskPassword MaskRule = func(s string) string {
		return "******"
	}
)

// 内置规则名 → 规则函数
var builtinRules = map[string]MaskRule{
	"phone":         MaskPhone,
	"email":         MaskEmail,
	"idcard":        MaskIDCard,
	"name":          MaskName,
	"bankcard":      MaskBankCard,
	"address":       MaskAddress,
	"licenseplate":  MaskLicensePlate,
	"ipv4":          MaskIPv4,
	"fixedphone":    MaskFixedPhone,
	"password":      MaskPassword,
	"手机号":          MaskPhone,
	"邮箱":            MaskEmail,
	"身份证":           MaskIDCard,
	"姓名":            MaskName,
	"银行卡":           MaskBankCard,
	"地址":            MaskAddress,
	"车牌":            MaskLicensePlate,
	"IP":            MaskIPv4,
	"固定电话":          MaskFixedPhone,
	"密码":            MaskPassword,
}

// Masker 脱敏器 (线程安全)
type Masker struct {
	mu     sync.RWMutex
	rules  map[string]MaskRule
}

// NewMasker 构造脱敏器 (预注册内置规则)
func NewMasker() *Masker {
	m := &Masker{
		rules: make(map[string]MaskRule, len(builtinRules)),
	}
	for k, v := range builtinRules {
		m.rules[k] = v
	}
	return m
}

// Register 注册自定义规则
//
// 例: masker.Register("token", func(s string) string { return s[:6] + "..." })
func (m *Masker) Register(name string, rule MaskRule) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rules[name] = rule
}

// Apply 对单个值应用指定规则
func (m *Masker) Apply(value, ruleName string) string {
	m.mu.RLock()
	rule, ok := m.rules[ruleName]
	m.mu.RUnlock()
	if !ok {
		return value // 未知规则, 保持原值
	}
	return rule(value)
}

// ApplyStruct 对 struct 自动应用 (按 gbatis:"mask:phone" tag)
//
// 递归处理嵌套 struct, 跳过非 string 字段
func (m *Masker) ApplyStruct(obj interface{}) {
	if obj == nil {
		return
	}
	v := reflect.ValueOf(obj)
	if v.Kind() == reflect.Ptr {
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return
	}
	m.applyStructValue(v)
}

func (m *Masker) applyStructValue(v reflect.Value) {
	t := v.Type()
	for i := 0; i < v.NumField(); i++ {
		field := v.Field(i)
		if !field.CanSet() || !field.CanInterface() {
			continue
		}

		// 1. 检查字段 tag
		tag := t.Field(i).Tag.Get("gbatis")
		maskName := parseMaskTag(tag)
		if maskName == "" {
			// 2. 没有 mask tag, 递归处理嵌套 struct / slice
			switch field.Kind() {
			case reflect.Struct:
				m.applyStructValue(field)
			case reflect.Ptr:
				if !field.IsNil() && field.Elem().Kind() == reflect.Struct {
					m.applyStructValue(field.Elem())
				}
			case reflect.Slice:
				for j := 0; j < field.Len(); j++ {
					elem := field.Index(j)
					if elem.Kind() == reflect.Ptr {
						elem = elem.Elem()
					}
					if elem.Kind() == reflect.Struct {
						m.applyStructValue(elem)
					}
				}
			}
			continue
		}

		// 3. 应用脱敏
		switch field.Kind() {
		case reflect.String:
			old := field.String()
			field.SetString(m.Apply(old, maskName))
		}
	}
}

// parseMaskTag 从 gbatis tag 中提取 mask 规则名
//
// 支持格式: gbatis:"mask:phone,column:phone"
//          gbatis:"column:phone;mask:email"
//          gbatis:"mask:phone"
func parseMaskTag(tag string) string {
	if tag == "" {
		return ""
	}
	// 拆 ';'
	parts := strings.Split(tag, ";")
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if strings.HasPrefix(p, "mask:") {
			return strings.TrimPrefix(p, "mask:")
		}
	}
	// 兼容 ',' 风格
	parts = strings.Split(tag, ",")
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if strings.HasPrefix(p, "mask:") {
			return strings.TrimPrefix(p, "mask:")
		}
	}
	return ""
}

// ============== 全局便捷方法 ==============

var globalMasker = NewMasker()

// MaskByTag 用全局 masker 处理 struct
//
// 用法:
//   user, _ := baseMapper.SelectById[entity.User](id)
//   gbatis.MaskByTag(user)  // 自动按 gbatis:"mask:phone" tag 脱敏
func MaskByTag(obj interface{}) {
	globalMasker.ApplyStruct(obj)
}

// RegisterMaskRule 注册全局自定义脱敏规则
func RegisterMaskRule(name string, rule MaskRule) {
	globalMasker.Register(name, rule)
}