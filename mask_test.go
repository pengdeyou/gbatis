/*
 * gbatis 数据脱敏单元测试
 */

package gbatis

import "testing"

// TestMaskPhone
func TestMaskPhone(t *testing.T) {
	cases := []struct{ in, want string }{
		{"13812345678", "138****5678"},
		{"1381234", "138****1234"},    // 7 位: 4 个 *
		{"", ""},
		{"1234567", "123****4567"},     // 7 位中间 4 个 * 加后 4 位
	}
	for _, c := range cases {
		got := MaskPhone(c.in)
		if got != c.want {
			t.Errorf("MaskPhone(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestMaskEmail
func TestMaskEmail(t *testing.T) {
	cases := []struct{ in, want string }{
		{"alice@gmail.com", "a****@gmail.com"},
		{"ab@gmail.com", "a*@gmail.com"},
		{"a@gmail.com", "a@gmail.com"},    // 太短不处理
		{"test@x.io", "t***@x.io"},
	}
	for _, c := range cases {
		got := MaskEmail(c.in)
		if got != c.want {
			t.Errorf("MaskEmail(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestMaskIDCard
func TestMaskIDCard(t *testing.T) {
	cases := []struct{ in, want string }{
		{"110101199001011234", "1101**********1234"},
		{"110101199001011234567", "1101*************4567"},
		{"12345678", "12345678"},      // len=8, 中间 0 个 * → 等于原值
		{"123456789", "1234*6789"},     // 9 位中间 1 个 *
		{"abc", "***"},
	}
	for _, c := range cases {
		got := MaskIDCard(c.in)
		if got != c.want {
			t.Errorf("MaskIDCard(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestMaskName
func TestMaskName(t *testing.T) {
	cases := []struct{ in, want string }{
		{"张三丰", "张*丰"},    // 3 字
		{"张三", "张*"},      // 2 字
		{"张", "张"},        // 1 字
		{"欧阳明月", "欧**月"},  // 4 字
		{"Tom", "T*m"},
		{"", ""},
	}
	for _, c := range cases {
		got := MaskName(c.in)
		if got != c.want {
			t.Errorf("MaskName(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestMaskBankCard
func TestMaskBankCard(t *testing.T) {
	cases := []struct{ in, want string }{
		{"6222600000123456789", "622260*********6789"},
		{"1234567890", "1234567890"},    // len=10, 0 个 *
		{"12345678901", "123456*8901"},  // len=11, 1 个 *
		{"123456789012", "123456**9012"}, // len=12, 2 个 *
		{"abc", "***"},
	}
	for _, c := range cases {
		got := MaskBankCard(c.in)
		if got != c.want {
			t.Errorf("MaskBankCard(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestMaskAddress
func TestMaskAddress(t *testing.T) {
	cases := []struct{ in, want string }{
		{"北京市朝阳区xxx街道100号", "北京市朝阳区***"},
		{"上海市", "上海市"},
		{"短", "短"},
	}
	for _, c := range cases {
		got := MaskAddress(c.in)
		if got != c.want {
			t.Errorf("MaskAddress(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestMaskLicensePlate
func TestMaskLicensePlate(t *testing.T) {
	cases := []struct{ in, want string }{
		{"京A12345", "京A****5"},          // 7 字符, 4 个 *
		{"AB12345", "AB****5"},            // 7 字符, 4 个 *
		{"AB12", "AB*2"},                  // 4 字符, 1 个 *
		{"AB1", "***"},                    // 3 字符以下全 *
		{"A1", "**"},
	}
	for _, c := range cases {
		got := MaskLicensePlate(c.in)
		if got != c.want {
			t.Errorf("MaskLicensePlate(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestMaskIPv4
func TestMaskIPv4(t *testing.T) {
	cases := []struct{ in, want string }{
		{"192.168.1.100", "192.168.*.*"},
		{"10.0.0.1", "10.0.*.*"},
		{"invalid", "invalid"},
	}
	for _, c := range cases {
		got := MaskIPv4(c.in)
		if got != c.want {
			t.Errorf("MaskIPv4(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestMaskFixedPhone
func TestMaskFixedPhone(t *testing.T) {
	cases := []struct{ in, want string }{
		{"010-12345678", "010-****5678"},
		{"123456789", "1234*6789"},
		{"1234567890", "1234**7890"},
		{"abc", "***"},
	}
	for _, c := range cases {
		got := MaskFixedPhone(c.in)
		if got != c.want {
			t.Errorf("MaskFixedPhone(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestMaskPassword
func TestMaskPassword(t *testing.T) {
	if MaskPassword("any") != "******" {
		t.Errorf("password 应总是 ******")
	}
	if MaskPassword("") != "******" {
		t.Errorf("空 password 也应 ******")
	}
}

// TestParseMaskTag
func TestParseMaskTag(t *testing.T) {
	cases := []struct{ tag, want string }{
		{"mask:phone", "phone"},
		{"column:phone;mask:email", "email"},
		{"column:phone,mask:bankcard", "bankcard"},
		{"column:phone", ""},
		{"", ""},
	}
	for _, c := range cases {
		got := parseMaskTag(c.tag)
		if got != c.want {
			t.Errorf("parseMaskTag(%q) = %q, want %q", c.tag, got, c.want)
		}
	}
}

// TestMasker_ApplyStruct 用 tag 自动脱敏
func TestMasker_ApplyStruct(t *testing.T) {
	type User struct {
		Name     string `gbatis:"field:name;mask:name"`
		Phone    string `gbatis:"field:phone;mask:phone"`
		Email    string `gbatis:"field:email;mask:email"`
		NoMask   string `gbatis:"field:no_mask"`   // 不脱敏
		Age      int    `gbatis:"field:age"`        // 非 string 跳过
		Password string `gbatis:"field:password;mask:password"`
	}
	u := User{
		Name:     "张三丰",
		Phone:    "13812345678",
		Email:    "alice@gmail.com",
		NoMask:   "原文",
		Age:      18,
		Password: "secret123",
	}
	NewMasker().ApplyStruct(&u)
	if u.Name != "张*丰" {
		t.Errorf("Name 应为 '张*丰', got %q", u.Name)
	}
	if u.Phone != "138****5678" {
		t.Errorf("Phone 应为 '138****5678', got %q", u.Phone)
	}
	if u.Email != "a****@gmail.com" {
		t.Errorf("Email 应为 'a****@gmail.com', got %q", u.Email)
	}
	if u.NoMask != "原文" {
		t.Errorf("NoMask 应保持原文, got %q", u.NoMask)
	}
	if u.Age != 18 {
		t.Errorf("Age 应保持, got %d", u.Age)
	}
	if u.Password != "******" {
		t.Errorf("Password 应为 '******', got %q", u.Password)
	}
}

// TestMasker_ApplyStruct_Nested 嵌套 struct 自动脱敏
func TestMasker_ApplyStruct_Nested(t *testing.T) {
	type Address struct {
		Detail string `gbatis:"field:detail;mask:address"`
	}
	type User struct {
		Name    string  `gbatis:"field:name;mask:name"`
		Address Address `gbatis:"embedded"`
	}
	u := User{
		Name:    "李四",
		Address: Address{Detail: "北京市朝阳区xxx"},
	}
	NewMasker().ApplyStruct(&u)
	if u.Name != "李*" {
		t.Errorf("Name 应为 '李*', got %q", u.Name)
	}
	if u.Address.Detail != "北京市朝阳区***" {
		t.Errorf("Address.Detail 应为 '北京市朝阳区***', got %q", u.Address.Detail)
	}
}

// TestMasker_CustomRule 自定义规则
func TestMasker_CustomRule(t *testing.T) {
	m := NewMasker()
	m.Register("token", func(s string) string {
		if len(s) <= 6 {
			return s
		}
		return s[:6] + "..."
	})
	got := m.Apply("abcdefghijklmnop", "token")
	if got != "abcdef..." {
		t.Errorf("custom rule 应为 'abcdef...', got %q", got)
	}
	// 未知规则保持原值
	if m.Apply("foo", "nonexistent") != "foo" {
		t.Errorf("未知规则应保持原值")
	}
}

// TestMaskByTag 全局便捷方法
func TestMaskByTag(t *testing.T) {
	type Secret struct {
		Phone string `gbatis:"mask:phone"`
	}
	s := Secret{Phone: "13812345678"}
	MaskByTag(&s)
	if s.Phone != "138****5678" {
		t.Errorf("全局 MaskByTag 失败, got %q", s.Phone)
	}
}

// TestRegisterMaskRule
func TestRegisterMaskRule(t *testing.T) {
	RegisterMaskRule("custom_test", func(s string) string {
		return "CUSTOM:" + s
	})
	type Test struct {
		Field string `gbatis:"mask:custom_test"`
	}
	x := Test{Field: "value"}
	MaskByTag(&x)
	if x.Field != "CUSTOM:value" {
		t.Errorf("RegisterMaskRule 失败, got %q", x.Field)
	}
}