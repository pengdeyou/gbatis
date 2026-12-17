package wrapper_test

import (
	"context"
	"testing"

	"gitee.com/gbatis/gbatis/v2"
	"gitee.com/gbatis/gbatis/v2/wrapper"

	_ "modernc.org/sqlite"
)

// User 是测试实体。
type User struct {
	ID    uint   `gbatis:"column:id;primaryKey;autoIncrement"`
	Name  string `gbatis:"column:name;size:100"`
	City  string `gbatis:"column:city;size:50"`
	Age   int    `gbatis:"column:age"`
	Score int    `gbatis:"column:score"`
	Email string `gbatis:"column:email;size:120"`
	Note  string `gbatis:"column:note"`
}

// newEngine 创建测试引擎。
func newEngine(t *testing.T) *gbatis.Engine {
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
	return e
}

// seed 写入测试数据。
func seed(t *testing.T, e *gbatis.Engine) {
	t.Helper()
	ctx := context.Background()
	users := []*User{
		{Name: "张三", City: "深圳", Age: 20, Score: 90, Email: "z@e.com"},
		{Name: "李四", City: "深圳", Age: 30, Score: 80, Email: "l@e.com"},
		{Name: "王五", City: "广州", Age: 40, Score: 70, Email: "w@e.com"},
	}
	for _, u := range users {
		if _, err := gbatis.Insert(ctx, e, e.Dialect(), u); err != nil {
			t.Fatalf("插入失败: %v", err)
		}
	}
}

func TestWrapper_QueryBasic(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t)
	seed(t, e)

	list, err := gbatis.NewQueryWrapper[User]().
		Eq("city", "深圳").
		OrderByDesc("age").
		Find(ctx, e)
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if len(list) != 2 || list[0].Name != "李四" {
		t.Errorf("查询结果错误: %+v", list)
	}
}

func TestWrapper_QueryConditions(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t)
	seed(t, e)

	cases := []struct {
		name string
		w    *gbatis.QueryWrapper[User]
		want int
	}{
		{"Eq", gbatis.NewQueryWrapper[User]().Eq("city", "深圳"), 2},
		{"Ne", gbatis.NewQueryWrapper[User]().Ne("city", "深圳"), 1},
		{"Gt", gbatis.NewQueryWrapper[User]().Gt("age", 25), 2},
		{"Ge", gbatis.NewQueryWrapper[User]().Ge("age", 30), 2},
		{"Lt", gbatis.NewQueryWrapper[User]().Lt("age", 30), 1},
		{"Le", gbatis.NewQueryWrapper[User]().Le("age", 30), 2},
		{"In", gbatis.NewQueryWrapper[User]().In("city", "深圳", "广州"), 3},
		{"NotIn", gbatis.NewQueryWrapper[User]().NotIn("city", "深圳"), 1},
		{"Between", gbatis.NewQueryWrapper[User]().Between("age", 20, 30), 2},
		{"NotBetween", gbatis.NewQueryWrapper[User]().NotBetween("age", 20, 30), 1},
		{"Like", gbatis.NewQueryWrapper[User]().Like("name", "%三%"), 1},
		{"NotLike", gbatis.NewQueryWrapper[User]().NotLike("name", "%三%"), 2},
		{"LikeLeft", gbatis.NewQueryWrapper[User]().LikeLeft("name", "三"), 1},
		{"LikeRight", gbatis.NewQueryWrapper[User]().LikeRight("name", "张"), 1},
		{"IsNull", gbatis.NewQueryWrapper[User]().IsNull("note"), 0},
		{"NotNull", gbatis.NewQueryWrapper[User]().NotNull("email"), 3},
		{"IsNullEmail", gbatis.NewQueryWrapper[User]().IsNull("email"), 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cnt, err := c.w.Count(ctx, e)
			if err != nil {
				t.Fatalf("统计失败: %v", err)
			}
			if cnt != int64(c.want) {
				t.Errorf("%s 期望 %d 条，实际 %d", c.name, c.want, cnt)
			}
		})
	}
}

func TestWrapper_QueryStructure(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t)
	seed(t, e)

	// 分组统计
	rows, err := gbatis.NewQueryWrapper[User]().
		Select("city", "COUNT(*)").
		GroupBy("city").
		OrderBy("city").
		Find(ctx, e)
	if err != nil {
		t.Fatalf("分组查询失败: %v", err)
	}
	if len(rows) != 2 {
		t.Errorf("分组结果错误: %+v", rows)
	}

	// 分页
	page, err := gbatis.NewQueryWrapper[User]().Paginate(ctx, e, 1, 2)
	if err != nil {
		t.Fatalf("分页失败: %v", err)
	}
	if page.Total != 3 || len(page.Items) != 2 {
		t.Errorf("分页结果错误: total=%d len=%d", page.Total, len(page.Items))
	}

	// Has 判断存在
	has, err := gbatis.NewQueryWrapper[User]().Eq("name", "张三").Has(ctx, e)
	if err != nil {
		t.Fatalf("Has 失败: %v", err)
	}
	if !has {
		t.Error("Has 应为 true")
	}

	// One 查询
	one, err := gbatis.NewQueryWrapper[User]().Eq("name", "张三").One(ctx, e)
	if err != nil {
		t.Fatalf("One 失败: %v", err)
	}
	if one.Age != 20 {
		t.Errorf("One 结果错误: %+v", one)
	}
}

