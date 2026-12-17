package service_test

import (
	"context"
	"testing"

	"gitee.com/gbatis/gbatis/v2"

	_ "modernc.org/sqlite"
)

// User 是服务层测试实体。
type User struct {
	ID    uint   `gbatis:"column:id;primaryKey;autoIncrement"`
	Name  string `gbatis:"column:name;size:100"`
	City  string `gbatis:"column:city;size:50"`
	Age   int    `gbatis:"column:age"`
	Score int    `gbatis:"column:score"`
	Note  string `gbatis:"column:note"`
}

// newService 创建测试服务并初始化数据。
func newService(t *testing.T) (*gbatis.Service[User], *gbatis.Engine) {
	t.Helper()
	e, err := gbatis.Open("sqlite", "file:"+t.Name()+"?mode=memory&cache=shared",
		gbatis.WithDialect(gbatis.SQLiteDialect{}))
	if err != nil {
		t.Fatalf("打开引擎失败: %v", err)
	}
	t.Cleanup(func() { _ = e.Close() })
	if err := gbatis.NewMigrator(e).CreateTable(context.Background(), &User{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}
	svc := gbatis.NewService[User](e)

	ctx := context.Background()
	for _, u := range []*User{
		{Name: "张三", City: "深圳", Age: 20, Score: 90},
		{Name: "李四", City: "深圳", Age: 30, Score: 80},
		{Name: "王五", City: "广州", Age: 40, Score: 70},
	} {
		if _, err := svc.Save(ctx, u); err != nil {
			t.Fatalf("保存失败: %v", err)
		}
	}
	return svc, e
}

func TestService_List(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService(t)

	list, err := svc.List(ctx, gbatis.NewQueryWrapper[User]().Eq("city", "深圳"))
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if len(list) != 2 {
		t.Errorf("查询结果错误: %d", len(list))
	}

	// nil wrapper 应返回全部
	all, err := svc.List(ctx, nil)
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if len(all) != 3 {
		t.Errorf("无条件查询结果错误: %d", len(all))
	}
}

func TestService_GetById(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService(t)

	one, err := svc.GetById(ctx, 1)
	if err != nil {
		t.Fatalf("按主键查询失败: %v", err)
	}
	if one.Name != "张三" {
		t.Errorf("查询结果错误: %+v", one)
	}

	// 不存在应返回 ErrNoRows
	if _, err := svc.GetById(ctx, 999); err == nil {
		t.Error("未命中应返回错误")
	}
}

func TestService_GetOne(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService(t)

	one, err := svc.GetOne(ctx, gbatis.NewQueryWrapper[User]().Eq("name", "李四"))
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if one.Age != 30 {
		t.Errorf("查询结果错误: %+v", one)
	}

	// 未命中
	if _, err := svc.GetOne(ctx, gbatis.NewQueryWrapper[User]().Eq("name", "不存在")); err == nil {
		t.Error("未命中应返回错误")
	}
	// GetOneOrNil 未命中返回 nil
	got, err := svc.GetOneOrNil(ctx, gbatis.NewQueryWrapper[User]().Eq("name", "不存在"))
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if got != nil {
		t.Errorf("未命中应返回 nil: %+v", got)
	}
}

func TestService_CountExists(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService(t)

	cnt, err := svc.Count(ctx, gbatis.NewQueryWrapper[User]().Eq("city", "深圳"))
	if err != nil {
		t.Fatalf("统计失败: %v", err)
	}
	if cnt != 2 {
		t.Errorf("统计结果错误: %d", cnt)
	}

	ok, err := svc.Exists(ctx, gbatis.NewQueryWrapper[User]().Eq("name", "张三"))
	if err != nil {
		t.Fatalf("Exists 失败: %v", err)
	}
	if !ok {
		t.Error("Exists 应为 true")
	}
}

func TestService_ListByPage(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService(t)

	page, err := svc.ListByPage(ctx, gbatis.NewQueryWrapper[User]().OrderByAsc("id"), 1, 2)
	if err != nil {
		t.Fatalf("分页失败: %v", err)
	}
	if page.Total != 3 || len(page.Items) != 2 {
		t.Errorf("分页结果错误: total=%d len=%d", page.Total, len(page.Items))
	}
}

func TestService_SaveAndUpdate(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService(t)

	// 新增
	u := &User{Name: "赵六", City: "杭州", Age: 25}
	n, err := svc.Save(ctx, u)
	if err != nil {
		t.Fatalf("保存失败: %v", err)
	}
	if n != 1 {
		t.Errorf("保存行数错误: %d", n)
	}
	if u.ID == 0 {
		t.Error("主键未回填")
	}

	// UpdateById：只更新非零字段
	u.Score = 99
	if _, err := svc.UpdateById(ctx, u); err != nil {
		t.Fatalf("更新失败: %v", err)
	}
	got, err := svc.GetById(ctx, u.ID)
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if got.Score != 99 {
		t.Errorf("更新未生效: %+v", got)
	}
	if got.Name != "赵六" {
		t.Errorf("非更新字段被改动: %+v", got)
	}
}

func TestService_UpdateByCondition(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService(t)

	n, err := svc.Update(ctx,
		gbatis.NewQueryWrapper[User]().Eq("city", "深圳"),
		&User{Score: 50})
	if err != nil {
		t.Fatalf("条件更新失败: %v", err)
	}
	if n != 2 {
		t.Errorf("更新行数错误: %d", n)
	}
	cnt, _ := svc.Count(ctx, gbatis.NewQueryWrapper[User]().Eq("score", 50))
	if cnt != 2 {
		t.Errorf("条件更新未生效: %d", cnt)
	}
}

func TestService_SaveBatch(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService(t)

	items := []*User{{Name: "批量1"}, {Name: "批量2"}, {Name: "批量3"}}
	n, err := svc.SaveBatch(ctx, items)
	if err != nil {
		t.Fatalf("批量保存失败: %v", err)
	}
	if n != 3 {
		t.Errorf("批量保存行数错误: %d", n)
	}
	cnt, _ := svc.Count(ctx, nil)
	if cnt != 6 {
		t.Errorf("批量保存后记录数错误: %d", cnt)
	}
}

func TestService_Remove(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService(t)

	n, err := svc.Remove(ctx, gbatis.NewQueryWrapper[User]().Eq("city", "深圳"))
	if err != nil {
		t.Fatalf("删除失败: %v", err)
	}
	if n != 2 {
		t.Errorf("删除行数错误: %d", n)
	}

	// RemoveById
	n, err = svc.RemoveById(ctx, 3)
	if err != nil {
		t.Fatalf("按主键删除失败: %v", err)
	}
	if n != 1 {
		t.Errorf("按主键删除行数错误: %d", n)
	}
	cnt, _ := svc.Count(ctx, nil)
	if cnt != 0 {
		t.Errorf("删除后应无记录，实际 %d", cnt)
	}
}

func TestService_WithTransaction(t *testing.T) {
	ctx := context.Background()
	e, err := gbatis.Open("sqlite", "file:"+t.Name()+"?mode=memory&cache=shared",
		gbatis.WithDialect(gbatis.SQLiteDialect{}))
	if err != nil {
		t.Fatalf("打开引擎失败: %v", err)
	}
	defer e.Close()
	if err := gbatis.NewMigrator(e).CreateTable(ctx, &User{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}

	err = e.TxFunc(ctx, func(tx *gbatis.Tx) error {
		svc := gbatis.NewServiceWithTx[User](tx)
		if _, err := svc.Save(ctx, &User{Name: "事务内"}); err != nil {
			return err
		}
		cnt, err := svc.Count(ctx, nil)
		if err != nil {
			return err
		}
		if cnt != 1 {
			t.Errorf("事务内查询错误: %d", cnt)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("事务失败: %v", err)
	}

	svc := gbatis.NewService[User](e)
	cnt, _ := svc.Count(ctx, nil)
	if cnt != 1 {
		t.Errorf("事务提交后记录数错误: %d", cnt)
	}
}

func TestService_Meta(t *testing.T) {
	svc, _ := newService(t)
	if svc.Table() != "users" {
		t.Errorf("表名错误: %s", svc.Table())
	}
	if svc.Meta() == nil {
		t.Error("元数据不应为 nil")
	}
}
