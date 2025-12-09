//go:build ignore

package main

import (
	"fmt"
	"log"
	"time"

	"gitee.com/gobatis/gobatis"
	"gitee.com/gobatis/gobatis/baseMapper"
	"gitee.com/gobatis/gobatis/driver/sqlite"
	"gitee.com/gobatis/gobatis/metadata"
)

// User 用户模型
type User struct {
	ID        uint      `gobatis:"primaryKey;column:id"`
	Name      string    `gobatis:"column:name;size:100"`
	Email     string    `gobatis:"column:email;size:100;uniqueIndex"`
	Age       int       `gobatis:"column:age"`
	Status    int       `gobatis:"column:status;default:1"`
	City      string    `gobatis:"column:city;size:50"`
	CreatedAt time.Time `gobatis:"column:created_at;autoCreateTime"`
	UpdatedAt time.Time `gobatis:"column:updated_at;autoUpdateTime"`
}

func main() {
	fmt.Println("=== GoBatis QueryWrapper 功能演示 ===")
	
	// 1. 连接数据库
	fmt.Println("\n1. 连接数据库...")
	db, err := gobatis.Open(sqlite.Open("file::memory:?cache=shared"), &gobatis.Config{})
	if err != nil {
		log.Fatal("Failed to connect database:", err)
	}
	defer db.Close()

	// 自动迁移
	if err := db.AutoMigrate(&User{}); err != nil {
		log.Fatal("Failed to migrate:", err)
	}
	fmt.Println("✓ 数据库连接和表创建成功")

	// 2. 初始化数据
	fmt.Println("\n2. 初始化测试数据...")
	initTestData(db)

	// 3. 初始化 BaseMapper
	baseMapper.Init(db)
	userMapper := baseMapper.Mapper[User]{}
	fmt.Println("✓ BaseMapper 初始化完成")

	// 4. QueryWrapper 基础功能演示
	fmt.Println("\n3. QueryWrapper 基础功能演示...")
	demonstrateBasicQueries(userMapper)

	// 5. 复杂查询演示
	fmt.Println("\n4. 复杂查询演示...")
	demonstrateComplexQueries(userMapper)

	// 6. Lambda QueryWrapper 演示
	fmt.Println("\n5. Lambda QueryWrapper 演示...")
	demonstrateLambdaQueries(userMapper)

	// 7. 分页查询演示
	fmt.Println("\n6. 分页查询演示...")
	demonstratePagination(userMapper)

	fmt.Println("\n=== 演示完成 ===")
}

func initTestData(db *gobatis.DB) {
	users := []*User{
		{Name: "张三", Email: "zhangsan@example.com", Age: 25, City: "北京"},
		{Name: "李四", Email: "lisi@example.com", Age: 30, City: "上海"},
		{Name: "王五", Email: "wangwu@example.com", Age: 28, City: "北京"},
		{Name: "赵六", Email: "zhaoliu@example.com", Age: 35, City: "广州"},
		{Name: "钱七", Email: "qianqi@example.com", Age: 22, City: "深圳"},
		{Name: "孙八", Email: "sunba@example.com", Age: 40, City: "上海"},
		{Name: "周九", Email: "zhoujiu@example.com", Age: 26, City: "北京"},
		{Name: "吴十", Email: "wushi@example.com", Age: 32, City: "广州"},
	}
	
	for _, user := range users {
		if err := db.Create(user).Error; err != nil {
			log.Printf("Failed to create user %s: %v", user.Name, err)
		}
	}
	fmt.Printf("✓ 创建了 %d 个测试用户\n", len(users))
}

