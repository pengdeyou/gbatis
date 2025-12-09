# GoBatis QueryWrapper 使用指南

## 概述

GoBatis 的 QueryWrapper 提供了与 MyBatis Plus QueryWrapper 相似的功能，支持链式调用和类型安全的查询构建。

## 功能对比

| 功能 | MyBatis Plus | GoBatis | 状态 |
|------|-------------|---------|------|
| 等于查询 | `eq()` | `Eq()` | ✅ 支持 |
| 不等于查询 | `ne()` | `Ne()` | ✅ 支持 |
| 大于查询 | `gt()` | `Gt()` | ✅ 支持 |
| 大于等于查询 | `ge()` | `Ge()` | ✅ 支持 |
| 小于查询 | `lt()` | `Lt()` | ✅ 支持 |
| 小于等于查询 | `le()` | `Le()` | ✅ 支持 |
| 模糊查询 | `like()` | `Like()` | ✅ 支持 |
| 左模糊查询 | `likeLeft()` | `LikeLeft()` | ✅ 支持 |
| 右模糊查询 | `likeRight()` | `LikeRight()` | ✅ 支持 |
| IN 查询 | `in()` | `In()` | ✅ 支持 |
| NOT IN 查询 | `notIn()` | `NotIn()` | ✅ 支持 |
| BETWEEN 查询 | `between()` | `Between()` | ✅ 支持 |
| IS NULL 查询 | `isNull()` | `IsNull()` | ✅ 支持 |
| IS NOT NULL 查询 | `isNotNull()` | `IsNotNull()` | ✅ 支持 |
| 分组查询 | `groupBy()` | `Group()` | ✅ 支持 |
| 排序查询 | `orderByAsc()/orderByDesc()` | `OrderByAsc()/OrderByDesc()` | ✅ 支持 |
| 条件嵌套 | `and()/or()` | `And()/Or()` | ✅ 支持 |
| 字段选择 | `select()` | `Select()` | ✅ 支持 |
| 字段排除 | `select().exclude()` | `Omit()` | ✅ 支持 |
| 去重查询 | `select().distinct()` | `Distinct()` | ✅ 支持 |

## 基础使用

### 1. 创建 QueryWrapper

```go
import "gitee.com/gobatis/gobatis/baseMapper"

// 初始化 BaseMapper
baseMapper.Init(db)
userMapper := baseMapper.Mapper[User]{}

// 创建 QueryWrapper
q, model := userMapper.QueryWrapper()
// 或者
q, _ := baseMapper.QueryWrapper[User]()
```

### 2. 基础条件查询

```go
// 等于查询
q.Eq("name", "张三")

// 不等于查询
q.Ne("status", 0)

// 大于查询
q.Gt("age", 18)

// 大于等于查询
q.Ge("age", 18)

// 小于查询
q.Lt("age", 60)

// 小于等于查询
q.Le("age", 60)
```

### 3. 模糊查询

```go
// 全模糊查询 LIKE '%张%'
q.Like("name", "张")

// 左模糊查询 LIKE '%张'
q.LikeLeft("name", "张")

// 右模糊查询 LIKE '张%'
q.LikeRight("name", "张")

// 排除模糊查询 NOT LIKE '%张%'
q.NotLike("name", "张")
```

### 4. IN 和 BETWEEN 查询

```go
// IN 查询
q.In("id", []int{1, 2, 3})
q.In("name", []string{"张三", "李四", "王五"})

// NOT IN 查询
q.NotIn("status", []int{0, -1})

// BETWEEN 查询
q.Between("age", 18, 60)
q.NotBetween("age", 0, 18)
```

### 5. NULL 值查询

```go
// IS NULL 查询
q.IsNull("deleted_at")

// IS NOT NULL 查询
q.IsNotNull("name")
```

## 高级功能

### 1. 排序查询

```go
// 单字段排序
q.OrderByDesc("age")
q.OrderByAsc("name")

// 多字段排序
q.OrderByDesc("age", "created_at")
q.OrderByAsc("name", "email")

// 混合排序
q.OrderByDesc("age").OrderByAsc("name")
```

### 2. 分组查询

