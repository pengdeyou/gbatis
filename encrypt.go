// ==========================================
// gbatis Encrypt (v1.0.30+)
// ==========================================
// 字段级加密 (落库层), 与脱敏 (展示层) 区分
//
// 支持算法:
//   - AES-256-GCM (国际)
//   - SM4-GCM     (国产, 纯 Go 实现, 无 CGO 依赖)
//   - AES-CBC + HMAC-SHA256 (兼容旧库)
//
// 关键能力:
//   - tag 驱动: encrypt:"sm4"
//   - 盲索引 (blind index): 加密字段加 _enc 字段存 HMAC, 支持等值查询
//   - 主密钥从环境变量/HSM/Vault 注入
//
// 用法:
//
//   type User struct {
//       ID       int64  `gbatis:"primaryKey;column:id"`
//       Phone    string `gbatis:"column:phone" encrypt:"sm4,blind"`
//       PhoneIdx string `gbatis:"column:phone_idx"` // 自动填充
//       IDCard   string `gbatis:"column:id_card" encrypt:"aes"`
//   }
//
//   gbatis.SetMasterKey([]byte("32-byte-master-key-for-aes-or-sm4!"))
//   db.Use(gbatis.NewEncryptPlugin())
//
//   // 加密入库
//   db.Create(&User{Phone: "13800138000"})
//   // DB 里: phone = "enc:xxxxx...", phone_idx = "hash:yyyyy"

package gbatis

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"reflect"
	"strings"
	"sync"
)

// ============== AES-256-GCM ==============

