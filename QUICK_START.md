# GoBatis 快速开始指南

## 📋 前提条件

- Go 1.21 或更高版本
- 一个支持的数据库（MySQL、PostgreSQL、SQLite、SQL Server 等）

## ⚡ 5分钟快速上手

### 第一步：安装 GoBatis

```bash
go get gitee.com/gobatis/gobatis
```

### 第二步：创建 Go 项目

```bash
mkdir my-gobatis-project
cd my-gobatis-project
go mod init my-gobatis-project
```

### 第三步：创建模型和主程序

创建 `models/user.go`：

```go
package models

import "time"

type User struct {
    ID        uint      `gobatis:"primaryKey;column:id"`
    Name      string    `gobatis:"column:name;size:100"`
    Email     string    `gobatis:"column:email;size:100;uniqueIndex"`
    Age       int       `gobatis:"column:age"`
    Status    int       `gobatis:"column:status;default:1"`
    CreatedAt time.Time `gobatis:"column:created_at;autoCreateTime"`
    UpdatedAt time.Time `gobatis:"column:updated_at;autoUpdateTime"`
}
```

创建 `main.go`：

```go
package main

import (
    "fmt"
    "log"

    "gitee.com/gobatis/gobatis"
    "gitee.com/gobatis/gobatis/baseMapper"
    "gitee.com/gobatis/gobatis/driver/sqlite"
    "my-gobatis-project/models"
)

func main() {
    // 1. 连接数据库（使用内存 SQLite 进行演示）
    db, err := gobatis.Open(sqlite.Open("file::memory:?cache=shared"), &gobatis.Config{})
    if err != nil {
        log.Fatal("Failed to connect database:", err)
    }
    defer db.Close()

    // 2. 自动迁移
    if err := db.AutoMigrate(&models.User{}); err != nil {
        log.Fatal("Failed to migrate:", err)
    }

    // 3. 初始化 BaseMapper
    baseMapper.Init(db)
    userMapper := baseMapper.Mapper[models.User]{}

    // 4. 创建用户
    user := models.User{
        Name:  "张三",
        Email: "zhangsan@example.com",
        Age:   25,
    }
    result := userMapper.Insert(&user)
    if result.Error != nil {
        log.Fatal("Failed to create user:", result.Error)
    }
    fmt.Printf("✅ 创建用户成功，ID: %d\n", user.ID)

    // 5. 查询用户
    foundUser, db := userMapper.SelectById(1)
    if db.Error != nil {
        log.Fatal("Failed to find user:", db.Error)
    }
    fmt.Printf("✅ 查询用户: %+v\n", foundUser)

    // 6. 使用 QueryWrapper 查询
    q, _ := userMapper.QueryWrapper()
    q.Gt("age", 20).OrderByDesc("created_at")
    users, db := userMapper.SelectList(q)
    if db.Error != nil {
        log.Fatal("Failed to query users:", db.Error)
    }
    fmt.Printf("✅ 查询到 %d 个年龄大于20岁的用户\n", len(users))

    // 7. 使用 Lambda 查询
    lambda, _ := baseMapper.LambdaQuery[models.User]()
    query := lambda.
        Like(func(u *models.User) string { return u.Email }, "@example.com").
        OrderByAsc(func(u *models.User) string { return u.Name })

    users, db = userMapper.SelectList(query.GetQueryCond())
    if db.Error != nil {
        log.Fatal("Failed to query with lambda:", db.Error)
    }
    fmt.Printf("✅ Lambda 查询到 %d 个用户\n", len(users))

    fmt.Println("🎉 快速开始完成！")
}
```

### 第四步：运行程序

```bash
go run main.go
```

预期输出：
```
✅ 创建用户成功，ID: 1
✅ 查询用户: &{ID:1 Name:张三 Email:zhangsan@example.com Age:25 Status:1 CreatedAt:... UpdatedAt:...}
✅ 查询到 1 个年龄大于20岁的用户
✅ Lambda 查询到 1 个用户
🎉 快速开始完成！
```

## 🗄️ 支持的数据库

### MySQL

```go
import "gitee.com/gobatis/gobatis/driver/mysql"

db, err := gobatis.Open(mysql.Open("user:password@tcp(localhost:3306)/dbname?charset=utf8&parseTime=True&loc=Local"), &gobatis.Config{})
```

### PostgreSQL

