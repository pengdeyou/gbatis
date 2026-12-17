// Package typehandler 提供内置的类型转换器实现。
//
// 转换器通过字段上的 `typeHandler:xxx` 标签启用，写入与读取双向生效：
//
//	type User struct {
//	    Attrs UserAttrs `gbatis:"column:attrs;typeHandler:json"`
//	    Token string    `gbatis:"column:token;typeHandler:aes"`
//	}
package typehandler

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strings"

	"gitee.com/gbatis/gbatis/v2/internal"
	"gitee.com/gbatis/gbatis/v2/metadata"
)

// JSONHandler 把结构体/切片/映射与 JSON 字符串互转。
type JSONHandler struct{}

var jsonType = reflect.TypeOf(json.RawMessage{})

// ToDB 序列化为 JSON 字符串。
//
// 字符串与字节切片视为已就绪的 JSON，原样存储（避免二次编码）；
// 其余类型（结构体、切片、映射）序列化为 JSON。
func (h *JSONHandler) ToDB(src any) (any, error) {
	if src == nil {
		return nil, nil
	}
	switch v := src.(type) {
	case string:
		return v, nil
	case []byte:
		return string(v), nil
	}
	b, err := json.Marshal(src)
	if err != nil {
		return nil, fmt.Errorf("JSON 序列化失败: %w", err)
	}
	return string(b), nil
}

// FromDB 反序列化并写入目标字段。
func (h *JSONHandler) FromDB(src any, dest reflect.Value) error {
	if src == nil {
		dest.Set(reflect.Zero(dest.Type()))
		return nil
	}
	var data []byte
	switch v := src.(type) {
	case []byte:
		data = v
	case string:
		data = []byte(v)
	default:
		return fmt.Errorf("JSON 反序列化失败: 不支持的源类型 %T", src)
	}
	if dest.Type() == jsonType {
		dest.Set(reflect.ValueOf(json.RawMessage(data)))
		return nil
	}
	// 目标为字符串：原样保留 JSON 文本（不反序列化进字符串）
	if dest.Kind() == reflect.String {
		dest.SetString(string(data))
		return nil
	}
	ptr := reflect.New(dest.Type())
	if err := json.Unmarshal(data, ptr.Interface()); err != nil {
		return fmt.Errorf("JSON 反序列化失败: %w", err)
	}
	dest.Set(ptr.Elem())
	return nil
}

// Base64Handler 把字节与 Base64 字符串互转。
type Base64Handler struct{}

// ToDB 编码为 Base64 字符串。
func (h *Base64Handler) ToDB(src any) (any, error) {
	if src == nil {
		return nil, nil
	}
	switch v := src.(type) {
	case []byte:
		return base64.StdEncoding.EncodeToString(v), nil
	case string:
		return base64.StdEncoding.EncodeToString([]byte(v)), nil
	default:
		return nil, fmt.Errorf("Base64 编码失败: 不支持的类型 %T", src)
	}
}

// FromDB 解码 Base64。
func (h *Base64Handler) FromDB(src any, dest reflect.Value) error {
	if src == nil {
		dest.Set(reflect.Zero(dest.Type()))
		return nil
	}
	var s string
	switch v := src.(type) {
	case []byte:
		s = string(v)
	case string:
		s = v
	default:
		return fmt.Errorf("Base64 解码失败: 不支持的源类型 %T", src)
	}
	decoded, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return fmt.Errorf("Base64 解码失败: %w", err)
	}
	switch dest.Kind() {
	case reflect.Slice:
		if dest.Type().Elem().Kind() == reflect.Uint8 {
			dest.SetBytes(decoded)
			return nil
		}
	case reflect.String:
		dest.SetString(string(decoded))
		return nil
	}
	return fmt.Errorf("Base64 解码失败: 不支持的目标类型 %s", dest.Type())
}

// AESHandler 用 AES-GCM 做字段级加密。
//
// 密钥由 Passphrase 派生（SHA-256），密文格式为 base64(nonce || ciphertext)。
type AESHandler struct {
	// Passphrase 加密口令。
	Passphrase string
}

// NewAESHandler 创建 AES 加密处理器。
func NewAESHandler(passphrase string) *AESHandler { return &AESHandler{Passphrase: passphrase} }