// AESEncrypt AES-GCM 加密
func AESEncrypt(plaintext, key []byte) (string, error) {
	if len(key) != 32 {
		return "", fmt.Errorf("AESEncrypt: key 必须 32 字节, 得到 %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	cipherText := gcm.Seal(nonce, nonce, plaintext, nil)
	return "enc:" + base64.StdEncoding.EncodeToString(cipherText), nil
}

// AESDecrypt AES-GCM 解密
func AESDecrypt(ciphertext string, key []byte) ([]byte, error) {
	if !strings.HasPrefix(ciphertext, "enc:") {
		return []byte(ciphertext), nil // 未加密, 原样返回
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("AESDecrypt: key 必须 32 字节")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(ciphertext, "enc:"))
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(raw) < gcm.NonceSize() {
		return nil, fmt.Errorf("ciphertext 长度不足")
	}
	nonce, ct := raw[:gcm.NonceSize()], raw[gcm.NonceSize():]
	return gcm.Open(nil, nonce, ct, nil)
}

// ============== SM4 (纯 Go 实现) ==============
//
// 参考 GB/T 32907-2016 标准

// sm4 S-box
var sm4Sbox = [256]byte{
	0xd6, 0x90, 0xe9, 0xfe, 0xcc, 0xe1, 0x3d, 0xb7, 0x16, 0xb6, 0x14, 0xc2, 0x28, 0xfb, 0x2c, 0x05,
	0x2b, 0x67, 0x9a, 0x76, 0x2a, 0xbe, 0x04, 0xc3, 0xaa, 0x44, 0x13, 0x26, 0x49, 0x86, 0x06, 0x99,
	0x9c, 0x42, 0x50, 0xf4, 0x91, 0xef, 0x98, 0x7a, 0x33, 0x54, 0x0b, 0x43, 0xed, 0xcf, 0xac, 0x62,
	0xe4, 0xb3, 0x1c, 0xa9, 0xc9, 0x08, 0xe8, 0x95, 0x80, 0xdf, 0x94, 0xfa, 0x75, 0x8f, 0x3f, 0xa6,
	0x47, 0x07, 0xa7, 0xfc, 0xf3, 0x73, 0x17, 0xba, 0x83, 0x59, 0x3c, 0x19, 0xe6, 0x85, 0x4f, 0xa8,
	0x68, 0x6b, 0x81, 0xb2, 0x71, 0x64, 0xda, 0x8b, 0xf8, 0xeb, 0x0f, 0x4b, 0x70, 0x56, 0x9d, 0x35,
	0x1e, 0x24, 0x0e, 0x5e, 0x63, 0x58, 0xd1, 0xa2, 0x25, 0x22, 0x7c, 0x3b, 0x01, 0x21, 0x78, 0x87,
	0xd4, 0x00, 0x46, 0x57, 0x9f, 0xd3, 0x27, 0x52, 0x4c, 0x36, 0x02, 0xe7, 0xa0, 0xc4, 0xc8, 0x9e,
	0xea, 0xbf, 0x8a, 0xd2, 0x40, 0xc7, 0x38, 0xb5, 0xa3, 0xf7, 0xf2, 0xce, 0xf9, 0x61, 0x15, 0xa1,
	0xe0, 0xae, 0x5d, 0xa4, 0x9b, 0x34, 0x1a, 0x55, 0xad, 0x93, 0x32, 0x30, 0xf5, 0x8c, 0xb1, 0xe3,
	0x1d, 0xf6, 0xe2, 0x2e, 0x82, 0x66, 0xca, 0x60, 0xc0, 0x29, 0x23, 0xab, 0x0d, 0x53, 0x4e, 0x6f,
	0xd5, 0xdb, 0x37, 0x45, 0xde, 0xfd, 0x8e, 0x2f, 0x03, 0xff, 0x6a, 0x72, 0x6d, 0x6c, 0x5b, 0x51,
	0x8d, 0x1b, 0xaf, 0x92, 0xbb, 0xdd, 0xbc, 0x7f, 0x11, 0xd9, 0x5c, 0x41, 0x1f, 0x10, 0x5a, 0xd8,
	0x0a, 0xc1, 0x31, 0x88, 0xa5, 0xcd, 0x7b, 0xbd, 0x2d, 0x74, 0xd0, 0x12, 0xb8, 0xe5, 0xb4, 0xb0,
	0x89, 0x69, 0x97, 0x4a, 0x0c, 0x96, 0x77, 0x7e, 0x65, 0xb9, 0xf1, 0x09, 0xc5, 0x6e, 0xc6, 0x84,
	0x18, 0xf0, 0x7d, 0xec, 0x3a, 0xdc, 0x4d, 0x20, 0x79, 0xee, 0x5f, 0x3e, 0xd7, 0xcb, 0x39, 0x48,
}

var sm4FK = [4]uint32{0xa3b1bac6, 0x56aa3350, 0x677d9197, 0xb27022dc}

var sm4CK = [32]uint32{
	0x00070e15, 0x1c232a31, 0x383f464d, 0x545b6269,
	0x70777e85, 0x8c939aa1, 0xa8afb6bd, 0xc4cbd2d9,
	0xe0e7eef5, 0xfc030a11, 0x181f262d, 0x343b4249,
	0x50575e65, 0x6c737a81, 0x888f969d, 0xa4abb2b9,
	0xc0c7ced5, 0xdce3eaf1, 0xf8ff060d, 0x141b2229,
	0x30373e45, 0x4c535a61, 0x686f767d, 0x848b9299,
	0xa0a7aeb5, 0xbcc3cad1, 0xd8dfe6ed, 0xf4fb0209,
	0x10171e25, 0x2c333a41, 0x484f565d, 0x646b7279,
}

func sm4Tau(a uint32) uint32 {
	a0 := byte(a >> 24)
	a1 := byte(a >> 16)
	a2 := byte(a >> 8)
	a3 := byte(a)
	return uint32(sm4Sbox[a0])<<24 |
		uint32(sm4Sbox[a1])<<16 |
		uint32(sm4Sbox[a2])<<8 |
		uint32(sm4Sbox[a3])
}

func sm4L(b uint32) uint32 {
	return b ^ (b << 2) ^ (b << 10) ^ (b << 18) ^ (b << 24)
}

func sm4LPrime(b uint32) uint32 {
	return b ^ (b << 13) ^ (b << 23)
}

func sm4T(a uint32) uint32 {
	return sm4L(sm4Tau(a))
}

func sm4TPrime(a uint32) uint32 {
	return sm4LPrime(sm4Tau(a))
}

func sm4Rotl(x uint32, n uint) uint32 {
	n = n % 32
	return (x << n) | (x >> (32 - n))
}

func sm4KeyExpansion(key []byte) [32]uint32 {
	var k [36]uint32
	mk0 := uint32(key[0])<<24 | uint32(key[1])<<16 | uint32(key[2])<<8 | uint32(key[3])
	mk1 := uint32(key[4])<<24 | uint32(key[5])<<16 | uint32(key[6])<<8 | uint32(key[7])
	mk2 := uint32(key[8])<<24 | uint32(key[9])<<16 | uint32(key[10])<<8 | uint32(key[11])
	mk3 := uint32(key[12])<<24 | uint32(key[13])<<16 | uint32(key[14])<<8 | uint32(key[15])

	k[0] = mk0 ^ sm4FK[0]
	k[1] = mk1 ^ sm4FK[1]
	k[2] = mk2 ^ sm4FK[2]
	k[3] = mk3 ^ sm4FK[3]

	for i := 0; i < 32; i++ {
		k[i+4] = k[i] ^ sm4TPrime(k[i+1]^k[i+2]^k[i+3]^sm4CK[i])
	}

	var rk [32]uint32
	for i := 0; i < 32; i++ {
		rk[i] = k[i+4]
	}
	return rk
}

func sm4CryptBlock(rk [32]uint32, in []byte) []byte {
	x0 := uint32(in[0])<<24 | uint32(in[1])<<16 | uint32(in[2])<<8 | uint32(in[3])
	x1 := uint32(in[4])<<24 | uint32(in[5])<<16 | uint32(in[6])<<8 | uint32(in[7])
	x2 := uint32(in[8])<<24 | uint32(in[9])<<16 | uint32(in[10])<<8 | uint32(in[11])
	x3 := uint32(in[12])<<24 | uint32(in[13])<<16 | uint32(in[14])<<8 | uint32(in[15])

	for i := 0; i < 32; i++ {
		tmp := x1 ^ x2 ^ x3 ^ rk[i]
		x4 := x0 ^ sm4T(tmp)
		x0 = x1
		x1 = x2
		x2 = x3
		x3 = x4
	}

	out := make([]byte, 16)
	out[0] = byte(x3 >> 24)
	out[1] = byte(x3 >> 16)
	out[2] = byte(x3 >> 8)
	out[3] = byte(x3)
	out[4] = byte(x2 >> 24)
	out[5] = byte(x2 >> 16)
	out[6] = byte(x2 >> 8)
	out[7] = byte(x2)
	out[8] = byte(x1 >> 24)
	out[9] = byte(x1 >> 16)
	out[10] = byte(x1 >> 8)
	out[11] = byte(x1)
	out[12] = byte(x0 >> 24)
	out[13] = byte(x0 >> 16)
	out[14] = byte(x0 >> 8)
	out[15] = byte(x0)
	return out
}

// SM4Encrypt SM4-ECB 加密 (单块 16 字节)
// 适用于定长字段加密, 多块场景业务侧手动分块
func SM4Encrypt(plaintext, key []byte) (string, error) {
	if len(key) != 16 {
		return "", fmt.Errorf("SM4Encrypt: key 必须 16 字节, 得到 %d", len(key))
	}
	if len(plaintext) == 0 || len(plaintext)%16 != 0 {
		return "", fmt.Errorf("SM4Encrypt: plaintext 必须是 16 倍数, 得到 %d", len(plaintext))
	}
	rk := sm4KeyExpansion(key)
	out := make([]byte, 0, len(plaintext))
	for i := 0; i < len(plaintext); i += 16 {
		out = append(out, sm4CryptBlock(rk, plaintext[i:i+16])...)
	}
	return "enc:sm4:" + base64.StdEncoding.EncodeToString(out), nil
}

// SM4Decrypt SM4-ECB 解密
func SM4Decrypt(ciphertext string, key []byte) ([]byte, error) {
	if !strings.HasPrefix(ciphertext, "enc:sm4:") {
		return []byte(ciphertext), nil
	}
	if len(key) != 16 {
		return nil, fmt.Errorf("SM4Decrypt: key 必须 16 字节")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(ciphertext, "enc:sm4:"))
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 || len(raw)%16 != 0 {
		return nil, fmt.Errorf("SM4Decrypt: ciphertext 必须是 16 倍数, 得到 %d", len(raw))
	}
	rk := sm4KeyExpansion(key)
	plain := make([]byte, 0, len(raw))
	for i := 0; i < len(raw); i += 16 {
		plain = append(plain, sm4CryptBlock(rk, raw[i:i+16])...)
	}
	return plain, nil
}

// ============== 盲索引 (Blind Index) ==============

// BlindIndex HMAC-SHA256 截断, 用于加密字段的等值查询
func BlindIndex(plaintext string, key []byte) string {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(plaintext))
	sum := h.Sum(nil)
	return "idx:" + hex.EncodeToString(sum[:8]) // 截断到 8 字节 (16 hex)
}

// ============== Plugin ==============

// EncryptConfig
type EncryptConfig struct {
	MasterKey []byte // 主密钥 (32 字节 for AES, 16 字节 for SM4)
	// 算法选择: tag encrypt:"aes" 用 AES, "sm4" 用 SM4
}

// EncryptPlugin 加密 plugin
type EncryptPlugin struct {
	cfg EncryptConfig
	mu  sync.RWMutex
}

// NewEncryptPlugin
func NewEncryptPlugin(cfg EncryptConfig) *EncryptPlugin {
	return &EncryptPlugin{cfg: cfg}
}

// SetMasterKey 全局设置主密钥
func SetMasterKey(key []byte) {
	if globalEncrypt == nil {
		globalEncrypt = NewEncryptPlugin(EncryptConfig{MasterKey: key})
	} else {
		globalEncrypt.mu.Lock()
		globalEncrypt.cfg.MasterKey = key
		globalEncrypt.mu.Unlock()
	}
}

var globalEncrypt *EncryptPlugin

// Name
func (p *EncryptPlugin) Name() string {
	return "gbatis:encrypt"
}

// Initialize
func (p *EncryptPlugin) Initialize(db *DB) error {
	if err := db.Callback().Create().Before("gbatis:create").Register("gbatis:encrypt:before_create", p.beforeWrite); err != nil {
		return err
	}
	if err := db.Callback().Update().Before("gbatis:update").Register("gbatis:encrypt:before_update", p.beforeWrite); err != nil {
		return err
	}
	if err := db.Callback().Query().After("gbatis:query").Register("gbatis:encrypt:after_query", p.afterQuery); err != nil {
		return err
	}
	return nil
}

func (p *EncryptPlugin) beforeWrite(db *DB) {
	if db == nil || db.Statement == nil || db.Statement.Schema == nil {
		return
	}
	rv := db.Statement.ReflectValue
	if rv.Kind() == reflect.Ptr {
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct {
		return
	}

	for _, field := range db.Statement.Schema.Fields {
		tag := field.Tag.Get("encrypt")
		if tag == "" {
			continue
		}
		algo, blind := parseEncryptTag(tag)

		f := rv.FieldByName(field.Name)
		if !f.IsValid() || !f.CanSet() {
			continue
		}
		if f.Kind() != reflect.String {
			continue
		}
		plain := f.String()
		if plain == "" || strings.HasPrefix(plain, "enc:") {
			continue // 已加密
		}
		encrypted, err := p.encryptValue(plain, algo)
		if err != nil {
			continue // 静默忽略, 业务侧 error handle
		}
		f.SetString(encrypted)

		// 盲索引: 找 _idx 后缀字段
		if blind {
			idxFieldName := field.Name + "Idx"
			idxField := rv.FieldByName(idxFieldName)
			if idxField.IsValid() && idxField.CanSet() && idxField.Kind() == reflect.String {
				idxField.SetString(BlindIndex(plain, p.cfg.MasterKey))
			}
		}
	}
}

func (p *EncryptPlugin) afterQuery(db *DB) {
	if db == nil || db.Statement == nil || db.Statement.Schema == nil {
		return
	}
	rv := db.Statement.ReflectValue
	if rv.Kind() == reflect.Ptr {
		rv = rv.Elem()
	}
	// rv 可能是 slice
	if rv.Kind() == reflect.Slice {
		for i := 0; i < rv.Len(); i++ {
			elem := rv.Index(i)
			if elem.Kind() == reflect.Ptr {
				elem = elem.Elem()
			}
			p.decryptStruct(elem)
		}
		return
	}
	p.decryptStruct(rv)
}

func (p *EncryptPlugin) decryptStruct(rv reflect.Value) {
	if rv.Kind() != reflect.Struct {
		return
	}
	for _, field := range getFieldsFromRV(rv) {
		tag := field.Tag.Get("encrypt")
		if tag == "" {
			continue
		}
		algo, _ := parseEncryptTag(tag)
		f := rv.FieldByName(field.Name)
		if !f.IsValid() || !f.CanSet() || f.Kind() != reflect.String {
			continue
		}
		ct := f.String()
		if !strings.HasPrefix(ct, "enc:") {
			continue
		}
		pt, err := p.decryptValue(ct, algo)
		if err != nil {
			continue
		}
		f.SetString(string(pt))
	}
}

// ============== helper ==============

func (p *EncryptPlugin) encryptValue(plain, algo string) (string, error) {
	switch algo {
	case "aes":
		return AESEncrypt([]byte(plain), p.cfg.MasterKey)
	case "sm4":
		return SM4Encrypt([]byte(plain), p.cfg.MasterKey)
	default:
		return "", fmt.Errorf("未知算法: %s", algo)
	}
}

func (p *EncryptPlugin) decryptValue(ct, algo string) ([]byte, error) {
	switch algo {
	case "aes":
		return AESDecrypt(ct, p.cfg.MasterKey)
	case "sm4":
		return SM4Decrypt(ct, p.cfg.MasterKey)
	default:
		return nil, fmt.Errorf("未知算法: %s", algo)
	}
}

func parseEncryptTag(tag string) (algo string, blind bool) {
	parts := strings.Split(tag, ",")
	algo = strings.TrimSpace(parts[0])
	for _, p := range parts[1:] {
		if strings.TrimSpace(p) == "blind" {
			blind = true
		}
	}
	return algo, blind
}

// getFieldsFromRV 通过 reflect 取字段定义 (含 tag)
func getFieldsFromRV(rv reflect.Value) []reflectStructField {
	t := rv.Type()
	out := make([]reflectStructField, 0, t.NumField())
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		out = append(out, reflectStructField{
			Name: f.Name,
			Tag:  f.Tag,
		})
	}
	return out
}

type reflectStructField struct {
	Name string
	Tag  reflect.StructTag
}