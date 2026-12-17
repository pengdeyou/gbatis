package gbatis

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"sync"
)

// TypeHandler 负责自定义类型与数据库值之间的转换。
//
// 设计对齐 MyBatis-Plus 的 typeHandler：实体字段用 `typeHandler:xxx` 指定名称，
// 转换器全局注册。写入时 ToDB，读取时 FromDB。
type TypeHandler interface {
	// ToDB 把 Go 值转换成可写入数据库的值。
	ToDB(src any) (any, error)
	// FromDB 把数据库值转换成 Go 值并写入 dest。
	FromDB(src any, dest reflect.Value) error
}

// handlerRegistry 保存已注册的 TypeHandler。
var handlerRegistry sync.Map // name -> TypeHandler

// RegisterTypeHandler 注册一个 TypeHandler。
//
//	gbatis.RegisterTypeHandler("json", &gbatis.JSONHandler{})
func RegisterTypeHandler(name string, h TypeHandler) {
	handlerRegistry.Store(name, h)
}

// GetTypeHandler 按名称查找 TypeHandler。
func GetTypeHandler(name string) (TypeHandler, bool) {
	v, ok := handlerRegistry.Load(name)
	if !ok {
		return nil, false
	}
	return v.(TypeHandler), true
}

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
	// 注册内置 TypeHandler
	RegisterTypeHandler("json", &JSONHandler{})
	RegisterTypeHandler("base64", &Base64Handler{})
	RegisterTypeHandler("hex", &hexHandler{})
}