func TestWrapper_LambdaFieldNames(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t)
	seed(t, e)

	// Lambda 模式用 Go 字段名
	list, err := gbatis.NewLambdaQuery[User]().
		Eq("City", "深圳").
		OrderByDesc("Age").
		Find(ctx, e)
	if err != nil {
		t.Fatalf("Lambda 查询失败: %v", err)
	}
	if len(list) != 2 || list[0].Name != "李四" {
		t.Errorf("Lambda 查询结果错误: %+v", list)
	}

	// 字段不存在应报错
	_, err = gbatis.NewLambdaQuery[User]().Eq("NotExist", "x").Count(ctx, e)
	if err == nil {
		t.Error("不存在的字段应报错")
	}
}

func TestWrapper_Update(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t)
	seed(t, e)

	n, err := gbatis.NewUpdateWrapper[User]().
		Set("city", "北京").
		Set("score", 100).
		Eq("name", "张三").
		Update(ctx, e, e.Dialect())
	if err != nil {
		t.Fatalf("更新失败: %v", err)
	}
	if n != 1 {
		t.Errorf("更新行数错误: %d", n)
	}

	got, err := gbatis.NewLambdaQuery[User]().Eq("Name", "张三").One(ctx, e)
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if got.City != "北京" || got.Score != 100 {
		t.Errorf("更新未生效: %+v", got)
	}
}

func TestWrapper_UpdateNoSet(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t)
	seed(t, e)

	_, err := gbatis.NewUpdateWrapper[User]().Eq("name", "张三").Update(ctx, e, e.Dialect())
	if err == nil {
		t.Error("没有 set 字段时更新应报错")
	}
}

func TestWrapper_LambdaUpdate(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t)
	seed(t, e)

	n, err := gbatis.NewLambdaUpdate[User]().
		Set("City", "杭州").
		Eq("Name", "李四").
		Update(ctx, e, e.Dialect())
	if err != nil {
		t.Fatalf("Lambda 更新失败: %v", err)
	}
	if n != 1 {
		t.Errorf("更新行数错误: %d", n)
	}
	got, _ := gbatis.NewLambdaQuery[User]().Eq("Name", "李四").One(ctx, e)
	if got.City != "杭州" {
		t.Errorf("更新未生效: %+v", got)
	}
}

func TestWrapper_Delete(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t)
	seed(t, e)

	n, err := gbatis.NewUpdateWrapper[User]().Eq("city", "深圳").Delete(ctx, e, e.Dialect())
	if err != nil {
		t.Fatalf("删除失败: %v", err)
	}
	if n != 2 {
		t.Errorf("删除行数错误: %d", n)
	}
	cnt, _ := gbatis.NewQueryWrapper[User]().Count(ctx, e)
	if cnt != 1 {
		t.Errorf("删除后应剩 1 条，实际 %d", cnt)
	}
}

func TestWrapper_OrAndExists(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t)
	seed(t, e)

	// OR 条件
	cnt, err := gbatis.NewQueryWrapper[User]().
		Eq("city", "深圳").
		Or(gbatis.Expr(gbatis.Eq("name", "王五"))).
		Count(ctx, e)
	if err != nil {
		t.Fatalf("OR 查询失败: %v", err)
	}
	if cnt != 3 {
		t.Errorf("OR 条件结果错误: %d", cnt)
	}

	// EXISTS 子查询
	cnt, err = gbatis.NewQueryWrapper[User]().
		Exists("SELECT 1 FROM users u2 WHERE u2.name = '张三'").
		Count(ctx, e)
	if err != nil {
		t.Fatalf("EXISTS 查询失败: %v", err)
	}
	if cnt != 3 {
		t.Errorf("EXISTS 结果错误: %d", cnt)
	}
}

func TestWrapper_ApplyAndLast(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t)
	seed(t, e)

	cnt, err := gbatis.NewQueryWrapper[User]().
		Apply("age > ?", 25).
		Count(ctx, e)
	if err != nil {
		t.Fatalf("Apply 查询失败: %v", err)
	}
	if cnt != 2 {
		t.Errorf("Apply 结果错误: %d", cnt)
	}
}

func TestWrapper_ToQuery(t *testing.T) {
	w := gbatis.NewQueryWrapper[User]().Eq("status", 1).OrderByDesc("id").Limit(5)
	q := w.ToQuery()
	sql, args := q.BuildSQL(gbatis.MySQLDialect{})
	if sql == "" || len(args) != 1 {
		t.Errorf("ToQuery 转换错误: %s %v", sql, args)
	}
}

func TestWrapper_Sets(t *testing.T) {
	w := gbatis.NewUpdateWrapper[User]().Set("a", 1).Set("b", 2)
	sets := w.Sets()
	if len(sets) != 2 || sets["a"] != 1 || sets["b"] != 2 {
		t.Errorf("Sets 错误: %v", sets)
	}
	// 重复 set 同一字段应覆盖而非追加
	w.Set("a", 3)
	if len(w.Sets()) != 2 {
		t.Errorf("重复 set 应覆盖: %v", w.Sets())
	}
}

var _ = wrapper.NewQueryWrapper[User]
