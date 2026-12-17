package orm_test

import (
	"context"
	"testing"

	"gitee.com/gbatis/gbatis/v2"

	_ "modernc.org/sqlite"
)

// LogicUser 是逻辑删除测试实体。
type LogicUser struct {
	ID      uint   `gbatis:"column:id;primaryKey;autoIncrement"`
	Name    string `gbatis:"column:name;size:100"`
	Deleted int    `gbatis:"column:deleted;softDelete"`
}

// newLogicEngine 创建逻辑删除测试引擎。
func newLogicEngine(t *testing.T) *gbatis.Engine {
	t.Helper()
	e, err := gbatis.Open("sqlite", "file:"+t.Name()+"?mode=memory&cache=shared",
		gbatis.WithDialect(gbatis.SQLiteDialect{}))
	if err != nil {
		t.Fatalf("打开引擎失败: %v", err)
	}
	t.Cleanup(func() { _ = e.Close() })
	if err := gbatis.NewMigrator(e).CreateTable(context.Background(), &LogicUser{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}
	return e
}

func TestLogicDelete_AutoSoftDelete(t *testing.T) {
	ctx := context.Background()
	e := newLogicEngine(t)

	u := &LogicUser{Name: "张三"}
	if _, err := gbatis.Insert(ctx, e, e.Dialect(), u); err != nil {
		t.Fatalf("插入失败: %v", err)
	}

	// DeleteBy 在有软删除字段时自动转成逻辑删除
	n, err := gbatis.DeleteBy(ctx, e, e.Dialect(), u)
	if err != nil {
		t.Fatalf("删除失败: %v", err)
	}
	if n != 1 {
		t.Errorf("删除行数错误: %d", n)
	}

	// 默认查询应查不到
	list, _ := gbatis.FindBy[LogicUser](ctx, e, e.Dialect())
	if len(list) != 0 {
		t.Errorf("逻辑删除后仍能查到: %d", len(list))
	}

	// 数据仍在库里（物理删除）
	var cnt int
	e.QueryRowContext(ctx, "SELECT COUNT(*) FROM logic_users").Scan(&cnt)
	if cnt != 1 {
		t.Errorf("逻辑删除不应物理删除数据，实际剩 %d 条", cnt)
	}

	// 忽略软删除可查到
	all, err := gbatis.NewQuery[LogicUser]().WithoutLogicDelete().Find(ctx, e)
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if len(all) != 1 {
		t.Errorf("忽略软删除应查到 1 条，实际 %d", len(all))
	}
}

func TestLogicDelete_PhysicalDelete(t *testing.T) {
	ctx := context.Background()
	e := newLogicEngine(t)

	u := &LogicUser{Name: "物理删除"}
	gbatis.Insert(ctx, e, e.Dialect(), u)

	n, err := gbatis.PhysicalDeleteBy(ctx, e, e.Dialect(), u)
	if err != nil {
		t.Fatalf("物理删除失败: %v", err)
	}
	if n != 1 {
		t.Errorf("物理删除行数错误: %d", n)
	}
	var cnt int
	e.QueryRowContext(ctx, "SELECT COUNT(*) FROM logic_users").Scan(&cnt)
	if cnt != 0 {
		t.Errorf("物理删除后应无数据，实际剩 %d 条", cnt)
	}
}

func TestLogicDelete_Restore(t *testing.T) {
	ctx := context.Background()
	e := newLogicEngine(t)

	u := &LogicUser{Name: "恢复"}
	gbatis.Insert(ctx, e, e.Dialect(), u)
	gbatis.DeleteBy(ctx, e, e.Dialect(), u)

	if _, err := gbatis.RestoreLogicBy(ctx, e, e.Dialect(), u); err != nil {
		t.Fatalf("恢复失败: %v", err)
	}
	list, _ := gbatis.FindBy[LogicUser](ctx, e, e.Dialect())
	if len(list) != 1 {
		t.Errorf("恢复后应能查到，实际 %d", len(list))
	}
}

func TestLogicDelete_GlobalConfig(t *testing.T) {
	ctx := context.Background()
	// 全局按列名指定逻辑删除字段，实体无需再写 softDelete 标签
	gbatis.SetLogicDeleteConfig(gbatis.LogicDeleteConfig{
		Field: "deleted", DeleteValue: 2, NotDeleteValue: 0,
	})
	defer gbatis.SetLogicDeleteConfig(gbatis.LogicDeleteConfig{})

	type GlobalUser struct {
		ID      uint   `gbatis:"column:id;primaryKey;autoIncrement"`
		Name    string `gbatis:"column:name;size:100"`
		Deleted int    `gbatis:"column:deleted"`
	}
	e, err := gbatis.Open("sqlite", "file:"+t.Name()+"?mode=memory&cache=shared",
		gbatis.WithDialect(gbatis.SQLiteDialect{}))
	if err != nil {
		t.Fatalf("打开引擎失败: %v", err)
	}
	defer e.Close()
	if err := gbatis.NewMigrator(e).CreateTable(ctx, &GlobalUser{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}

	u := &GlobalUser{Name: "全局配置"}
	gbatis.Insert(ctx, e, e.Dialect(), u)
	gbatis.DeleteBy(ctx, e, e.Dialect(), u)

	// 删除值应为 2
	var deleted int
	e.QueryRowContext(ctx, "SELECT deleted FROM global_users WHERE id = ?", u.ID).Scan(&deleted)
	if deleted != 2 {
		t.Errorf("删除值应为 2，实际 %d", deleted)
	}
}

func TestLogicDelete_AutoSwitch(t *testing.T) {
	ctx := context.Background()
	e := newLogicEngine(t)

	gbatis.SetAutoLogicDelete(false)
	defer gbatis.SetAutoLogicDelete(true)

	u := &LogicUser{Name: "物理模式"}
	gbatis.Insert(ctx, e, e.Dialect(), u)
	gbatis.DeleteBy(ctx, e, e.Dialect(), u)

	// 关闭自动逻辑删除 → 物理删除
	var cnt int
	e.QueryRowContext(ctx, "SELECT COUNT(*) FROM logic_users").Scan(&cnt)
	if cnt != 0 {
		t.Errorf("关闭自动逻辑删除后应物理删除，实际剩 %d 条", cnt)
	}
}

func TestSaveOrUpdateBatch(t *testing.T) {
	ctx := context.Background()
	e, err := gbatis.Open("sqlite", "file:"+t.Name()+"?mode=memory&cache=shared",
		gbatis.WithDialect(gbatis.SQLiteDialect{}))
	if err != nil {
		t.Fatalf("打开引擎失败: %v", err)
	}
	defer e.Close()
	if err := gbatis.NewMigrator(e).CreateTable(ctx, &LogicUser{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}

	// 第一次：全是新增
	items := []*LogicUser{{Name: "a"}, {Name: "b"}}
	n, err := gbatis.SaveOrUpdateBatch(ctx, e, e.Dialect(), &items)
	if err != nil {
		t.Fatalf("批量保存失败: %v", err)
	}
	if n != 2 {
		t.Errorf("批量保存行数错误: %d", n)
	}
	cnt, _ := gbatis.CountBy[LogicUser](ctx, e, e.Dialect())
	if cnt != 2 {
		t.Errorf("批量保存后记录数错误: %d", cnt)
	}

	// 第二次：带主键 → 走更新
	items[0].Name = "a改"
	n, err = gbatis.SaveOrUpdateBatch(ctx, e, e.Dialect(), &items)
	if err != nil {
		t.Fatalf("批量保存失败: %v", err)
	}
	if n != 2 {
		t.Errorf("批量保存行数错误: %d", n)
	}
	cnt, _ = gbatis.CountBy[LogicUser](ctx, e, e.Dialect())
	if cnt != 2 {
		t.Errorf("更新不应改变记录数，实际 %d", cnt)
	}
	got, _, _ := gbatis.Get[LogicUser](ctx, e, e.Dialect(), items[0].ID)
	if got == nil {
		t.Fatalf("按主键查询未命中（主键未回填: %d）", items[0].ID)
	}
	if got.Name != "a改" {
		t.Errorf("更新未生效: %+v", got)
	}
}