func demonstrateBasicQueries(userMapper baseMapper.Mapper[User]) {
	// 示例1：等于查询
	fmt.Println("  - 等于查询 (name = '张三'):")
	q, _ := userMapper.QueryWrapper()
	q.Eq("name", "张三")
	users, db := userMapper.SelectList(q)
	if db.Error == nil {
		fmt.Printf("    找到 %d 个用户\n", len(users))
		for _, user := range users {
			fmt.Printf("    * %s (%s) - %d岁 - %s\n", user.Name, user.Email, user.Age, user.City)
		}
	}

	// 示例2：大于查询
	fmt.Println("  - 大于查询 (age > 30):")
	q, _ = userMapper.QueryWrapper()
	q.Gt("age", 30)
	users, db = userMapper.SelectList(q)
	if db.Error == nil {
		fmt.Printf("    找到 %d 个年龄大于30的用户\n", len(users))
		for _, user := range users {
			fmt.Printf("    * %s - %d岁\n", user.Name, user.Age)
		}
	}

	// 示例3：IN查询
	fmt.Println("  - IN查询 (city IN ['北京', '上海']):")
	q, _ = userMapper.QueryWrapper()
	q.In("city", []string{"北京", "上海"})
	users, db = userMapper.SelectList(q)
	if db.Error == nil {
		fmt.Printf("    找到 %d 个北京或上海的用户\n", len(users))
		for _, user := range users {
			fmt.Printf("    * %s - %s\n", user.Name, user.City)
		}
	}

	// 示例4：模糊查询
	fmt.Println("  - 模糊查询 (name LIKE '%张%'):")
	q, _ = userMapper.QueryWrapper()
	q.Like("name", "张")
	users, db = userMapper.SelectList(q)
	if db.Error == nil {
		fmt.Printf("    找到 %d 个名字包含'张'的用户\n", len(users))
		for _, user := range users {
			fmt.Printf("    * %s\n", user.Name)
		}
	}

	// 示例5：BETWEEN查询
	fmt.Println("  - BETWEEN查询 (age BETWEEN 25 AND 35):")
	q, _ = userMapper.QueryWrapper()
	q.Between("age", 25, 35)
	users, db = userMapper.SelectList(q)
	if db.Error == nil {
		fmt.Printf("    找到 %d 个年龄在25-35岁之间的用户\n", len(users))
		for _, user := range users {
			fmt.Printf("    * %s - %d岁\n", user.Name, user.Age)
		}
	}
}

func demonstrateComplexQueries(userMapper baseMapper.Mapper[User]) {
	// 示例1：AND嵌套
	fmt.Println("  - AND嵌套查询 (status = 1 AND age > 25 AND age < 35):")
	q, _ := userMapper.QueryWrapper()
	q.Eq("status", 1).And(func(q *baseMapper.QueryCond[User]) {
		q.Gt("age", 25).Lt("age", 35)
	})
	users, db := userMapper.SelectList(q)
	if db.Error == nil {
		fmt.Printf("    找到 %d 个符合条件的用户\n", len(users))
		for _, user := range users {
			fmt.Printf("    * %s - %d岁\n", user.Name, user.Age)
		}
	}

	// 示例2：OR嵌套
	fmt.Println("  - OR嵌套查询 (city = '北京' OR city = '上海'):")
	q, _ = userMapper.QueryWrapper()
	q.Eq("city", "北京").Or(func(q *baseMapper.QueryCond[User]) {
		q.Eq("city", "上海")
	})
	users, db = userMapper.SelectList(q)
	if db.Error == nil {
		fmt.Printf("    找到 %d 个北京或上海的用户\n", len(users))
		for _, user := range users {
			fmt.Printf("    * %s - %s\n", user.Name, user.City)
		}
	}

	// 示例3：排序和限制
	fmt.Println("  - 排序和限制查询 (按年龄降序，取前3名):")
	q, _ = userMapper.QueryWrapper()
	q.OrderByDesc("age").Limit(3)
	users, db = userMapper.SelectList(q)
	if db.Error == nil {
		fmt.Printf("    年龄最大的前3名用户:\n")
		for i, user := range users {
			fmt.Printf("    %d. %s - %d岁\n", i+1, user.Name, user.Age)
		}
	}

	// 示例4：字段选择
	fmt.Println("  - 字段选择查询 (只选择name, age, city字段):")
	q, _ = userMapper.QueryWrapper()
	q.Select("name", "age", "city").Eq("status", 1)
	users, db = userMapper.SelectList(q)
	if db.Error == nil {
		fmt.Printf("    选择了 %d 个用户的特定字段\n", len(users))
		for _, user := range users {
			// Email字段应该为空，因为没有选择
			fmt.Printf("    * %s - %d岁 - %s (Email: %s)\n", 
				user.Name, user.Age, user.City, 
				func() string { if user.Email == "" { return "(未选择)" }; return user.Email }())
		}
	}

	// 示例5：统计查询
	fmt.Println("  - 统计查询:")
	q, _ = userMapper.QueryWrapper()
	count, db := userMapper.SelectCount(q)
	if db.Error == nil {
		fmt.Printf("    总用户数: %d\n", count)
	}

	q, _ = userMapper.QueryWrapper()
	q.Gt("age", 30)
	count, db = userMapper.SelectCount(q)
	if db.Error == nil {
		fmt.Printf("    年龄大于30的用户数: %d\n", count)
	}
}

