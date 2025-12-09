package tests_test

import (
	"fmt"
	"log"
	"testing"
	"time"

	"gitee.com/gobatis/gobatis"
	"gitee.com/gobatis/gobatis/baseMapper"
	"gitee.com/gobatis/gobatis/driver/sqlite"
	"gitee.com/gobatis/gobatis/metadata"
)

// User 测试用户模型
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

var testDB *gobatis.DB
var userMapper baseMapper.Mapper[User]

func init() {
	// 创建内存数据库用于测试
	db, err := gobatis.Open(sqlite.Open("file::memory:?cache=shared"), &gobatis.Config{})
	if err != nil {
		log.Fatal("Failed to connect database:", err)
	}
	
	// 自动迁移
	if err := db.AutoMigrate(&User{}); err != nil {
		log.Fatal("Failed to migrate:", err)
	}
	
	// 初始化测试数据
	initTestData(db)
	
	testDB = db
	baseMapper.Init(db)
	userMapper = baseMapper.Mapper[User]{}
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
}

func TestQueryWrapper_BasicConditions(t *testing.T) {
	// 测试等于条件
	t.Run("Eq", func(t *testing.T) {
		q, _ := userMapper.QueryWrapper()
		q.Eq("name", "张三")
		
		users, db := userMapper.SelectList(q)
		if db.Error != nil {
			t.Fatalf("Query failed: %v", db.Error)
		}
		
		if len(users) != 1 || users[0].Name != "张三" {
			t.Errorf("Expected 1 user named 张三, got %d users", len(users))
		}
	})
	
	// 测试大于条件
	t.Run("Gt", func(t *testing.T) {
		q, _ := userMapper.QueryWrapper()
		q.Gt("age", 30)
		
		users, db := userMapper.SelectList(q)
		if db.Error != nil {
			t.Fatalf("Query failed: %v", db.Error)
		}
		
		for _, user := range users {
			if user.Age <= 30 {
				t.Errorf("User %s age %d should be > 30", user.Name, user.Age)
			}
		}
	})
	
	// 测试IN条件
	t.Run("In", func(t *testing.T) {
		q, _ := userMapper.QueryWrapper()
		q.In("city", []string{"北京", "上海"})
		
		users, db := userMapper.SelectList(q)
		if db.Error != nil {
			t.Fatalf("Query failed: %v", db.Error)
		}
		
		for _, user := range users {
			if user.City != "北京" && user.City != "上海" {
				t.Errorf("User %s city %s should be 北京 or 上海", user.Name, user.City)
			}
		}
	})
}

func TestQueryWrapper_LikeConditions(t *testing.T) {
	// 测试模糊查询
	t.Run("Like", func(t *testing.T) {
		q, _ := userMapper.QueryWrapper()
		q.Like("email", "@example.com")
		
		users, db := userMapper.SelectList(q)
		if db.Error != nil {
			t.Fatalf("Query failed: %v", db.Error)
		}
		
		// 所有用户的邮箱都应该包含@example.com
		for _, user := range users {
			if user.Email != "zhangsan@example.com" && 
			   user.Email != "lisi@example.com" && 
			   user.Email != "wangwu@example.com" && 
			   user.Email != "zhaoliu@example.com" && 
			   user.Email != "qianqi@example.com" && 
			   user.Email != "sunba@example.com" && 
			   user.Email != "zhoujiu@example.com" && 
			   user.Email != "wushi@example.com" {
				t.Errorf("User %s email %s should contain @example.com", user.Name, user.Email)
			}
		}
	})
	
	// 测试左模糊查询
	t.Run("LikeLeft", func(t *testing.T) {
		q, _ := userMapper.QueryWrapper()
		q.LikeLeft("name", "张")
		
		users, db := userMapper.SelectList(q)
		if db.Error != nil {
			t.Fatalf("Query failed: %v", db.Error)
		}
		
		for _, user := range users {
			if user.Name != "张三" {
				t.Errorf("User name %s should start with 张", user.Name)
			}
		}
	})
}

