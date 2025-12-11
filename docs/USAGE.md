# GoBatis 使用说明文档

## 目录
1. [快速开始](#快速开始)
2. [连接数据库](#连接数据库)
3. [模型定义](#模型定义)
4. [基础操作](#基础操作)
5. [查询操作](#查询操作)
6. [更新操作](#更新操作)
7. [删除操作](#删除操作)
8. [分页查询](#分页查询)
9. [事务处理](#事务处理)
10. [BaseMapper 使用](#basemapper-使用)
11. [高级查询](#高级查询)
12. [Lambda 查询](#lambda-查询)

## 快速开始

### 安装
```bash
go get gitee.com/gbatis/gbatis
```

## 连接数据库

### 1. MySQL 数据库
```go
package main

import (
    "fmt"
    "gitee.com/gbatis/gbatis"
    "gitee.com/gbatis/gbatis/driver/mysql"
)

func main() {
    // 连接 MySQL
    db, err := gbatis.Open(mysql.Open("user:password@tcp(localhost:3306)/dbname?charset=utf8&parseTime=True&loc=Local"), &gbatis.Config{})
    if err != nil {
        panic("failed to connect database")
    }
    
    // 获取底层 sql.DB 对象进行配置
    sqlDB, err := db.DB()
    if err != nil {
        panic("failed to get sql.DB")
    }
    
    // 设置连接池
    sqlDB.SetMaxIdleConns(10)
    sqlDB.SetMaxOpenConns(100)
    
    defer sqlDB.Close()
    
    fmt.Println("Connected to MySQL successfully!")
}
```

### 2. PostgreSQL 数据库
```go
import (
    "gitee.com/gbatis/gbatis"
    "gitee.com/gbatis/gbatis/driver/postgres"
)

func connectPostgreSQL() {
    db, err := gbatis.Open(postgres.Open("host=localhost user=gbatis password=gbatis dbname=gbatis port=9920 sslmode=disable TimeZone=Asia/Shanghai"), &gbatis.Config{})
    if err != nil {
        panic("failed to connect database")
    }
    defer db.Close()
    
    fmt.Println("Connected to PostgreSQL successfully!")
}
```

### 3. SQLite 数据库
```go
import (
    "gitee.com/gbatis/gbatis"
    "gitee.com/gbatis/gbatis/driver/sqlite"
)

func connectSQLite() {
    db, err := gbatis.Open(sqlite.Open("test.db"), &gbatis.Config{})
    if err != nil {
        panic("failed to connect database")
    }
    defer db.Close()
    
    fmt.Println("Connected to SQLite successfully!")
}
```

## 模型定义

### 基础模型
``go
type User struct {
    // 使用 field: 定义数据库字段名（也可以继续使用 column: 保持向后兼容）
    ID        uint      `gbatis:"field:id;primaryKey"`
    Name      string    `gbatis:"field:name;size:100"`
    Email     string    `gbatis:"field:email;size:100;uniqueIndex"`
    Age       int       `gbatis:"field:age"`
    Status    int       `gbatis:"field:status;default:1"`
    CreatedAt time.Time `gbatis:"field:created_at;autoCreateTime"`
    UpdatedAt time.Time `gbatis:"field:updated_at;autoUpdateTime"`
}
```

### 字段标签说明

GoBatis 支持多种字段标签来定义模型属性：

| 标签 | 说明 | 示例 |
|------|------|------|
| `field` | 数据库字段名 | `gbatis:"field:user_name"` |
| `column` | 数据库字段名（向后兼容）| `gbatis:"column:user_name"` |
| `primaryKey` | 主键 | `gbatis:"field:id;primaryKey"` |
| `autoIncrement` | 自增字段 | `gbatis:"field:id;primaryKey;autoIncrement"` |
| `size` | 字段大小 | `gbatis:"field:name;size:100"` |
| `uniqueIndex` | 唯一索引 | `gbatis:"field:email;uniqueIndex"` |
| `index` | 普通索引 | `gbatis:"field:status;index"` |
| `default` | 默认值 | `gbatis:"field:status;default:1"` |
| `not null` | 非空约束 | `gbatis:"field:name;not null"` |
| `autoCreateTime` | 自动创建时间 | `gbatis:"field:created_at;autoCreateTime"` |
| `autoUpdateTime` | 自动更新时间 | `gbatis:"field:updated_at;autoUpdateTime"` |
| `-` | 忽略字段 | `gbatis:"-"` |

### 嵌套模型
``go
type Profile struct {
    ID       uint   `gbatis:"field:id;primaryKey"`
    UserID   uint   `gbatis:"field:user_id"`
    Phone    string `gbatis:"field:phone"`
    Address  string `gbatis:"field:address"`
}

type User struct {
    ID        uint      `gbatis:"field:id;primaryKey"`
    Name      string    `gbatis:"field:name"`
    Email     string    `gbatis:"field:email"`
    Profile   *Profile  `gbatis:"foreignKey:UserID"`
    CreatedAt time.Time `gbatis:"field:created_at;autoCreateTime"`
    UpdatedAt time.Time `gbatis:"field:updated_at;autoUpdateTime"`
}
```

### 关联关系

#### Belongs To
``go
type User struct {
    ID   uint   `gbatis:"field:id;primaryKey"`
    Name string `gbatis:"field:name"`
}

type Profile struct {
    ID     uint   `gbatis:"field:id;primaryKey"`
    UserID uint   `gbatis:"field:user_id"`
    User   User   `gbatis:"foreignKey:UserID"`
}
```

#### Has One
``go
type User struct {
    ID      uint    `gbatis:"field:id;primaryKey"`
    Name    string  `gbatis:"field:name"`
    Profile Profile `gbatis:"foreignKey:UserID"`
}

type Profile struct {
    ID     uint   `gbatis:"field:id;primaryKey"`
    UserID uint   `gbatis:"field:user_id;uniqueIndex"`
    Phone  string `gbatis:"field:phone"`
}
```

#### Has Many
``go
type User struct {
    ID    uint    `gbatis:"field:id;primaryKey"`
    Name  string  `gbatis:"field:name"`
    Books []Book  `gbatis:"foreignKey:UserID"`
}

type Book struct {
    ID     uint   `gbatis:"field:id;primaryKey"`
    Title  string `gbatis:"field:title"`
    UserID uint   `gbatis:"field:user_id"`
}
```

### 自动迁移
```go
// 自动创建表
err = db.AutoMigrate(&User{}, &Order{}, &Profile{})
if err != nil {
    panic("failed to migrate")
}
```

## 基础操作

### 1. 新增记录
```go
// 单条新增
user := User{
    Name:  "张三",
    Email: "zhangsan@example.com",
    Age:   25,
}

result := db.Create(&user)
if result.Error != nil {
    panic("failed to create user")
}

fmt.Printf("User created with ID: %d\n", user.ID)
fmt.Printf("Affected rows: %d\n", result.RowsAffected)
```

### 2. 批量新增
```go
// 批量新增
users := []User{
    {Name: "李四", Email: "lisi@example.com", Age: 30},
    {Name: "王五", Email: "wangwu@example.com", Age: 28},
}

result := db.CreateInBatches(&users, 100) // 每100条为一批
if result.Error != nil {
    panic("failed to create users")
}

fmt.Printf("Created %d users\n", result.RowsAffected)
```

### 3. 查询记录
```go
// 根据ID查询单条记录
var user User
result := db.First(&user, 1) // 查询ID为1的用户
if result.Error != nil {
    if errors.Is(result.Error, gbatis.ErrRecordNotFound) {
        fmt.Println("User not found")
    } else {
        panic("failed to get user")
    }
}

// 查询所有记录
var users []User
result = db.Find(&users)
if result.Error != nil {
    panic("failed to get users")
}

fmt.Printf("Found %d users\n", len(users))
```

### 4. 更新记录
```go
// 根据ID更新
result := db.Model(&User{}).Where("id = ?", 1).Updates(User{
    Name: "张三更新",
    Age:  26,
})

if result.Error != nil {
    panic("failed to update user")
}

fmt.Printf("Updated %d rows\n", result.RowsAffected)

// 更新指定字段
result = db.Model(&user).Update("age", 27)
if result.Error != nil {
    panic("failed to update user age")
}
```

### 5. 删除记录
```go
// 软删除（如果模型有软删除字段）
result := db.Delete(&User{}, 1)
if result.Error != nil {
    panic("failed to delete user")
}

// 永久删除
result = db.Unscoped().Delete(&User{}, 2)
if result.Error != nil {
    panic("failed to permanently delete user")
}
```

## 查询操作

### 基础查询
```go
// 条件查询
var users []User
result := db.Where("age > ?", 20).Find(&users)

// 多条件查询
result = db.Where("name = ? AND age > ?", "张三", 20).Find(&users)

// IN 查询
result = db.Where("name IN ?", []string{"张三", "李四", "王五"}).Find(&users)

// LIKE 查询
result = db.Where("name LIKE ?", "%张%").Find(&users)
```

### 复杂查询
```go
// 排序
result := db.Order("age desc, name asc").Find(&users)

// 限制结果数量
result = db.Limit(10).Find(&users) // 前10条

// 分页
result = db.Offset(10).Limit(10).Find(&users) // 第11-20条

// 选中特定字段
result = db.Select("name", "email").Find(&users)

// 排除特定字段
result = db.Omit("created_at", "updated_at").Find(&users)
```

### 统计查询
```go
// 统计总数
var count int64
result := db.Model(&User{}).Where("age > ?", 20).Count(&count)
fmt.Printf("Found %d users with age > 20\n", count)

// 分组统计
type AgeCount struct {
    Age  int   `json:"age"`
    Count int64 `json:"count"`
}

var ageCounts []AgeCount
result = db.Model(&User{}).
    Select("age, count(*) as count").
    Group("age").
    Find(&ageCounts)
```

## 更新操作

### 单个记录更新
```go
// 根据主键更新
var user User
db.First(&user, 1)

user.Name = "新名字"
result := db.Save(&user)

// 更新指定字段
result = db.Model(&user).Update("name", "新名字")

// 更新多个字段
result = db.Model(&user).Updates(map[string]interface{}{
    "name": "新名字",
    "age":  30,
})
```

### 批量更新
```go
// 批量更新符合条件的记录
result := db.Model(&User{}).
    Where("status = ?", 0).
    Updates(map[string]interface{}{
        "status": 1,
    })

fmt.Printf("Updated %d records\n", result.RowsAffected)
```

## 删除操作

### 软删除和物理删除
```go
// 软删除（推荐）
result := db.Delete(&User{}, 1)

// 物理删除
result = db.Unscoped().Delete(&User{}, 1)

// 批量删除
result = db.Where("age < ?", 18).Delete(&User{})
```

## 分页查询

### 基础分页
```go
type PageInfo struct {
    Current int   `json:"current"` // 当前页
    Size    int   `json:"size"`    // 每页大小
    Total   int64 `json:"total"`   // 总记录数
    Records []User `json:"records"` // 当前页数据
}

func GetUsersByPage(current, size int) (*PageInfo, error) {
    var pageInfo PageInfo
    
    // 查询总数
    db.Model(&User{}).Count(&pageInfo.Total)
    
    // 查询分页数据
    result := db.Offset((current - 1) * size).
        Limit(size).
        Find(&pageInfo.Records)
    
    if result.Error != nil {
        return nil, result.Error
    }
    
    pageInfo.Current = current
    pageInfo.Size = size
    
    return &pageInfo, nil
}

// 使用
pageInfo, err := GetUsersByPage(1, 10)
if err != nil {
    panic(err)
}
fmt.Printf("Page %d of %d, total %d records\n", 
    pageInfo.Current, 
    (pageInfo.Total+int64(pageInfo.Size)-1)/int64(pageInfo.Size),
    pageInfo.Total)
```

## 事务处理

### 基础事务
```go
// 开始事务
err := db.Transaction(func(tx *gbatis.DB) error {
    // 在事务中执行操作
    user := User{Name: "张三", Email: "zhangsan@example.com"}
    if err := tx.Create(&user).Error; err != nil {
        return err // 回滚事务
    }
    
    // 创建订单
    order := Order{
        UserID: user.ID,
        Amount: 100.0,
    }
    if err := tx.Create(&order).Error; err != nil {
        return err // 回滚事务
    }
    
    // 如果没有错误，提交事务
    return nil
})

if err != nil {
    panic("Transaction failed: " + err.Error())
}

fmt.Println("Transaction completed successfully")
```

### 手动控制事务
```go
// 开始事务
tx := db.Begin()

// 执行操作
user := User{Name: "李四", Email: "lisi@example.com"}
if err := tx.Create(&user).Error; err != nil {
    tx.Rollback() // 回滚事务
    panic(err)
}

// 提交事务
if err := tx.Commit().Error; err != nil {
    panic(err)
}

fmt.Println("Transaction committed successfully")
```

## BaseMapper 使用

### 初始化 BaseMapper
```go
import "gitee.com/gbatis/gbatis/baseMapper"

// 初始化 BaseMapper
baseMapper.Init(db)

// 创建 Mapper 实例
userMapper := baseMapper.Mapper[User]{}
```

### 使用 BaseMapper 进行操作
```go
// 新增
user := User{Name: "BaseMapper用户", Email: "base@example.com", Age: 25}
result := userMapper.Insert(user)

// 根据ID查询
foundUser, _ := userMapper.SelectById(1)
fmt.Printf("Found user: %v\n", foundUser)

// 条件查询
q, _ := userMapper.QueryWrapper()
q.Eq("name", "张三").Gt("age", 20)
users, _ := userMapper.SelectList(q)

// 分页查询
page := &metadata.Page[User]{Current: 1, Size: 10}
resultPage, _ := userMapper.SelectPage(page, q)
fmt.Printf("Total: %d, Records: %d\n", resultPage.Total, len(resultPage.Records))

// 更新
user.Name = "更新的名字"
updateResult := userMapper.UpdateById(user)

// 删除
deleteResult := userMapper.DeleteById(1)
```

### BaseMapper 高级功能
```go
// 泛型查询 - 返回不同的结果类型
orderPage := &metadata.Page[Order]{Current: 1, Size: 10}
resultPage, _ := userMapper.SelectPageGeneric(orderPage, q)

// 流式分页（基于ID游标分页，性能更好）
streamingPage := baseMapper.NewStreamingPage[User, uint]("id", 100, 10)
streamingResult, _ := userMapper.SelectStreamingPage(streamingPage, q)

// 查询记录是否存在
exists, _ := userMapper.Exists(q)
if exists {
    fmt.Println("用户存在")
}

// 查询数量
count, _ := userMapper.SelectCount(q)
fmt.Printf("共找到 %d 个用户\n", count)
```

## 高级查询

### 关联查询
```go
// 预加载关联数据
var users []User
result := db.Preload("Orders").Preload("Profile").Find(&users)

// 带条件的预加载
result = db.Preload("Orders", "amount > ?", 100).Find(&users)

// 关联查询
type UserWithOrders struct {
    User
    Orders []Order
}

var usersWithOrders []UserWithOrders
result = db.Model(&User{}).
    Preload("Orders").
    Find(&usersWithOrders)
```

### 子查询
```go
// 使用子查询
var users []User
result := db.Where("id IN (?)", 
    db.Model(&Order{}).Select("DISTINCT user_id")).Find(&users)
```

### 原生 SQL
```go
// 执行原生查询
var results []struct {
    Name  string
    Count int64
}

result := db.Raw(`
    SELECT u.name, COUNT(o.id) as count 
    FROM users u 
    LEFT JOIN orders o ON u.id = o.user_id 
    GROUP BY u.id, u.name
`).Scan(&results)

// 执行原生更新
result = db.Exec("UPDATE users SET age = age + 1 WHERE status = ?", 1)
```

## Lambda 查询

### 基础 Lambda 查询
```go
// 创建 Lambda 查询构造器
lambda, model := baseMapper.LambdaQuery[User]()

// 类型安全的查询
query := lambda.
    Eq(func(u *User) string { return u.Name }, "张三").
    Gt(func(u *User) int { return u.Age }, 20).
    OrderByAsc(func(u *User) string { return u.Name })

users, db := baseMapper.SelectList(query)
```

### Lambda 分页查询
```go
// Lambda 分页
page := &metadata.Page[User]{Current: 1, Size: 10}
query := lambda.
    Like(func(u *User) string { return u.Email }, "@example.com").
    OrderByDesc(func(u *User) int { return u.Age })

resultPage, _ := baseMapper.SelectPage(page, query)
```

## 错误处理

### 常见错误处理
```go
result := db.Create(&user)
if result.Error != nil {
    if errors.Is(result.Error, gbatis.ErrRecordNotFound) {
        fmt.Println("记录不存在")
    } else if strings.Contains(result.Error.Error(), "duplicate key") {
        fmt.Println("主键冲突")
    } else {
        panic("未知错误: " + result.Error.Error())
    }
}
```

## 日志配置
```go
import "gitee.com/gbatis/gbatis/logger"

// 配置日志级别
db.Logger = db.Logger.LogMode(logger.Info) // 显示 SQL 日志

// 自定义日志记录器
db.Logger = logger.New(
    log.New(os.Stdout, "\r\n", log.LstdFlags),
    logger.Config{
        SlowThreshold: time.Second,   // 慢查询阈值
        LogLevel:      logger.Info,   // 日志级别
        Colorful:      true,          // 彩色日志
    },
)
```

## 最佳实践

1. **连接池配置**: 根据应用负载合理配置连接池大小
2. **事务使用**: 保持事务简短，避免长事务
3. **索引优化**: 为常用查询字段创建索引
4. **批量操作**: 大量数据操作使用批量方法
5. **错误处理**: 妥善处理各种数据库错误
6. **日志监控**: 在开发环境启用 SQL 日志，生产环境监控慢查询

## 完整示例

创建一个名为 `example_basic_usage.go` 的文件，包含以下内容：

```go
package main

import (
    "fmt"
    "log"
    "time"

    "gitee.com/gbatis/gbatis"
    "gitee.com/gbatis/gbatis/baseMapper"
    "gitee.com/gbatis/gbatis/driver/sqlite"
    "gitee.com/gbatis/gbatis/metadata"
)

// User 用户模型
type User struct {
    ID        uint      `gbatis:"primaryKey;column:id"`
    Name      string    `gbatis:"column:name;size:100"`
    Email     string    `gbatis:"column:email;size:100;uniqueIndex"`
    Age       int       `gbatis:"column:age"`
    Status    int       `gbatis:"column:status;default:1"`
    CreatedAt time.Time `gbatis:"column:created_at;autoCreateTime"`
    UpdatedAt time.Time `gbatis:"column:updated_at;autoUpdateTime"`
}

func main() {
    // 1. 连接数据库（使用内存SQLite作为示例）
    db, err := gbatis.Open(sqlite.Open("file::memory:?cache=shared"), &gbatis.Config{})
    if err != nil {
        log.Fatal("Failed to connect database:", err)
    }
    defer db.Close()

    // 自动迁移
    if err := db.AutoMigrate(&User{}); err != nil {
        log.Fatal("Failed to migrate:", err)
    }

    // 2. 初始化 BaseMapper
    baseMapper.Init(db)
    userMapper := baseMapper.Mapper[User]{}

    // 3. 基础操作示例

    // 新增
    fmt.Println("=== 新增用户 ===")
    user := User{
        Name:  "张三",
        Email: "zhangsan@example.com",
        Age:   25,
    }
    result := userMapper.Insert(&user)
    if result.Error != nil {
        log.Fatal("Failed to create user:", result.Error)
    }
    fmt.Printf("创建用户成功，ID: %d\n", user.ID)

    // 批量新增
    fmt.Println("\n=== 批量新增用户 ===")
    users := []*User{
        {Name: "李四", Email: "lisi@example.com", Age: 30},
        {Name: "王五", Email: "wangwu@example.com", Age: 28},
        {Name: "赵六", Email: "zhaoliu@example.com", Age: 35},
    }
    result = userMapper.InsertBatch(users)
    if result.Error != nil {
        log.Fatal("Failed to create users:", result.Error)
    }
    fmt.Printf("批量创建 %d 个用户成功\n", len(users))

    // 4. 查询操作示例

    // 根据ID查询
    fmt.Println("\n=== 根据ID查询 ===")
    foundUser, db := userMapper.SelectById(1)
    if db.Error != nil {
        log.Fatal("Failed to find user:", db.Error)
    }
    fmt.Printf("查询到用户: %+v\n", foundUser)

    // 条件查询
    fmt.Println("\n=== 条件查询 ===")
    q, _ := userMapper.QueryWrapper()
    q.Gt("age", 25).OrderAsc("name")
    userList, db := userMapper.SelectList(q)
    if db.Error != nil {
        log.Fatal("Failed to query users:", db.Error)
    }
    fmt.Printf("年龄大于25岁的用户有 %d 个:\n", len(userList))
    for _, u := range userList {
        fmt.Printf("  - %s (年龄: %d)\n", u.Name, u.Age)
    }

    // 5. 更新操作示例
    fmt.Println("\n=== 更新用户 ===")
    updateUser := &User{}
    *updateUser = *foundUser
    updateUser.Age = 26
    updateUser.Name = "张三更新"
    result = userMapper.UpdateById(updateUser)
    if result.Error != nil {
        log.Fatal("Failed to update user:", result.Error)
    }
    fmt.Printf("更新用户成功，影响行数: %d\n", result.RowsAffected)

    // 6. 分页查询示例
    fmt.Println("\n=== 分页查询 ===")
    page := &metadata.Page[User]{
        Current: 1,
        Size:    2,
    }
    
    q, _ = userMapper.QueryWrapper()
    resultPage, db := userMapper.SelectPage(page, q)
    if db.Error != nil {
        log.Fatal("Failed to get page:", db.Error)
    }
    
    fmt.Printf("分页查询结果:\n")
    fmt.Printf("  当前页: %d\n", resultPage.Current)
    fmt.Printf("  每页大小: %d\n", resultPage.Size)
    fmt.Printf("  总记录数: %d\n", resultPage.Total)
    fmt.Printf("  当前页记录数: %d\n", len(resultPage.Records))
    for i, u := range resultPage.Records {
        fmt.Printf("  %d. %s (%s)\n", i+1, u.Name, u.Email)
    }

    // 7. 统计查询示例
    fmt.Println("\n=== 统计查询 ===")
    q, _ = userMapper.QueryWrapper()
    count, db := userMapper.SelectCount(q)
    if db.Error != nil {
        log.Fatal("Failed to count users:", db.Error)
    }
    fmt.Printf("总用户数: %d\n", count)

    // 按条件统计
    q, _ = userMapper.QueryWrapper()
    q.Gt("age", 25)
    count, db = userMapper.SelectCount(q)
    if db.Error != nil {
        log.Fatal("Failed to count users:", db.Error)
    }
    fmt.Printf("年龄大于25岁的用户数: %d\n", count)

    // 8. 存在性检查示例
    fmt.Println("\n=== 存在性检查 ===")
    q, _ = userMapper.QueryWrapper()
    q.Eq("email", "zhangsan@example.com")
    exists, db := userMapper.Exists(q)
    if db.Error != nil {
        log.Fatal("Failed to check existence:", db.Error)
    }
    fmt.Printf("邮箱为 zhangsan@example.com 的用户是否存在: %v\n", exists)

    // 9. Lambda 查询示例
    fmt.Println("\n=== Lambda 查询 ===")
    lambda, _ := baseMapper.LambdaQuery[User]()
    lambdaQuery := lambda.
        Gt(func(u *User) int { return u.Age }, 20).
        Like(func(u *User) string { return u.Email }, "@example.com").
        OrderByDesc(func(u *User) int { return u.Age }).
        OrderByAsc(func(u *User) string { return u.Name })

    userList, db = userMapper.SelectList(lambdaQuery.GetQueryCond())
    if db.Error != nil {
        log.Fatal("Failed to query with lambda:", db.Error)
    }
    fmt.Printf("Lambda 查询结果 (年龄>20且邮箱包含@example.com):\n")
    for _, u := range userList {
        fmt.Printf("  - %s (年龄: %d, 邮箱: %s)\n", u.Name, u.Age, u.Email)
    }

    // 10. 事务示例
    fmt.Println("\n=== 事务示例 ===")
    err = userMapper.Tx(func(tx *gbatis.DB) error {
        // 在事务中操作
        newUser := User{Name: "事务用户", Email: "tx@example.com", Age: 40}
        if err := tx.Create(&newUser).Error; err != nil {
            return err
        }
        
        // 检查是否插入成功
        var count int64
        if err := tx.Model(&User{}).Where("name = ?", "事务用户").Count(&count).Error; err != nil {
            return err
        }
        
        if count != 1 {
            return fmt.Errorf("事务用户插入失败")
        }
        
        fmt.Println("事务操作成功完成")
        return nil
    })
    
    if err != nil {
        log.Fatal("事务失败:", err)
    }

    fmt.Println("\n=== 所有操作完成 ===")
}
```

运行示例：
```bash
go run example_basic_usage.go
```

## 测试和验证

项目包含丰富的测试用例，位于 `tests/` 目录中。运行测试：
```bash
# 运行所有测试
go test ./tests/...

# 运行特定测试
go test ./tests/create_test.go
```

## 总结

GoBatis 提供了强大而灵活的 ORM 功能，支持：
- 多数据库类型
- 丰富的查询API
- 高性能的 BaseMapper
- 类型安全的 Lambda 查询
- 完善的事务支持
- 自动迁移和关联关系处理

通过合理使用这些功能，可以大大简化 Go 项目的数据库操作，提高开发效率。

更多详细信息请参考：
- 项目主仓库：https://gitee.com/gbatis/gbatis
- API 文档：https://pkg.go.dev/gitee.com/gbatis/gbatis
- 测试用例：查看 `tests/` 目录中的各种使用示例