// ToDB 加密为 base64 字符串。
func (h *AESHandler) ToDB(src any) (any, error) {
	if src == nil {
		return nil, nil
	}
	var plain []byte
	switch v := src.(type) {
	case []byte:
		plain = v
	case string:
		plain = []byte(v)
	default:
		return nil, fmt.Errorf("AES 加密失败: 不支持的类型 %T", src)
	}
	gcm, err := h.gcm()
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("AES 加密失败: 生成随机数失败: %w", err)
	}
	ciphertext := gcm.Seal(nonce, nonce, plain, nil)
	return base64.StdEncoding.EncodeToString(ciphertext), nil
}

// FromDB 解密并写入目标字段。
func (h *AESHandler) FromDB(src any, dest reflect.Value) error {
	if src == nil {
		dest.Set(reflect.Zero(dest.Type()))
		return nil
	}
	var s string
	switch v := src.(type) {
	case []byte:
		s = string(v)
	case string:
		s = v
	default:
		return fmt.Errorf("AES 解密失败: 不支持的源类型 %T", src)
	}
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return fmt.Errorf("AES 解密失败: %w", err)
	}
	gcm, err := h.gcm()
	if err != nil {
		return err
	}
	if len(raw) < gcm.NonceSize() {
		return fmt.Errorf("AES 解密失败: 密文长度不足")
	}
	nonce, ciphertext := raw[:gcm.NonceSize()], raw[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return fmt.Errorf("AES 解密失败: %w", err)
	}
	switch dest.Kind() {
	case reflect.String:
		dest.SetString(string(plain))
		return nil
	case reflect.Slice:
		if dest.Type().Elem().Kind() == reflect.Uint8 {
			dest.SetBytes(plain)
			return nil
		}
	}
	return fmt.Errorf("AES 解密失败: 不支持的目标类型 %s", dest.Type())
}

// gcm 构造 AES-GCM 加密器。
func (h *AESHandler) gcm() (cipher.AEAD, error) {
	if h.Passphrase == "" {
		return nil, fmt.Errorf("AES 加密失败: 未配置 Passphrase")
	}
	key := sha256.Sum256([]byte(h.Passphrase))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, fmt.Errorf("AES 初始化失败: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("AES 初始化失败: %w", err)
	}
	return gcm, nil
}

// hexHandler 是十六进制字符串转换器。
type hexHandler struct{}

// ToDB 转为十六进制字符串。
func (h *hexHandler) ToDB(src any) (any, error) {
	if src == nil {
		return nil, nil
	}
	b, ok := src.([]byte)
	if !ok {
		return nil, fmt.Errorf("十六进制编码失败: 不支持的类型 %T", src)
	}
	return hex.EncodeToString(b), nil
}

// FromDB 解码十六进制。
func (h *hexHandler) FromDB(src any, dest reflect.Value) error {
	if src == nil {
		dest.Set(reflect.Zero(dest.Type()))
		return nil
	}
	var s string
	switch v := src.(type) {
	case []byte:
		s = string(v)
	case string:
		s = v
	default:
		return fmt.Errorf("十六进制解码失败: 不支持的源类型 %T", src)
	}
	b, err := hex.DecodeString(s)
	if err != nil {
		return fmt.Errorf("十六进制解码失败: %w", err)
	}
	if dest.Type().Elem().Kind() == reflect.Uint8 {
		dest.SetBytes(b)
		return nil
	}
	return fmt.Errorf("十六进制解码失败: 不支持的目标类型 %s", dest.Type())
}

func init() {
	// 注册内置 metadata.TypeHandler
	metadata.RegisterTypeHandler("json", &JSONHandler{})
	metadata.RegisterTypeHandler("base64", &Base64Handler{})
	metadata.RegisterTypeHandler("hex", &hexHandler{})
}

// BlindIndexHandler 是加密字段的盲索引处理器（blind index）。
//
// 密文无法直接用 WHERE 精确匹配，本处理器额外产出一个**确定性摘要**，
// 把它存到同表的哈希列上，就能用 `WHERE token_hash = ?` 命中加密字段。
//
//	type User struct {
//	    Token     string `gbatis:"column:token;typeHandler:aes"`
//	    TokenHash string `gbatis:"column:token_hash;typeHandler:blind_index:aes"`
//	}
//
// 查询：
//
//	gbatis.FindBy[User](ctx, e, d, gbatis.Eq("token_hash", gbatis.BlindIndex("aes", "my-secret", "明文")))
//
// 摘要用 HMAC-SHA256（带密钥），避免彩虹表攻击。
type BlindIndexHandler struct {
	// Secret 摘要密钥。
	Secret string
	// Handler 名称前缀（生成器可按 "blind_index:aes" 解析出前缀与原处理器名）。
	Prefix string
}

