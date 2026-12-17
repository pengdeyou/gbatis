package orm

import (
	"context"
	"gitee.com/gbatis/gbatis/v2/dialect"
	"gitee.com/gbatis/gbatis/v2/engine"
	"gitee.com/gbatis/gbatis/v2/metadata"
	"gitee.com/gbatis/gbatis/v2/migrator"
	"gitee.com/gbatis/gbatis/v2/query"
	"testing"

	_ "modernc.org/sqlite"
)

// 关联测试用的实体。
type RelUser struct {
	ID        uint        `gbatis:"column:id;primaryKey;autoIncrement"`
	Name      string      `gbatis:"column:name;size:100"`
	CompanyID uint        `gbatis:"column:company_id"`
	Orders    []RelOrder  `gbatis:"relation:hasMany;foreignKey:user_id"`
	Profile   *RelProfile `gbatis:"relation:hasOne;foreignKey:user_id"`
	Company   *RelCompany `gbatis:"relation:belongsTo;foreignKey:company_id"`
	Roles     []RelRole   `gbatis:"relation:manyToMany;foreignKey:user_id;joinTable:rel_user_role;joinForeignKey:user_id;joinTargetKey:role_id"`
}

type RelOrder struct {
	ID     uint      `gbatis:"column:id;primaryKey;autoIncrement"`
	UserID uint      `gbatis:"column:user_id"`
	Amount int64     `gbatis:"column:amount"`
	Items  []RelItem `gbatis:"relation:hasMany;foreignKey:order_id"`
}

type RelItem struct {
	ID      uint   `gbatis:"column:id;primaryKey;autoIncrement"`
	OrderID uint   `gbatis:"column:order_id"`
	Name    string `gbatis:"column:name"`
}

type RelProfile struct {
	ID     uint   `gbatis:"column:id;primaryKey;autoIncrement"`
	UserID uint   `gbatis:"column:user_id"`
	Phone  string `gbatis:"column:phone"`
}

type RelCompany struct {
	ID   uint   `gbatis:"column:id;primaryKey;autoIncrement"`
	Name string `gbatis:"column:name"`
}

type RelRole struct {
	ID   uint   `gbatis:"column:id;primaryKey;autoIncrement"`
	Name string `gbatis:"column:name"`
}

// newRelationEngine 建好关联测试所需的全部表。
func newRelationEngine(t *testing.T) *engine.Engine {
	t.Helper()
	e, err := engine.Open("sqlite", "file:relation?mode=memory&cache=shared", engine.WithDialect(dialect.SQLiteDialect{}))
	if err != nil {
		t.Fatalf("打开引擎失败: %v", err)
	}
	t.Cleanup(func() { _ = e.Close() })
	m := migrator.NewMigrator(e)
	for _, entity := range []any{&RelUser{}, &RelOrder{}, &RelItem{}, &RelProfile{}, &RelCompany{}, &RelRole{}} {
		if err := m.CreateTable(context.Background(), entity); err != nil {
			t.Fatalf("建表失败: %v", err)
		}
	}
	// 多对多中间表
	if _, err := e.ExecContext(context.Background(),
		"CREATE TABLE IF NOT EXISTS rel_user_role (user_id INTEGER, role_id INTEGER)"); err != nil {
		t.Fatalf("建中间表失败: %v", err)
	}
	return e
}

func TestRelation_PreloadHasMany(t *testing.T) {
	ctx := context.Background()
	e := newRelationEngine(t)

	u := &RelUser{Name: "张三"}
	if _, err := Insert(ctx, e, dialect.SQLiteDialect{}, u); err != nil {
		t.Fatalf("插入用户失败: %v", err)
	}
	for i := 0; i < 2; i++ {
		if _, err := Insert(ctx, e, dialect.SQLiteDialect{}, &RelOrder{UserID: u.ID, Amount: int64(100 + i)}); err != nil {
			t.Fatalf("插入订单失败: %v", err)
		}
	}

	users, err := query.NewQuery[RelUser]().Preload("Orders").Find(ctx, e)
	if err != nil {
		t.Fatalf("预加载查询失败: %v", err)
	}
	if len(users) != 1 {
		t.Fatalf("查询数量错误: %d", len(users))
	}
	if len(users[0].Orders) != 2 {
		t.Errorf("一对多预加载数量错误: %d", len(users[0].Orders))
	}
}

func TestRelation_PreloadHasOne(t *testing.T) {
	ctx := context.Background()
	e := newRelationEngine(t)

	u := &RelUser{Name: "李四"}
	Insert(ctx, e, dialect.SQLiteDialect{}, u)
	Insert(ctx, e, dialect.SQLiteDialect{}, &RelProfile{UserID: u.ID, Phone: "13800000000"})

	users, err := query.NewQuery[RelUser]().Preload("Profile").Find(ctx, e)
	if err != nil {
		t.Fatalf("预加载查询失败: %v", err)
	}
	if users[0].Profile == nil {
		t.Fatal("一对一关联未加载")
	}
	if users[0].Profile.Phone != "13800000000" {
		t.Errorf("一对一关联值错误: %+v", users[0].Profile)
	}
}