```go
import "gitee.com/gobatis/gobatis/driver/postgres"

db, err := gobatis.Open(postgres.Open("host=localhost user=gobatis password=gobatis dbname=gobatis port=9920 sslmode=disable TimeZone=Asia/Shanghai"), &gobatis.Config{})
```

### SQLite

```go
import "gitee.com/gobatis/gobatis/driver/sqlite"

// 内存数据库
db, err := gobatis.Open(sqlite.Open("file::memory:?cache=shared"), &gobatis.Config{})

// 文件数据库
db, err := gobatis.Open(sqlite.Open("test.db"), &gobatis.Config{})
```

### SQL Server

```go
import "gitee.com/gobatis/gobatis/driver/sqlserver"

db, err := gobatis.Open(sqlserver.Open("sqlserver://user:password@localhost:1433?database=dbname"), &gobatis.Config{})
```

## 🔧 常用操作

### 基础 CRUD

```go
// 新增
user := models.User{Name: "李四", Email: "lisi@example.com", Age: 30}
result := userMapper.Insert(&user)

// 批量新增
users := []*models.User{
    {Name: "王五", Email: "wangwu@example.com", Age: 28},
    {Name: "赵六", Email: "zhaoliu@example.com", Age: 35},
}
result = userMapper.InsertBatch(users)

// 根据ID查询
foundUser, db := userMapper.SelectById(1)

// 条件查询
q, _ := userMapper.QueryWrapper()
q.Eq("name", "张三").Gt("age", 25)
users, db := userMapper.SelectList(q)

// 更新
user.Name = "张三更新"
result = userMapper.UpdateById(&user)

// 删除
result = userMapper.DeleteById(1)
```

### 复杂查询

```go
// 复杂条件查询
q, _ := userMapper.QueryWrapper()
q.In("city", []string{"北京", "上海"}).
  And(func(q *baseMapper.QueryCond[models.User]) {
      q.Between("age", 25, 35).Eq("status", 1)
  }).
  OrderByDesc("created_at").
  Limit(10)

users, _ := userMapper.SelectList(q)

// 分页查询
import "gitee.com/gobatis/gobatis/metadata"

page := &metadata.Page[models.User]{
    Current: 1,
    Size:    10,
}
resultPage, _ := userMapper.SelectPage(page, q)
fmt.Printf("总记录数: %d, 当前页记录数: %d\n", resultPage.Total, len(resultPage.Records))
```

### Lambda 类型安全查询

```go
// 类型安全的字段访问
lambda, _ := baseMapper.LambdaQuery[models.User]()
query := lambda.
    Gt(func(u *models.User) int { return u.Age }, 25).
    Like(func(u *models.User) string { return u.Email }, "@example.com").
    OrderByDesc(func(u *models.User) int { return u.Age }).
    OrderByAsc(func(u *models.User) string { return u.Name })

users, _ := userMapper.SelectList(query.GetQueryCond())
```

## 🧪 测试

创建 `main_test.go`：

