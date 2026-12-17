package orm

import (
	"context"
	"encoding/json"
	"gitee.com/gbatis/gbatis/v2/dialect"
	"gitee.com/gbatis/gbatis/v2/engine"
	"gitee.com/gbatis/gbatis/v2/expr"
	"gitee.com/gbatis/gbatis/v2/metadata"
	"gitee.com/gbatis/gbatis/v2/migrator"
	"gitee.com/gbatis/gbatis/v2/typehandler"
	"reflect"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func init() {
	// aes 转换器需在实体元数据解析前注册
	metadata.RegisterTypeHandler("aes", typehandler.NewAESHandler("test-secret-key"))
}

// BatchUser 用于批量测试的实体。
type BatchUser struct {
	ID   uint   `gbatis:"column:id;primaryKey;autoIncrement"`
	Name string `gbatis:"column:name;size:100"`
	Age  int    `gbatis:"column:age"`
}

// ProfileJSON 演示 JSON 类型转换。
type ProfileJSON struct {
	ID    uint   `gbatis:"column:id;primaryKey;autoIncrement"`
	Attrs string `gbatis:"column:attrs;typeHandler:json"`
	Token string `gbatis:"column:token;typeHandler:aes"`
}

func TestBatch_Insert(t *testing.T) {
	ctx := context.Background()
	e, err := engine.Open("sqlite", "file:batch?mode=memory&cache=shared", engine.WithDialect(dialect.SQLiteDialect{}))
	if err != nil {
		t.Fatalf("打开引擎失败: %v", err)
	}
	defer e.Close()
	if err := migrator.NewMigrator(e).CreateTable(ctx, &BatchUser{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}

	users := make([]*BatchUser, 0, 10)
	for i := 0; i < 10; i++ {
		users = append(users, &BatchUser{Name: "u", Age: i})
	}
	n, err := BatchInsert(ctx, e, dialect.SQLiteDialect{}, &users)
	if err != nil {
		t.Fatalf("批量插入失败: %v", err)
	}
	if n != 10 {
		t.Errorf("批量插入行数错误: %d", n)
	}
	cnt, _ := CountBy[BatchUser](ctx, e, dialect.SQLiteDialect{})
	if cnt != 10 {
		t.Errorf("落库行数错误: %d", cnt)
	}
}

func TestBatch_InsertAutoSplit(t *testing.T) {
	ctx := context.Background()
	e, err := engine.Open("sqlite", "file:batchsplit?mode=memory&cache=shared", engine.WithDialect(dialect.SQLiteDialect{}))
	if err != nil {
		t.Fatalf("打开引擎失败: %v", err)
	}
	defer e.Close()
	if err := migrator.NewMigrator(e).CreateTable(ctx, &BatchUser{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}

	// SQLite 上限 999 参数，每行 3 个参数 → 每批 333 条；插 800 条必然拆批
	users := make([]*BatchUser, 0, 800)
	for i := 0; i < 800; i++ {
		users = append(users, &BatchUser{Name: "u", Age: i})
	}
	n, err := BatchInsert(ctx, e, dialect.SQLiteDialect{}, &users)
	if err != nil {
		t.Fatalf("批量插入失败: %v", err)
	}
	if n != 800 {
		t.Errorf("拆批插入行数错误: %d", n)
	}
	cnt, _ := CountBy[BatchUser](ctx, e, dialect.SQLiteDialect{})
	if cnt != 800 {
		t.Errorf("拆批落库行数错误: %d", cnt)
	}
}

func TestBatch_UpdateAndDelete(t *testing.T) {
	ctx := context.Background()
	e, err := engine.Open("sqlite", "file:batchud?mode=memory&cache=shared", engine.WithDialect(dialect.SQLiteDialect{}))
	if err != nil {
		t.Fatalf("打开引擎失败: %v", err)
	}
	defer e.Close()
	if err := migrator.NewMigrator(e).CreateTable(ctx, &BatchUser{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}

	users := []*BatchUser{{Name: "a"}, {Name: "b"}, {Name: "c"}}
	if _, err := BatchInsert(ctx, e, dialect.SQLiteDialect{}, &users); err != nil {
		t.Fatalf("批量插入失败: %v", err)
	}
	// 批量插入不回填自增主键，重新查出带主键的实体再更新
	found, err := FindBy[BatchUser](ctx, e, dialect.SQLiteDialect{})
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	users = users[:0]
	for i := range found {
		u := found[i]
		users = append(users, &u)
	}
	for _, u := range users {
		u.Age = 99
	}
	n, err := BatchUpdate(ctx, e, dialect.SQLiteDialect{}, &users)
	if err != nil {
		t.Fatalf("批量更新失败: %v", err)
	}
	if n != 3 {
		t.Errorf("批量更新行数错误: %d", n)
	}
	list, _ := FindBy[BatchUser](ctx, e, dialect.SQLiteDialect{}, expr.Eq("age", 99))
	if len(list) != 3 {
		t.Errorf("批量更新未生效: %d", len(list))
	}

	if _, err := BatchDeleteBy(ctx, e, dialect.SQLiteDialect{}, &users); err != nil {
		t.Fatalf("批量删除失败: %v", err)
	}
	cnt, _ := CountBy[BatchUser](ctx, e, dialect.SQLiteDialect{})
	if cnt != 0 {
		t.Errorf("批量删除未生效: %d", cnt)
	}
}

func TestBatch_Empty(t *testing.T) {
	ctx := context.Background()
	e, err := engine.Open("sqlite", "file:batchempty?mode=memory&cache=shared", engine.WithDialect(dialect.SQLiteDialect{}))
	if err != nil {
		t.Fatalf("打开引擎失败: %v", err)
	}
	defer e.Close()

	var empty []*BatchUser
	n, err := BatchInsert(ctx, e, dialect.SQLiteDialect{}, &empty)
	if err != nil || n != 0 {
		t.Errorf("空批量应无副作用: n=%d err=%v", n, err)
	}
}

func TestTypeHandler_JSON(t *testing.T) {
	ctx := context.Background()
	e, err := engine.Open("sqlite", "file:thjson?mode=memory&cache=shared", engine.WithDialect(dialect.SQLiteDialect{}))
	if err != nil {
		t.Fatalf("打开引擎失败: %v", err)
	}
	defer e.Close()
	if err := migrator.NewMigrator(e).CreateTable(ctx, &ProfileJSON{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}

	p := &ProfileJSON{Attrs: `{"city":"深圳"}`}
	if _, err := Insert(ctx, e, dialect.SQLiteDialect{}, p); err != nil {
		t.Fatalf("插入失败: %v", err)
	}

	// 库里应是原始 JSON 字符串
	var raw string
	e.QueryRowContext(ctx, "SELECT attrs FROM profile_jsons WHERE id = ?", p.ID).Scan(&raw)
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatalf("库里不是合法 JSON: %s", raw)
	}
	if m["city"] != "深圳" {
		t.Errorf("JSON 内容错误: %v", m)
	}
}

func TestTypeHandler_AES(t *testing.T) {
	ctx := context.Background()
	e, err := engine.Open("sqlite", "file:thaes?mode=memory&cache=shared", engine.WithDialect(dialect.SQLiteDialect{}))
	if err != nil {
		t.Fatalf("打开引擎失败: %v", err)
	}
	defer e.Close()
	if err := migrator.NewMigrator(e).CreateTable(ctx, &ProfileJSON{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}

	p := &ProfileJSON{Attrs: `{"a":1}`, Token: "机密内容"}
	if _, err := Insert(ctx, e, dialect.SQLiteDialect{}, p); err != nil {
		t.Fatalf("插入失败: %v", err)
	}

	// 库里应是密文而非明文
	var raw string
	e.QueryRowContext(ctx, "SELECT token FROM profile_jsons WHERE id = ?", p.ID).Scan(&raw)
	if raw == "机密内容" {
		t.Error("字段未加密，仍是明文")
	}
	if raw == "" {
		t.Error("密文为空")
	}

	// 读回应自动解密
	got, ok, err := Get[ProfileJSON](ctx, e, dialect.SQLiteDialect{}, p.ID)
	if err != nil || !ok {
		t.Fatalf("查询失败: %v", err)
	}
	if got.Token != "机密内容" {
		t.Errorf("解密结果错误: %s", got.Token)
	}
}

func TestTypeHandler_Unregistered(t *testing.T) {
	type BadHandler struct {
		ID uint   `gbatis:"column:id;primaryKey"`
		X  string `gbatis:"column:x;typeHandler:not_exists"`
	}
	_, err := metadata.MetaOf(&BadHandler{})
	if err == nil {
		t.Error("未注册的 typeHandler 应报错")
	}
}

func TestTypeHandler_Custom(t *testing.T) {
	// 自定义转换器
	metadata.RegisterTypeHandler("upper", &upperHandler{})
	type UpperEntity struct {
		ID   uint   `gbatis:"column:id;primaryKey;autoIncrement"`
		Text string `gbatis:"column:text;typeHandler:upper"`
	}
	ctx := context.Background()
	e, err := engine.Open("sqlite", "file:thcustom?mode=memory&cache=shared", engine.WithDialect(dialect.SQLiteDialect{}))
	if err != nil {
		t.Fatalf("打开引擎失败: %v", err)
	}
	defer e.Close()
	if err := migrator.NewMigrator(e).CreateTable(ctx, &UpperEntity{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}

	u := &UpperEntity{Text: "hello"}
	if _, err := Insert(ctx, e, dialect.SQLiteDialect{}, u); err != nil {
		t.Fatalf("插入失败: %v", err)
	}
	var raw string
	e.QueryRowContext(ctx, "SELECT text FROM upper_entities WHERE id = ?", u.ID).Scan(&raw)
	if raw != "HELLO" {
		t.Errorf("自定义转换器未生效: %s", raw)
	}
	// 读取时由转换器决定语义：自定义转换器原样返回存储值
	got, _, _ := Get[UpperEntity](ctx, e, dialect.SQLiteDialect{}, u.ID)
	if got.Text != "HELLO" {
		t.Errorf("读取值错误: %s", got.Text)
	}
}

// upperHandler 把字符串转大写（写入时）。
type upperHandler struct{}

func (h *upperHandler) ToDB(src any) (any, error) {
	s, ok := src.(string)
	if !ok {
		return src, nil
	}
	return strings.ToUpper(s), nil
}

func (h *upperHandler) FromDB(src any, dest reflect.Value) error {
	s, ok := src.(string)
	if !ok {
		return nil
	}
	dest.SetString(s)
	return nil
}