```go
// 单字段分组
q.Group("age")

// 多字段分组
q.Group("age", "status")

// 结合 Having
q.Group("age").Having("count(*) > ?", 5)
```

### 3. 字段选择和排除

```go
// 选择特定字段
q.Select("name", "age", "email")

// 排除特定字段
q.Omit("password", "deleted_at")

// 去重查询
q.Distinct("name", "age")
```

### 4. 条件嵌套

```go
// AND 嵌套
q.Eq("status", 1).And(func(q *baseMapper.QueryCond[User]) {
    q.Gt("age", 18).Lt("age", 60)
})

// OR 嵌套
q.Eq("name", "张三").Or(func(q *baseMapper.QueryCond[User]) {
    q.Eq("name", "李四")
})

// 复杂嵌套
q.Eq("status", 1).And(func(q *baseMapper.QueryCond[User]) {
    q.Eq("age", 25).Or(func(q *baseMapper.QueryCond[User]) {
        q.Gt("age", 30)
    })
})
```

## 完整使用示例

### 1. 定义模型

```go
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
```

### 2. 基础查询示例

```go
func QueryExamples() {
    userMapper := baseMapper.Mapper[User]{}
    
    // 示例1：查询年龄大于25岁的用户
    q1, _ := userMapper.QueryWrapper()
    q1.Gt("age", 25)
    users, _ := userMapper.SelectList(q1)
    fmt.Printf("年龄大于25岁的用户: %d个\n", len(users))
    
    // 示例2：查询状态为1且年龄在18-60岁之间的用户
    q2, _ := userMapper.QueryWrapper()
    q2.Eq("status", 1).Between("age", 18, 60)
    users, _ = userMapper.SelectList(q2)
    fmt.Printf("状态为1且年龄在18-60岁之间的用户: %d个\n", len(users))
    
    // 示例3：查询名字包含"张"或"李"的用户
    q3, _ := userMapper.QueryWrapper()
    q3.Like("name", "张").Or(func(q *baseMapper.QueryCond[User]) {
        q.Like("name", "李")
    })
    users, _ = userMapper.SelectList(q3)
    fmt.Printf("名字包含'张'或'李'的用户: %d个\n", len(users))
}
```

### 3. 复杂查询示例

```go
func ComplexQueryExamples() {
    userMapper := baseMapper.Mapper[User]{}
    
    // 示例1：查询北京或上海，年龄大于25岁，状态为1的用户，按年龄降序，姓名升序
    q1, _ := userMapper.QueryWrapper()
    q1.In("city", []string{"北京", "上海"}).
        And(func(q *baseMapper.QueryCond[User]) {
            q.Gt("age", 25).Eq("status", 1)
        }).
        OrderByDesc("age").
        OrderByAsc("name")
    
    users, _ := userMapper.SelectList(q1)
    fmt.Printf("复杂查询结果: %d个\n", len(users))
    
    // 示例2：统计各年龄段用户数量
    q2, _ := userMapper.QueryWrapper()
    q2.Group("age").
        Having("count(*) > ?", 1).
        OrderByDesc("count(*)")
    
    // 使用原生查询获取统计结果
    db := userMapper.Select(q2.Select("age", "count(*) as count"))
    fmt.Printf("年龄段统计完成\n")
}
```

### 4. 分页查询示例

```go
func PaginationExamples() {
    userMapper := baseMapper.Mapper[User]{}
    
    // 分页查询：第1页，每页10条
    page := &metadata.Page[User]{
        Current: 1,
        Size:    10,
    }
    
    q, _ := userMapper.QueryWrapper()
    q.Eq("status", 1).
        OrderByDesc("created_at").
        Select("id", "name", "email", "age", "city")
    
    resultPage, _ := userMapper.SelectPage(page, q)
    
    fmt.Printf("分页查询结果:\n")
    fmt.Printf("  当前页: %d\n", resultPage.Current)
    fmt.Printf("  每页大小: %d\n", resultPage.Size)
    fmt.Printf("  总记录数: %d\n", resultPage.Total)
    fmt.Printf("  当前页记录:\n")
    
    for i, user := range resultPage.Records {
        fmt.Printf("  %d. %s (%s) - %d岁 - %s\n", 
            i+1, user.Name, user.Email, user.Age, user.City)
    }
}
```