func TestQueryWrapper_OrderAndLimit(t *testing.T) {
	// 测试排序
	t.Run("OrderBy", func(t *testing.T) {
		q, _ := userMapper.QueryWrapper()
		q.OrderByDesc("age").OrderByAsc("name").Limit(3)
		
		users, db := userMapper.SelectList(q)
		if db.Error != nil {
			t.Fatalf("Query failed: %v", db.Error)
		}
		
		if len(users) > 3 {
			t.Errorf("Expected max 3 users, got %d", len(users))
		}
		
		// 验证年龄降序排列
		for i := 1; i < len(users); i++ {
			if users[i].Age > users[i-1].Age {
				t.Errorf("Age not in descending order: %d > %d", users[i].Age, users[i-1].Age)
			}
		}
	})
}

func TestQueryWrapper_NestedConditions(t *testing.T) {
	// 测试AND嵌套
	t.Run("AndNested", func(t *testing.T) {
		q, _ := userMapper.QueryWrapper()
		q.Eq("status", 1).And(func(q *baseMapper.QueryCond[User]) {
			q.Gt("age", 25).Lt("age", 35)
		})
		
		users, db := userMapper.SelectList(q)
		if db.Error != nil {
			t.Fatalf("Query failed: %v", db.Error)
		}
		
		for _, user := range users {
			if user.Status != 1 || user.Age <= 25 || user.Age >= 35 {
				t.Errorf("User %s doesn't meet the conditions: status=%d, age=%d", 
					user.Name, user.Status, user.Age)
			}
		}
	})
	
	// 测试OR嵌套
	t.Run("OrNested", func(t *testing.T) {
		q, _ := userMapper.QueryWrapper()
		q.Eq("city", "北京").Or(func(q *baseMapper.QueryCond[User]) {
			q.Eq("city", "上海")
		})
		
		users, db := userMapper.SelectList(q)
		if db.Error != nil {
			t.Fatalf("Query failed: %v", db.Error)
		}
		
		for _, user := range users {
			if user.City != "北京" && user.City != "上海" {
				t.Errorf("User %s city %s should be 北京 or 上海", user.Name, user.City)
			}
		}
	})
}

func TestQueryWrapper_Pagination(t *testing.T) {
	page := &metadata.Page[User]{
		Current: 1,
		Size:    3,
	}
	
	q, _ := userMapper.QueryWrapper()
	q.OrderByAsc("age")
	
	resultPage, db := userMapper.SelectPage(page, q)
	if db.Error != nil {
		t.Fatalf("Pagination failed: %v", db.Error)
	}
	
	if len(resultPage.Records) != 3 {
		t.Errorf("Expected 3 records in page, got %d", len(resultPage.Records))
	}
	
	if resultPage.Total != 8 {
		t.Errorf("Expected total 8 records, got %d", resultPage.Total)
	}
	
	// 验证分页记录按年龄升序排列
	for i := 1; i < len(resultPage.Records); i++ {
		if resultPage.Records[i].Age < resultPage.Records[i-1].Age {
			t.Errorf("Records not sorted by age ascending")
		}
	}
}

func TestQueryWrapper_SelectFields(t *testing.T) {
	// 测试字段选择
	t.Run("Select", func(t *testing.T) {
		q, _ := userMapper.QueryWrapper()
		q.Select("name", "age", "city").Eq("status", 1)
		
		users, db := userMapper.SelectList(q)
		if db.Error != nil {
			t.Fatalf("Query failed: %v", db.Error)
		}
		
		for _, user := range users {
			// 验证Email字段为空（因为我们没有选择它）
			if user.Email != "" {
				t.Errorf("Email field should be empty, got: %s", user.Email)
			}
		}
	})
}

