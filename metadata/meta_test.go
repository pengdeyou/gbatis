package metadata

import (
	"testing"
	"time"
)

type User struct {
	ID        uint      `gbatis:"column:id;primaryKey;autoIncrement"`
	Name      string    `gbatis:"column:name;size:100;notNull"`
	Email     string    `gbatis:"column:email;size:120;uniqueIndex"`
	Age       int       `gbatis:"column:age;default:0"`
	Status    int       `gbatis:"column:status;default:1"`
	CreatedAt time.Time `gbatis:"column:created_at;autoCreateTime"`
	UpdatedAt time.Time `gbatis:"column:updated_at;autoUpdateTime"`
	Deleted   bool      `gbatis:"column:deleted;default:false"`
	Secret    string    `gbatis:"-"`
	Note      string    `gbatis:"column:note;transient"`
}

type Category struct {
	ID   uint   `gbatis:"column:id;primaryKey;autoIncrement"`
	Slug string `gbatis:"column:slug"`
}

type Base struct {
	TenantID uint `gbatis:"column:tenant_id;notNull"`
}

type Order struct {
	Base
	ID     uint   `gbatis:"column:id;primaryKey"`
	UserID uint   `gbatis:"column:user_id"`
	Amount int64  `gbatis:"column:amount"`
	Status string `gbatis:"column:status"`
}

func TestMetaOf_ColumnMapping(t *testing.T) {
	meta, err := MetaOf(&User{})
	if err != nil {
		t.Fatalf("MetaOf 失败: %v", err)
	}
	if meta.Table != "users" {
		t.Errorf("表名推导错误: 期望 users, 得到 %s", meta.Table)
	}
	if len(meta.PrimaryKeys) != 1 || meta.PrimaryKeys[0].Column != "id" {
		t.Errorf("主键识别错误: %+v", meta.PrimaryKeys)
	}
	// "-" 表示不映射
	if meta.FieldByName("Secret") != nil {
		t.Error("Secret 字段应被忽略")
	}
	// transient 不参与映射
	if meta.FieldByName("Note") != nil {
		t.Error("Note 字段标记 transient 后不应参与映射")
	}
	f := meta.FieldByName("Email")
	if f == nil || !f.UniqueIndex {
		t.Error("Email 应识别为唯一索引")
	}
	if f == nil || !f.HasSize || f.Size != 120 {
		t.Error("Email 的 size 解析错误")
	}
	if !meta.HasAutoCreateTime || !meta.HasAutoUpdateTime {
		t.Error("自动时间戳字段识别错误")
	}
}

func TestMetaOf_EmbeddedStruct(t *testing.T) {
	meta, err := MetaOf(&Order{})
	if err != nil {
		t.Fatalf("MetaOf 失败: %v", err)
	}
	if meta.Field("tenant_id") == nil {
		t.Error("嵌入结构体的字段未被摊平")
	}
	if meta.FieldByName("TenantID") == nil {
		t.Error("嵌入结构体的字段名索引缺失")
	}
}

func TestMetaOf_CustomTableName(t *testing.T) {
	type Product struct {
		ID uint `gbatis:"column:id;primaryKey"`
	}
	RegisterTable[Product]("app_product")
	meta, err := MetaOf(&Product{})
	if err != nil {
		t.Fatalf("MetaOf 失败: %v", err)
	}
	if meta.Table != "app_product" {
		t.Errorf("注册表名未生效: %s", meta.Table)
	}
}

func TestDefaultColumnName(t *testing.T) {
	cases := map[string]string{
		"UserID":     "user_id",
		"CreatedAt":  "created_at",
		"Name":       "name",
		"HTTPStatus": "http_status",
		"ID":         "id",
	}
	for in, want := range cases {
		if got := defaultColumnName(in); got != want {
			t.Errorf("defaultColumnName(%s) = %s, 期望 %s", in, got, want)
		}
	}
}

func TestPluralize(t *testing.T) {
	cases := map[string]string{
		"user":     "users",
		"category": "categories",
		"box":      "boxes",
		"person":   "people", // 不规则复数（对齐 BEHAVIOR.md B01）
		"news":     "news",
		"product":  "products",
	}
	for in, want := range cases {
		if got := Pluralize(in); got != want {
			t.Errorf("Pluralize(%s) = %s, 期望 %s", in, got, want)
		}
	}
}

func TestParseTag(t *testing.T) {
	opts := parseTag("column:name;notNull;size:64")
	if opts["column"] != "name" {
		t.Errorf("column 解析错误: %s", opts["column"])
	}
	if opts["size"] != "64" {
		t.Errorf("size 解析错误: %s", opts["size"])
	}
	flags := tagFlags(opts)
	if len(flags) != 1 || flags[0] != "notNull" {
		t.Errorf("flag 解析错误: %v", flags)
	}
}

func TestFieldColumnCompatibility(t *testing.T) {
	// 旧版 gbatis 使用 field: 标签，新版以 column: 为主，两者都应可用
	type Legacy struct {
		ID   uint   `gbatis:"field:id;primaryKey"`
		Name string `gbatis:"field:user_name"`
	}
	meta, err := MetaOf(&Legacy{})
	if err != nil {
		t.Fatalf("MetaOf 失败: %v", err)
	}
	if meta.FieldByName("Name").Column != "user_name" {
		t.Errorf("field: 标签兼容失败: %s", meta.FieldByName("Name").Column)
	}
}