### 5. 更新操作示例

```go
func UpdateExamples() {
    userMapper := baseMapper.Mapper[User]{}
    
    // 示例1：将所有年龄大于60岁的用户状态更新为0
    q1, _ := userMapper.QueryWrapper()
    q1.Gt("age", 60).Set("status", 0)
    
    result := userMapper.Update(q1)
    fmt.Printf("更新了 %d 条记录\n", result.RowsAffected)
    
    // 示例2：批量更新北京用户年龄加1
    q2, _ := userMapper.QueryWrapper()
    q2.Eq("city", "北京").Set("age", gobatis.Expr("age + ?", 1))
    
    result = userMapper.Update(q2)
    fmt.Printf("批量更新了 %d 条记录\n", result.RowsAffected)
}
```

## Lambda QueryWrapper

GoBatis 还提供了类型安全的 Lambda QueryWrapper，类似于 MyBatis Plus 的 LambdaQueryWrapper：

### 1. 创建 Lambda QueryWrapper

```go
lambda, model := baseMapper.LambdaQuery[User]()
```

### 2. 类型安全查询

```go
// 完全类型安全的查询，避免字段名拼写错误
query := lambda.
    Eq(func(u *User) string { return u.Name }, "张三").
    Gt(func(u *User) int { return u.Age }, 25).
    Like(func(u *User) string { return u.Email }, "@example.com").
    OrderByDesc(func(u *User) int { return u.Age }).
    OrderByAsc(func(u *User) string { return u.Name })

users, _ := userMapper.SelectList(query.GetQueryCond())
```

### 3. Lambda 分页查询

```go
page := &metadata.Page[User]{Current: 1, Size: 10}
lambdaQuery := lambda.
    In(func(u *User) string { return u.City }, []string{"北京", "上海"}).
    Gt(func(u *User) int { return u.Age }, 20).
    OrderByDesc(func(u *User) time.Time { return u.CreatedAt })

resultPage, _ := userMapper.SelectPage(page, lambdaQuery.GetQueryCond())
```

## 与 MyBatis Plus 对比

### 相似之处
1. **链式调用**: 两者都支持流畅的链式调用
2. **条件构建**: 提供丰富的查询条件方法
3. **嵌套条件**: 支持 AND、OR 的条件嵌套
4. **排序分组**: 都支持 ORDER BY 和 GROUP BY
5. **类型安全**: 都提供 Lambda 方式的类型安全查询

### GoBatis 的优势
1. **编译时检查**: Go 的静态类型检查提供更好的安全性
2. **泛型支持**: 利用 Go 1.18+ 的泛型特性
3. **性能**: 编译型语言，性能更优
4. **集成度**: 与 Go 生态系统无缝集成

### 功能差异
1. **字段访问**: MyBatis Plus 使用 Lambda 表达式，GoBatis 使用函数指针
2. **条件表达式**: MyBatis Plus 支持更多复杂表达式
3. **缓存机制**: 两者都有但实现方式不同

## 最佳实践

### 1. 命名规范
```go
// 好的命名
userQuery, _ := userMapper.QueryWrapper()
activeUsersQuery := userQuery.Eq("status", 1).Gt("age", 18)

// 避免
q, _ := userMapper.QueryWrapper() // 命名不明确
```

### 2. 条件复用
```go
// 定义常用条件
func getActiveUserCondition() *baseMapper.QueryCond[User] {
    q, _ := baseMapper.QueryWrapper[User]()
    return q.Eq("status", 1).IsNotNull("deleted_at")
}

// 复用条件
func getActiveUsersByAge(age int) ([]*User, error) {
    q := getActiveUserCondition()
    q.Gt("age", age)
    return userMapper.SelectList(q)
}
```

### 3. 性能优化
```go
// 只选择需要的字段
q, _ := userMapper.QueryWrapper()
q.Select("id", "name", "email").Eq("status", 1)

// 使用索引友好的查询
q.Gt("created_at", time.Now().AddDate(0, 0, -7)) // 使用时间索引
```