func TestLambdaQueryWrapper_TypeSafe(t *testing.T) {
	// 测试Lambda查询的类型安全
	t.Run("LambdaQuery", func(t *testing.T) {
		lambda, _ := baseMapper.LambdaQuery[User]()
		
		query := lambda.
			Gt(func(u *User) int { return u.Age }, 25).
			Like(func(u *User) string { return u.Email }, "@example.com").
			OrderByDesc(func(u *User) int { return u.Age }).
			OrderByAsc(func(u *User) string { return u.Name })
		
		users, db := userMapper.SelectList(query.GetQueryCond())
		if db.Error != nil {
			t.Fatalf("Lambda query failed: %v", db.Error)
		}
		
		for _, user := range users {
			if user.Age <= 25 {
				t.Errorf("User %s age %d should be > 25", user.Name, user.Age)
			}
		}
		
		// 验证排序
		for i := 1; i < len(users); i++ {
			if users[i].Age > users[i-1].Age {
				t.Errorf("Users not sorted by age descending")
			}
			if users[i].Age == users[i-1].Age && users[i].Name < users[i-1].Name {
				t.Errorf("Users with same age not sorted by name ascending")
			}
		}
	})
}

func TestQueryWrapper_Examples(t *testing.T) {
	// 实际使用示例
	
	// 示例1：查询北京地区，年龄25-35岁之间的活跃用户
	fmt.Println("=== 示例1：北京地区，年龄25-35岁之间的活跃用户 ===")
	q1, _ := userMapper.QueryWrapper()
	q1.Eq("city", "北京").
		Between("age", 25, 35).
		Eq("status", 1).
		OrderByAsc("age")
	
	users1, db := userMapper.SelectList(q1)
	if db.Error != nil {
		t.Fatalf("Query failed: %v", db.Error)
	}
	
	for _, user := range users1 {
		fmt.Printf("- %s: %d岁, %s\n", user.Name, user.Age, user.City)
	}
	
	// 示例2：查询包含特定邮箱后缀的用户
	fmt.Println("\n=== 示例2：包含特定邮箱后缀的用户 ===")
	q2, _ := userMapper.QueryWrapper()
	q2.Like("email", "@example.com").
		OrderByDesc("created_at")
	
	users2, db := userMapper.SelectList(q2)
	if db.Error != nil {
		t.Fatalf("Query failed: %v", db.Error)
	}
	
	for _, user := range users2 {
		fmt.Printf("- %s: %s\n", user.Name, user.Email)
	}
	
	// 示例3：统计查询
	fmt.Println("\n=== 示例3：各城市用户数量 ===")
	cities := []string{"北京", "上海", "广州", "深圳"}
	for _, city := range cities {
		q3, _ := userMapper.QueryWrapper()
		q3.Eq("city", city)
		count, db := userMapper.SelectCount(q3)
		if db.Error != nil {
			t.Fatalf("Count query failed for city %s: %v", city, db.Error)
		}
		fmt.Printf("- %s: %d个用户\n", city, count)
	}
	
	// 示例4：Lambda查询
	fmt.Println("\n=== 示例4：Lambda查询 - 年龄大于平均年龄的用户 ===")
	
	// 先计算平均年龄
	qAvg, _ := userMapper.QueryWrapper()
	var avgAge float64
	testDB.Model(&User{}).Select("AVG(age) as avg_age").Scan(&avgAge)
	
	lambda, _ := baseMapper.LambdaQuery[User]()
	query := lambda.Gt(func(u *User) int { return u.Age }, int(avgAge)).
		OrderByDesc(func(u *User) int { return u.Age })
	
	users4, db := userMapper.SelectList(query.GetQueryCond())
	if db.Error != nil {
		t.Fatalf("Lambda query failed: %v", db.Error)
	}
	
	fmt.Printf("平均年龄: %.1f\n", avgAge)
	fmt.Println("年龄大于平均年龄的用户:")
	for _, user := range users4 {
		fmt.Printf("- %s: %d岁\n", user.Name, user.Age)
	}
}