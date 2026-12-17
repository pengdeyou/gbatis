package orm_test

import (
	"context"
	"testing"

	"gitee.com/gbatis/gbatis/v2"

	_ "modernc.org/sqlite"
)

// StrategyUser 演示字段策略（对齐 MyBatis-Plus 的 @TableField）。
type StrategyUser struct {
	ID uint `gbatis:"column:id;primaryKey;autoIncrement"`

	// fill:insert —— 仅插入时自动填充
	CreatedBy string `gbatis:"column:created_by;fill:insert"`
	// fill:update —— 仅更新时自动填充
	UpdatedBy string `gbatis:"column:updated_by;fill:update"`
	// fill:insert_update —— 插入与更新都填充
	Operator string `gbatis:"column:operator;fill:insert_update"`

	// updateStrategy:not_null —— 零值不更新
	Remark string `gbatis:"column:remark;updateStrategy:not_null"`
	// insertStrategy:not_null —— 零值不插入
	Nickname string `gbatis:"column:nickname;insertStrategy:not_null"`
	// 未声明策略 —— 保持历史行为（总是写入）
	Age int `gbatis:"column:age"`
}

// newStrategyEngine 创建测试引擎。
func newStrategyEngine(t *testing.T) *gbatis.Engine {
	t.Helper()
	e, err := gbatis.Open("sqlite", "file:"+t.Name()+"?mode=memory&cache=shared",
		gbatis.WithDialect(gbatis.SQLiteDialect{}))
	if err != nil {
		t.Fatalf("打开引擎失败: %v", err)
	}
	t.Cleanup(func() { _ = e.Close() })
	if err := gbatis.NewMigrator(e).CreateTable(context.Background(), &StrategyUser{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}
	return e
}

func TestStrategy_MetaParsing(t *testing.T) {
	meta, err := gbatis.MetaOf(&StrategyUser{})
	if err != nil {
		t.Fatalf("MetaOf 失败: %v", err)
	}
	cases := map[string]struct {
		fill   gbatis.FillStrategy
		update gbatis.UpdateStrategy
		insert gbatis.UpdateStrategy
	}{
		"CreatedBy": {gbatis.FillInsert, "", ""},
		"UpdatedBy": {gbatis.FillUpdate, "", ""},
		"Operator":  {gbatis.FillInsertUpdate, "", ""},
		"Remark":    {"", gbatis.StrategyNotNull, ""},
		"Nickname":  {"", "", gbatis.StrategyNotNull},
		"Age":       {"", "", ""},
	}
	for name, want := range cases {
		f := meta.FieldByName(name)
		if f == nil {
			t.Fatalf("找不到字段 %s", name)
		}
		if f.FillStrategy != want.fill {
			t.Errorf("%s 填充策略错误: %s", name, f.FillStrategy)
		}
		if f.UpdateStrategy != want.update {
			t.Errorf("%s 更新策略错误: %s", name, f.UpdateStrategy)
		}
		if f.InsertStrategy != want.insert {
			t.Errorf("%s 插入策略错误: %s", name, f.InsertStrategy)
		}
	}
}

func TestStrategy_UpdateStrategyNotNull(t *testing.T) {
	ctx := context.Background()
	e := newStrategyEngine(t)

	u := &StrategyUser{Remark: "初始备注", Nickname: "昵称"}
	// Remark 字段名在实体里是 Remark，但列是 remark
	if _, err := gbatis.Insert(ctx, e, e.Dialect(), u); err != nil {
		t.Fatalf("插入失败: %v", err)
	}

	// 更新时 Remark 为零值 → 不更新；Age 未声明策略 → 会更新
	u.Remark = ""
	u.Age = 30
	if _, err := gbatis.Update(ctx, e, e.Dialect(), u); err != nil {
		t.Fatalf("更新失败: %v", err)
	}

	got, _, _ := gbatis.Get[StrategyUser](ctx, e, e.Dialect(), u.ID)
	if got.Remark != "初始备注" {
		t.Errorf("updateStrategy:not_null 未生效，Remark=%q", got.Remark)
	}
	if got.Age != 30 {
		t.Errorf("未声明策略的字段应被更新，Age=%d", got.Age)
	}
}

func TestStrategy_InsertStrategyNotNull(t *testing.T) {
	ctx := context.Background()
	e := newStrategyEngine(t)

	// Nickname 声明了 insertStrategy:not_null，零值不插入
	u := &StrategyUser{Age: 20}
	if _, err := gbatis.Insert(ctx, e, e.Dialect(), u); err != nil {
		t.Fatalf("插入失败: %v", err)
	}
	var cnt int
	e.QueryRowContext(ctx, "SELECT COUNT(*) FROM strategy_users WHERE nickname IS NOT NULL").Scan(&cnt)
	if cnt != 0 {
		t.Errorf("insertStrategy:not_null 未生效，nickname 非空行数 %d", cnt)
	}
}

func TestStrategy_FillStrategy(t *testing.T) {
	ctx := context.Background()
	e := newStrategyEngine(t)

	gbatis.SetMetaHandler(gbatis.MetaHandlerFunc{
		FieldInsertFillFunc: func(ctx context.Context, meta *gbatis.ModelMeta, field *gbatis.FieldMeta, entity any) error {
			switch field.Name {
			case "CreatedBy":
				return gbatis.FillField(entity, field.Column, "创建人")
			case "Operator":
				return gbatis.FillField(entity, field.Column, "操作人")
			}
			return nil
		},
		FieldUpdateFillFunc: func(ctx context.Context, meta *gbatis.ModelMeta, field *gbatis.FieldMeta, entity any) error {
			switch field.Name {
			case "UpdatedBy":
				return gbatis.FillField(entity, field.Column, "更新人")
			case "Operator":
				return gbatis.FillField(entity, field.Column, "操作人2")
			}
			return nil
		},
	})
	defer gbatis.SetMetaHandler(nil)

	u := &StrategyUser{}
	if _, err := gbatis.Insert(ctx, e, e.Dialect(), u); err != nil {
		t.Fatalf("插入失败: %v", err)
	}
	if u.CreatedBy != "创建人" {
		t.Errorf("fill:insert 未生效: %q", u.CreatedBy)
	}
	if u.UpdatedBy != "" {
		t.Errorf("fill:update 不应在插入时生效: %q", u.UpdatedBy)
	}
	if u.Operator != "操作人" {
		t.Errorf("fill:insert_update 未生效: %q", u.Operator)
	}

	// 更新时
	u.Operator = ""
	if _, err := gbatis.Update(ctx, e, e.Dialect(), u); err != nil {
		t.Fatalf("更新失败: %v", err)
	}
	if u.UpdatedBy != "更新人" {
		t.Errorf("fill:update 未生效: %q", u.UpdatedBy)
	}
	if u.Operator != "操作人2" {
		t.Errorf("fill:insert_update 更新时未生效: %q", u.Operator)
	}
}

// BlindUser 演示加密字段的盲索引。
//
// TokenHash 的值由 Token 字段的明文算出（typeHandler:blind:token 中的 token 是源字段名），
// 因此可以用 WHERE token_hash = ? 精确命中加密字段。
type BlindUser struct {
	ID        uint   `gbatis:"column:id;primaryKey;autoIncrement"`
	Token     string `gbatis:"column:token;typeHandler:aes"`
	TokenHash string `gbatis:"column:token_hash;typeHandler:blind:token"`
}

func TestBlindIndex_QueryEncryptedField(t *testing.T) {
	ctx := context.Background()
	const secret = "index-secret"
	gbatis.RegisterTypeHandler("aes", gbatis.NewAESHandler("aes-secret"))
	gbatis.RegisterTypeHandler("blind", gbatis.NewBlindIndexHandler(secret, "aes"))

	e, err := gbatis.Open("sqlite", "file:"+t.Name()+"?mode=memory&cache=shared",
		gbatis.WithDialect(gbatis.SQLiteDialect{}))
	if err != nil {
		t.Fatalf("打开引擎失败: %v", err)
	}
	defer e.Close()
	if err := gbatis.NewMigrator(e).CreateTable(ctx, &BlindUser{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}

	u := &BlindUser{Token: "机密令牌"}
	if _, err := gbatis.Insert(ctx, e, e.Dialect(), u); err != nil {
		t.Fatalf("插入失败: %v", err)
	}
	// 盲索引是写库时计算的，不回写实体字段（回写明文反而不安全）
	var storedHash string
	if err := e.QueryRowContext(ctx, "SELECT token_hash FROM blind_users WHERE id = ?", u.ID).Scan(&storedHash); err != nil {
		t.Fatalf("查询盲索引列失败: %v", err)
	}
	if storedHash == "" {
		t.Fatal("盲索引列未写入")
	}
	if storedHash == u.Token {
		t.Error("盲索引不应等于明文")
	}

	// 用盲索引查询加密字段
	hash := gbatis.BlindIndex("aes", secret, "机密令牌")
	list, err := gbatis.FindBy[BlindUser](ctx, e, e.Dialect(), gbatis.Eq("token_hash", hash))
	if err != nil {
		t.Fatalf("盲索引查询失败: %v", err)
	}
	if len(list) != 1 {
		t.Errorf("盲索引查询未命中: %d", len(list))
	}
	// 读回的 Token 已解密
	if len(list) == 1 && list[0].Token != "机密令牌" {
		t.Errorf("解密结果错误: %q", list[0].Token)
	}

	// 错误的明文查不到
	bad := gbatis.BlindIndex("aes", secret, "错误令牌")
	list2, _ := gbatis.FindBy[BlindUser](ctx, e, e.Dialect(), gbatis.Eq("token_hash", bad))
	if len(list2) != 0 {
		t.Errorf("错误明文不应命中: %d", len(list2))
	}
}