### 4. 错误处理
```go
q, _ := userMapper.QueryWrapper()
q.Eq("email", email)
users, db := userMapper.SelectList(q)
if db.Error != nil {
    // 处理错误
    return nil, fmt.Errorf("query users failed: %w", db.Error)
}
```

## 实际运行示例

GoBatis 提供了完整的 QueryWrapper 演示程序，您可以运行以下命令查看所有功能：

```bash
# 运行演示程序
go run query_wrapper_demo.go
```

演示程序包含以下功能：
1. **基础查询**: Eq, Ne, Gt, Ge, Lt, Le
2. **模糊查询**: Like, LikeLeft, LikeRight
3. **范围查询**: In, NotIn, Between
4. **空值查询**: IsNull, IsNotNull
5. **逻辑查询**: And, Or 嵌套
6. **排序查询**: OrderByAsc, OrderByDesc
7. **字段选择**: Select, Omit
8. **分组查询**: Group, Having
9. **分页查询**: SelectPage
10. **统计查询**: SelectCount, Exists
11. **Lambda查询**: 类型安全的字段访问

## 完整功能对比表

| 功能分类 | MyBatis Plus | GoBatis | 示例代码 |
|----------|-------------|---------|----------|
| **基础比较** |  |  |  |
| 等于 | `eq("name", "张三")` | `Eq("name", "张三")` | ✅ |
| 不等于 | `ne("name", "张三")` | `Ne("name", "张三")` | ✅ |
| 大于 | `gt("age", 25)` | `Gt("age", 25)` | ✅ |
| 大于等于 | `ge("age", 25)` | `Ge("age", 25)` | ✅ |
| 小于 | `lt("age", 25)` | `Lt("age", 25)` | ✅ |
| 小于等于 | `le("age", 25)` | `Le("age", 25)` | ✅ |
| **模糊查询** |  |  |  |
| 全模糊 | `like("name", "张")` | `Like("name", "张")` | ✅ |
| 左模糊 | `likeLeft("name", "张")` | `LikeLeft("name", "张")` | ✅ |
| 右模糊 | `likeRight("name", "张")` | `LikeRight("name", "张")` | ✅ |
| **范围查询** |  |  |  |
| IN查询 | `in("id", [1,2,3])` | `In("id", []int{1,2,3})` | ✅ |
| NOT IN | `notIn("id", [1,2,3])` | `NotIn("id", []int{1,2,3})` | ✅ |
| BETWEEN | `between("age", 18, 60)` | `Between("age", 18, 60)` | ✅ |
| **空值查询** |  |  |  |
| IS NULL | `isNull("deleted_at")` | `IsNull("deleted_at")` | ✅ |
| IS NOT NULL | `isNotNull("name")` | `IsNotNull("name")` | ✅ |
| **逻辑操作** |  |  |  |
| AND嵌套 | `and(q -> q.gt("age", 18))` | `And(func(q *QueryCond) { q.Gt("age", 18) })` | ✅ |
| OR嵌套 | `or(q -> q.eq("name", "张三"))` | `Or(func(q *QueryCond) { q.Eq("name", "张三") })` | ✅ |
| **排序分组** |  |  |  |
| 升序排序 | `orderByAsc("name")` | `OrderByAsc("name")` | ✅ |
| 降序排序 | `orderByDesc("age")` | `OrderByDesc("age")` | ✅ |
| 分组 | `groupBy("city")` | `Group("city")` | ✅ |
| **字段操作** |  |  |  |
| 选择字段 | `select("name", "age")` | `Select("name", "age")` | ✅ |
| 排除字段 | `select(...).exclude("password")` | `Omit("password")` | ✅ |
| 去重 | `select(...).distinct()` | `Distinct("name")` | ✅ |
| **高级功能** |  |  |  |
| 分页 | `page(new Page<>())` | `SelectPage(page, q)` | ✅ |
| 统计 | `count()` | `SelectCount(q)` | ✅ |
| 存在检查 | `exists()` | `Exists(q)` | ✅ |
| 更新 | `update(user)` | `Update(q)` | ✅ |
| **Lambda类型安全** |  |  |  |
| Lambda查询 | `lambdaQuery().eq(User::getName, "张三")` | `LambdaQuery().Eq(func(u *User) string { return u.Name }, "张三")` | ✅ |
| Lambda排序 | `lambdaQuery().orderByAsc(User::getAge)` | `LambdaQuery().OrderByAsc(func(u *User) int { return u.Age })` | ✅ |

