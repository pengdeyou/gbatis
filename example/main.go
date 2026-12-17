package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"gitee.com/gbatis/gbatis/v2"

	_ "modernc.org/sqlite" // 纯 Go SQLite 驱动（演示用，MySQL/PG 请换对应驱动）
)

// User 演示实体定义：标签名对齐 Java 生态标准（column / primaryKey / autoIncrement ...）。
type User struct {
	ID        uint      `gbatis:"column:id;primaryKey;autoIncrement"`
	Name      string    `gbatis:"column:name;size:100;notNull"`
	Email     string    `gbatis:"column:email;size:120;uniqueIndex"`
	Age       int       `gbatis:"column:age;default:0"`
	Status    int       `gbatis:"column:status;default:1"`
	CreatedAt time.Time `gbatis:"column:created_at;autoCreateTime"`
	UpdatedAt time.Time `gbatis:"column:updated_at;autoUpdateTime"`
}

// TableName 自定义表名（可选，默认推导为 users）。
func (u *User) TableName() string { return "app_users" }

func main() {
	ctx := context.Background()

	// 演示使用内存 SQLite，无需外部依赖
	engine, err := gbatis.Open("sqlite", "file:demo?mode=memory&cache=shared",
		gbatis.WithDialect(gbatis.SQLiteDialect{}))
	if err != nil {
		log.Fatal(err)
	}
	defer engine.Close()

	d := engine.Dialect()

	// 1) 建表
	m := gbatis.NewMigrator(engine)
	if err := m.CreateTable(ctx, &User{}); err != nil {
		log.Fatal(err)
	}
	exists, err := m.TableExists(ctx, &User{})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("✓ 建表完成:", exists)

	// 2) 插入（自增主键回填 + 自动时间戳）
	u := &User{Name: "张三", Email: "zhang@example.com", Age: 30, Status: 1}
	if _, err := gbatis.Insert(ctx, engine, d, u); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("✓ 插入完成: id=%d createdAt=%s\n", u.ID, u.CreatedAt.Format(time.RFC3339))

	// 3) 链式查询
	users, err := gbatis.NewQuery[User]().
		Where(gbatis.Eq("status", 1)).
		Where(gbatis.Gt("age", 18)).
		OrderBy("id", gbatis.Desc).
		Limit(10).
		Find(ctx, engine)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("✓ 查询到 %d 条记录\n", len(users))

	// 4) 分页
	page, err := gbatis.NewQuery[User]().Paginate(ctx, engine, 1, 20)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("✓ 分页: total=%d page=%d size=%d\n", page.Total, page.Page, page.Size)

	// 5) 更新
	u.Age = 31
	if _, err := gbatis.Update(ctx, engine, d, u); err != nil {
		log.Fatal(err)
	}
	got, ok, err := gbatis.Get[User](ctx, engine, d, u.ID)
	if err != nil || !ok {
		log.Fatalf("查询失败: ok=%v err=%v", ok, err)
	}
	fmt.Printf("✓ 更新完成: name=%s age=%d\n", got.Name, got.Age)

	// 6) 事务
	err = engine.TxFunc(ctx, func(tx *gbatis.Tx) error {
		_, err := gbatis.Insert(ctx, tx, d, &User{Name: "事务用户", Age: 20})
		return err
	})
	if err != nil {
		log.Fatal(err)
	}
	cnt, _ := gbatis.CountBy[User](ctx, engine, d)
	fmt.Printf("✓ 事务提交完成，总记录数 %d\n", cnt)

	// 7) 条件更新与删除
	n, err := gbatis.UpdateWhere(ctx, engine, d, "app_users",
		map[string]any{"status": 2}, gbatis.Eq("name", "事务用户"))
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("✓ 条件更新 %d 行\n", n)

	if _, err := gbatis.DeleteWhere(ctx, engine, d, "app_users", gbatis.Eq("status", 2)); err != nil {
		log.Fatal(err)
	}
	cnt, _ = gbatis.CountBy[User](ctx, engine, d)
	fmt.Printf("✓ 条件删除完成，剩余 %d 条\n", cnt)
}