func TestRelation_PreloadBelongsTo(t *testing.T) {
	ctx := context.Background()
	e := newRelationEngine(t)

	company := &RelCompany{Name: "科技公司"}
	Insert(ctx, e, dialect.SQLiteDialect{}, company)
	u := &RelUser{Name: "王五"}
	u.Company = company
	// belongsTo：外键在当前表，需要显式写入 company_id
	if _, err := Insert(ctx, e, dialect.SQLiteDialect{}, u); err != nil {
		t.Fatalf("插入失败: %v", err)
	}

	users, err := query.NewQuery[RelUser]().Preload("Company").Find(ctx, e)
	if err != nil {
		t.Fatalf("预加载查询失败: %v", err)
	}
	if users[0].Company == nil {
		t.Fatal("多对一关联未加载")
	}
	if users[0].Company.Name != "科技公司" {
		t.Errorf("多对一关联值错误: %+v", users[0].Company)
	}
}

func TestRelation_PreloadManyToMany(t *testing.T) {
	ctx := context.Background()
	e := newRelationEngine(t)

	role1 := &RelRole{Name: "管理员"}
	role2 := &RelRole{Name: "编辑"}
	Insert(ctx, e, dialect.SQLiteDialect{}, role1)
	Insert(ctx, e, dialect.SQLiteDialect{}, role2)

	u := &RelUser{Name: "赵六"}
	Insert(ctx, e, dialect.SQLiteDialect{}, u)

	if _, err := e.ExecContext(ctx,
		"INSERT INTO rel_user_role (user_id, role_id) VALUES (?, ?), (?, ?)",
		u.ID, role1.ID, u.ID, role2.ID); err != nil {
		t.Fatalf("插入中间表失败: %v", err)
	}

	users, err := query.NewQuery[RelUser]().Preload("Roles").Find(ctx, e)
	if err != nil {
		t.Fatalf("预加载查询失败: %v", err)
	}
	if len(users[0].Roles) != 2 {
		t.Fatalf("多对多预加载数量错误: %d", len(users[0].Roles))
	}
}

func TestRelation_PreloadNested(t *testing.T) {
	ctx := context.Background()
	e := newRelationEngine(t)

	u := &RelUser{Name: "孙七"}
	Insert(ctx, e, dialect.SQLiteDialect{}, u)
	o := &RelOrder{UserID: u.ID, Amount: 50}
	Insert(ctx, e, dialect.SQLiteDialect{}, o)
	Insert(ctx, e, dialect.SQLiteDialect{}, &RelItem{OrderID: o.ID, Name: "商品A"})

	users, err := query.NewQuery[RelUser]().Preload("Orders.Items").Find(ctx, e)
	if err != nil {
		t.Fatalf("嵌套预加载失败: %v", err)
	}
	if len(users[0].Orders) != 1 {
		t.Fatalf("嵌套预加载订单数量错误: %d", len(users[0].Orders))
	}
	if len(users[0].Orders[0].Items) != 1 {
		t.Fatalf("嵌套预加载明细数量错误: %d", len(users[0].Orders[0].Items))
	}
	if users[0].Orders[0].Items[0].Name != "商品A" {
		t.Errorf("嵌套预加载值错误: %+v", users[0].Orders[0].Items[0])
	}
}

func TestRelation_MetaParsing(t *testing.T) {
	meta, err := metadata.MetaOf(&RelUser{})
	if err != nil {
		t.Fatalf("MetaOf 失败: %v", err)
	}
	if len(meta.Relations) != 4 {
		t.Fatalf("关联数量错误: %d", len(meta.Relations))
	}
	rel := meta.Relation("Orders")
	if rel == nil {
		t.Fatal("Orders 关联未识别")
	}
	if rel.Kind != metadata.HasMany {
		t.Errorf("关联类型错误: %s", rel.Kind)
	}
	if rel.ForeignKey != "user_id" {
		t.Errorf("外键解析错误: %s", rel.ForeignKey)
	}
}

// 旧版写法：只写 foreignKey，按字段类型推导关联类型
type LegacyUser struct {
	ID     uint          `gbatis:"column:id;primaryKey"`
	Orders []LegacyOrder `gbatis:"foreignKey:UserID"`
}

type LegacyOrder struct {
	ID     uint `gbatis:"column:id;primaryKey"`
	UserID uint `gbatis:"column:user_id"`
}

func TestRelation_LegacyForeignKeyTag(t *testing.T) {
	meta, err := metadata.MetaOf(&LegacyUser{})
	if err != nil {
		t.Fatalf("MetaOf 失败: %v", err)
	}
	rel := meta.Relation("Orders")
	if rel == nil {
		t.Fatal("旧版 foreignKey 写法未识别为关联")
	}
	if rel.Kind != metadata.HasMany {
		t.Errorf("旧版写法关联类型应推导为 hasMany，实际 %s", rel.Kind)
	}
}