## GoBatis 独有优势

### 1. 泛型支持
```go
// 类型安全的泛型 QueryWrapper
func QueryUsers[T any]() (*QueryCond[T], *T) {
    return QueryWrapper[T]()
}

// 使用示例
userQuery, _ := QueryWrapper[User]()
orderQuery, _ := QueryWrapper[Order]()
```

### 2. 更强的类型安全
```go
// GoBatis 提供编译时类型检查
lambda, _ := baseMapper.LambdaQuery[User]()
query := lambda.
    Eq(func(u *User) string { return u.Name }, "张三"). // 编译时检查字段类型
    Gt(func(u *User) int { return u.Age }, 25)        // 编译时检查字段类型
```

### 3. 流式分页
```go
// GoBatis 独有的流式分页，性能更好
streamingPage := baseMapper.NewStreamingPage[User, uint]("id", 100, 10)
result, _ := userMapper.SelectStreamingPage(streamingPage, query)
```

### 4. 自动填充
```go
// GoBatis 支持自动字段填充
baseMapper.RegisterFill(&User{}, &baseMapper.FillMeta{
    FieldName: "CreatedAt",
    FillType:  baseMapper.INSERT,
    Filler:    func() interface{} { return time.Now() },
})
```

## 迁移指南

### 从 MyBatis Plus 到 GoBatis

**1. 查询条件迁移**
```java
// MyBatis Plus
QueryWrapper<User> query = new QueryWrapper<>();
query.eq("name", "张三")
     .gt("age", 25)
     .like("email", "@example.com");
```

```go
// GoBatis
q, _ := userMapper.QueryWrapper()
q.Eq("name", "张三")
 .Gt("age", 25)
 .Like("email", "@example.com")
```

**2. Lambda查询迁移**
```java
// MyBatis Plus
LambdaQueryWrapper<User> lambda = new LambdaQueryWrapper<>();
lambda.eq(User::getName, "张三")
       .gt(User::getAge, 25);
```

```go
// GoBatis
lambda, _ := baseMapper.LambdaQuery[User]()
query := lambda.
    Eq(func(u *User) string { return u.Name }, "张三").
    Gt(func(u *User) int { return u.Age }, 25)
```

**3. 分页查询迁移**
```java
// MyBatis Plus
Page<User> page = new Page<>(1, 10);
IPage<User> result = userMapper.selectPage(page, query);
```

```go
// GoBatis
page := &metadata.Page[User]{Current: 1, Size: 10}
resultPage, _ := userMapper.SelectPage(page, query)
```

## 总结

GoBatis 的 QueryWrapper 功能完全满足日常开发需求，提供了与 MyBatis Plus 相似的使用体验，同时具备以下 Go 语言的优势：

### ✅ **完整功能覆盖**
- 涵盖了 MyBatis Plus QueryWrapper 的所有主要功能
- 提供额外的流式分页、自动填充等高级功能

### ✅ **更强的类型安全**
- 通过 Go 泛型提供编译时类型检查
- Lambda 查询避免字段名拼写错误

### ✅ **性能优越**
- Go 编译型语言的优势
- 更高效的内存管理

### ✅ **易于使用**
- 链式调用，代码简洁易读
- 与 MyBatis Plus 相似的 API 设计

### ✅ **扩展性强**
- 支持自定义条件和复杂查询
- 可以轻松扩展新的查询功能

### ✅ **生态系统集成**
- 与 Go 生态系统无缝集成
- 支持各种 Go 数据库驱动

对于熟悉 MyBatis Plus 的开发者来说，可以快速上手 GoBatis 的 QueryWrapper，享受 Go 语言带来的性能和安全优势。GoBatis 不仅提供了与 MyBatis Plus 相似的功能，还在某些方面有所超越，特别是在类型安全和性能方面。