// NewBlindIndexHandler 创建盲索引处理器。
func NewBlindIndexHandler(secret, prefix string) *BlindIndexHandler {
	return &BlindIndexHandler{Secret: secret, Prefix: prefix}
}

// ToDB 计算摘要（写入哈希列）。
//
// 若不指定源字段，则用自身的值计算 —— 仅在「哈希列与明文列同值」时可用。
func (h *BlindIndexHandler) ToDB(src any) (any, error) {
	return h.hash(src)
}

// ToDBEntity 基于实体中 param 指定的字段计算摘要。
//
// 典型用法：加密字段的盲索引
//
//	Token     string `gbatis:"column:token;typeHandler:aes"`
//	TokenHash string `gbatis:"column:token_hash;typeHandler:blind:token"`
//
// 哈希列的值由 token 字段的明文算出，因此可以用 WHERE token_hash = ? 精确命中加密字段。
func (h *BlindIndexHandler) ToDBEntity(src any, entity any, param string) (any, error) {
	if param == "" {
		return h.hash(src)
	}
	rv := reflect.ValueOf(entity)
	for rv.Kind() == reflect.Ptr {
		if rv.IsNil() {
			return nil, fmt.Errorf("gbatis: 盲索引的实体不能为 nil")
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct {
		return nil, fmt.Errorf("gbatis: 盲索引的实体必须是结构体")
	}
	// 源字段既可用 Go 字段名，也可用数据库列名
	fv := rv.FieldByName(param)
	if !fv.IsValid() {
		rt := rv.Type()
		for i := 0; i < rt.NumField(); i++ {
			sf := rt.Field(i)
			if strings.EqualFold(defaultColumnName(sf.Name), param) {
				fv = rv.Field(i)
				break
			}
		}
	}
	if !fv.IsValid() {
		return nil, fmt.Errorf("gbatis: 盲索引找不到源字段 %s", param)
	}
	return h.hash(internal.DerefValue(fv))
}

// hash 计算 HMAC-SHA256 摘要。
func (h *BlindIndexHandler) hash(src any) (any, error) {
	if src == nil {
		return nil, nil
	}
	var plain []byte
	switch v := src.(type) {
	case []byte:
		plain = v
	case string:
		plain = []byte(v)
	default:
		return nil, fmt.Errorf("gbatis: 盲索引不支持的类型 %T", src)
	}
	if h.Secret == "" {
		return nil, fmt.Errorf("gbatis: 盲索引未配置密钥")
	}
	mac := hmac.New(sha256.New, []byte(h.Secret))
	mac.Write(plain)
	return hex.EncodeToString(mac.Sum(nil)), nil
}

// FromDB 原样返回（哈希列不需要转换）。
func (h *BlindIndexHandler) FromDB(src any, dest reflect.Value) error {
	if src == nil {
		dest.Set(reflect.Zero(dest.Type()))
		return nil
	}
	s, ok := src.(string)
	if !ok {
		b, isBytes := src.([]byte)
		if !isBytes {
			return fmt.Errorf("gbatis: 盲索引读取失败: %T", src)
		}
		s = string(b)
	}
	dest.SetString(s)
	return nil
}

// BlindIndex 预先计算加密字段的盲索引值，用于 WHERE 条件。
//
//	gbatis.Eq("token_hash", gbatis.BlindIndex("aes", "my-secret", "明文"))
func BlindIndex(handlerName, secret, plain string) string {
	h := NewBlindIndexHandler(secret, handlerName)
	v, err := h.ToDB(plain)
	if err != nil {
		return ""
	}
	s, _ := v.(string)
	return s
}

// defaultColumnName 由 Go 字段名推导默认列名（驼峰转下划线）。
func defaultColumnName(name string) string {
	var b strings.Builder
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c >= 'A' && c <= 'Z' {
			if i > 0 {
				b.WriteByte('_')
			}
			b.WriteByte(c + 32)
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}