```go
package main

import (
    "testing"

    "gitee.com/gobatis/gobatis"
    "gitee.com/gobatis/gobatis/baseMapper"
    "gitee.com/gobatis/gobatis/driver/sqlite"
    "my-gobatis-project/models"
)

func TestUserOperations(t *testing.T) {
    // 设置测试数据库
    db, err := gobatis.Open(sqlite.Open(":memory:"), &gobatis.Config{})
    if err != nil {
        t.Fatalf("Failed to connect database: %v", err)
    }
    defer db.Close()

    if err := db.AutoMigrate(&models.User{}); err != nil {
        t.Fatalf("Failed to migrate: %v", err)
    }

    baseMapper.Init(db)
    userMapper := baseMapper.Mapper[models.User]{}

    // 测试创建用户
    user := models.User{
        Name:  "测试用户",
        Email: "test@example.com",
        Age:   25,
    }
    
    result := userMapper.Insert(&user)
    if result.Error != nil {
        t.Errorf("Failed to create user: %v", result.Error)
    }

    // 测试查询用户
    foundUser, db := userMapper.SelectById(user.ID)
    if db.Error != nil {
        t.Errorf("Failed to find user: %v", db.Error)
    }
    
    if foundUser.Name != user.Name {
        t.Errorf("Expected name %s, got %s", user.Name, foundUser.Name)
    }

    // 测试条件查询
    q, _ := userMapper.QueryWrapper()
    q.Eq("email", "test@example.com")
    users, db := userMapper.SelectList(q)
    if db.Error != nil {
        t.Errorf("Failed to query users: %v", db.Error)
    }
    
    if len(users) != 1 {
        t.Errorf("Expected 1 user, got %d", len(users))
    }
}

func TestLambdaQuery(t *testing.T) {
    db, err := gobatis.Open(sqlite.Open(":memory:"), &gobatis.Config{})
    if err != nil {
        t.Fatalf("Failed to connect database: %v", err)
    }
    defer db.Close()

    if err := db.AutoMigrate(&models.User{}); err != nil {
        t.Fatalf("Failed to migrate: %v", err)
    }

    baseMapper.Init(db)
    userMapper := baseMapper.Mapper[models.User]{}

    // 创建测试数据
    users := []*models.User{
        {Name: "用户1", Email: "user1@example.com", Age: 25},
        {Name: "用户2", Email: "user2@example.com", Age: 30},
        {Name: "用户3", Email: "user3@example.com", Age: 35},
    }
    
    userMapper.InsertBatch(users)

    // 使用 Lambda 查询
    lambda, _ := baseMapper.LambdaQuery[models.User]()
    query := lambda.
        Gt(func(u *models.User) int { return u.Age }, 25).
        OrderByAsc(func(u *models.User) int { return u.Age })

    results, db := userMapper.SelectList(query.GetQueryCond())
    if db.Error != nil {
        t.Errorf("Failed to execute lambda query: %v", db.Error)
    }
    
    if len(results) != 2 {
        t.Errorf("Expected 2 users with age > 25, got %d", len(results))
    }
}
```

运行测试：

```bash
go test -v
```

## 📚 更多文档

- **[完整使用指南](USAGE.md)** - 详细的使用说明
- **[QueryWrapper 指南](QUERY_WRAPPER_GUIDE.md)** - QueryWrapper 详细使用方法
- **[功能对比总结](QUERY_WRAPPER_SUMMARY.md)** - 与 MyBatis Plus 的功能对比
- **[API 文档](https://pkg.go.dev/gitee.com/gobatis/gobatis)** - 完整的 API 参考

## 🤔 常见问题

### Q: 如何处理数据库连接池？

A: GoBatis 使用 Go 的标准 database/sql 包，可以通过以下方式配置：

```go
sqlDB, err := db.DB()
if err != nil {
    log.Fatal(err)
}

// 设置连接池参数
sqlDB.SetMaxIdleConns(10)    // 最大空闲连接数
sqlDB.SetMaxOpenConns(100)   // 最大连接数
sqlDB.SetConnMaxLifetime(time.Hour) // 连接最大生存时间
```

### Q: 如何执行原生 SQL？

A: GoBatis 支持原生 SQL 查询：

```go
// 查询
var results []struct {
    Name  string
    Count int64
}
db.Raw("SELECT name, COUNT(*) as count FROM users GROUP BY name").Scan(&results)

// 执行
result := db.Exec("UPDATE users SET status = 1 WHERE age > ?", 18)
```

### Q: 如何处理事务？

A: GoBatis 提供完整的事务支持：

```go
// 自动事务
err := db.Transaction(func(tx *gobatis.DB) error {
    // 在事务中执行操作
    if err := tx.Create(&user).Error; err != nil {
        return err // 自动回滚
    }
    return nil // 自动提交
})

// 手动事务
tx := db.Begin()
// ... 执行操作
tx.Commit() // 或 tx.Rollback()
```

### Q: 如何进行关联查询？

A: 使用 Preload 进行关联查询：

```go
// 预加载单个关联
db.Preload("Orders").Find(&users)

// 预加载多个关联
db.Preload("Orders").Preload("Profile").Find(&users)

// 带条件的预加载
db.Preload("Orders", "amount > ?", 100).Find(&users)
```

## 🎉 下一步

恭喜你完成了快速开始！接下来你可以：

1. 📖 阅读 [完整使用指南](USAGE.md) 了解更多功能
2. 🔧 查看 [QueryWrapper 指南](QUERY_WRAPPER_GUIDE.md) 学习高级查询
3. 🧪 浏览 [测试用例](../tests/) 学习最佳实践
4. 🏗️ 开始构建你的项目！

如果遇到问题，请查看 [常见问题](https://github.com/go-gobatis/gobatis/issues) 或提交新的 Issue。