func demonstrateLambdaQueries(userMapper baseMapper.Mapper[User]) {
	// 示例1：基础Lambda查询
	fmt.Println("  - Lambda查询 (age > 25, name LIKE '%张%'):")
	lambda, _ := baseMapper.LambdaQuery[User]()
	query := lambda.
		Gt(func(u *User) int { return u.Age }, 25).
		Like(func(u *User) string { return u.Name }, "张").
		OrderByDesc(func(u *User) int { return u.Age })

	users, db := userMapper.SelectList(query.GetQueryCond())
	if db.Error == nil {
		fmt.Printf("    找到 %d 个符合Lambda查询条件的用户\n", len(users))
		for _, user := range users {
			fmt.Printf("    * %s - %d岁\n", user.Name, user.Age)
		}
	}

	// 示例2：多字段Lambda查询
	fmt.Println("  - 多字段Lambda查询 (city IN ['北京', '上海'], age > 25):")
	lambda, _ = baseMapper.LambdaQuery[User]()
	query = lambda.
		In(func(u *User) string { return u.City }, []string{"北京", "上海"}).
		Gt(func(u *User) int { return u.Age }, 25).
		OrderByAsc(func(u *User) string { return u.Name }).
		OrderByDesc(func(u *User) int { return u.Age })

	users, db = userMapper.SelectList(query.GetQueryCond())
	if db.Error == nil {
		fmt.Printf("    找到 %d 个符合复杂Lambda查询条件的用户\n", len(users))
		for _, user := range users {
			fmt.Printf("    * %s - %d岁 - %s\n", user.Name, user.Age, user.City)
		}
	}

	// 示例3：Lambda字段选择
	fmt.Println("  - Lambda字段选择 (只选择name和age):")
	lambda, _ = baseMapper.LambdaQuery[User]()
	query = lambda.
		Select(func(u *User) string { return u.Name }, func(u *User) int { return u.Age }).
		Gt(func(u *User) int { return u.Age }, 25)

	users, db = userMapper.SelectList(query.GetQueryCond())
	if db.Error == nil {
		fmt.Printf("    使用Lambda选择了 %d 个用户的name和age字段\n", len(users))
		for _, user := range users {
			fmt.Printf("    * %s - %d岁 (Email: %s)\n", 
				user.Name, user.Age, 
				func() string { if user.Email == "" { return "(未选择)" }; return user.Email }())
		}
	}
}

func demonstratePagination(userMapper baseMapper.Mapper[User]) {
	// 示例1：基础分页
	fmt.Println("  - 基础分页查询 (第1页，每页3条记录):")
	page := &metadata.Page[User]{
		Current: 1,
		Size:    3,
	}
	
	q, _ := userMapper.QueryWrapper()
	q.OrderByAsc("age")
	
	resultPage, db := userMapper.SelectPage(page, q)
	if db.Error == nil {
		fmt.Printf("    当前页: %d\n", resultPage.Current)
		fmt.Printf("    每页大小: %d\n", resultPage.Size)
		fmt.Printf("    总记录数: %d\n", resultPage.Total)
		fmt.Printf("    当前页记录:\n")
		for i, user := range resultPage.Records {
			fmt.Printf("      %d. %s - %d岁 - %s\n", i+1, user.Name, user.Age, user.City)
		}
	}

	// 示例2：带条件的分页
	fmt.Println("  - 带条件的分页查询 (北京用户，第1页，每页2条记录):")
	page = &metadata.Page[User]{
		Current: 1,
		Size:    2,
	}
	
	q, _ = userMapper.QueryWrapper()
	q.Eq("city", "北京").OrderByDesc("age")
	
	resultPage, db = userMapper.SelectPage(page, q)
	if db.Error == nil {
		fmt.Printf("    北京用户分页查询:\n")
		fmt.Printf("    当前页: %d, 总页数: %d\n", 
			resultPage.Current, 
			(resultPage.Total+int64(resultPage.Size)-1)/int64(resultPage.Size))
		fmt.Printf("    当前页记录:\n")
		for i, user := range resultPage.Records {
			fmt.Printf("      %d. %s - %d岁\n", i+1, user.Name, user.Age)
		}
	}
}