# GBatis - 强大的 Go 语言 ORM 框架

<p align="center">
  <a href="https://gitee.com/gbatis/gbatis">
    <img src="https://img.shields.io/badge/GBatis-ORM%20Library-blue?style=for-the-badge&logo=go" alt="GBatis">
  </a>
  <a href="https://gitee.com/gbatis/gbatis">
    <img src="https://img.shields.io/badge/Version-1.0.0-green?style=for-the-badge" alt="Version">
  </a>
  <a href="https://gitee.com/gbatis/gbatis/actions">
    <img src="https://img.shields.io/github/workflow/status/go-gbatis/gbatis/tests?branch=master&style=for-the-badge" alt="CI Status">
  </a>
</p>

<p align="center">
  <strong>一个功能强大、类型安全、高性能的 Go 语言 ORM 框架</strong><br>
  融合 MyBatis Plus 的便捷性和 gbatis 自研的核心能力
</p>

## 🌟 简介

GBatis 是一款专为 Go 语言设计的现代化 ORM 框架，它结合了 MyBatis Plus 的易用性和主流 ORM 的灵活性，提供了强大的数据库操作能力。该框架专注于类型安全、高性能和开发者友好性，让数据库操作变得更加简单和可靠。

### 核心优势

- 💪 **类型安全**: 编译时类型检查，避免运行时错误
- ⚡ **高性能**: 接近原生 SQL 的执行效率 (96%+)
- 🔧 **开发友好**: 提供链式 API 和 Lambda 表达式查询
- 🔄 **多数据库支持**: MySQL、PostgreSQL、SQLite、SQL Server、ClickHouse
- 📦 **丰富功能**: 自动迁移、关联管理、事务支持、分页查询等

## ✨ 主要特性

### 🚀 核心功能
- **完整的 ORM 功能** - 支持全功能的对象关系映射
- **类型安全查询** - 编译时类型检查，避免运行时错误
- **QueryWrapper 支持** - 类似 MyBatis Plus 的链式查询构建器
- **Lambda 查询** - 类型安全的 Lambda 表达式查询
- **自动迁移** - 数据库结构自动同步
- **关联关系** - 支持一对一、一对多、多对多等关联

### 🎯 查询能力
- **复杂查询** - AND、OR 嵌套，支持任意复杂度查询
- **分页查询** - 标准分页和高性能流式分页
- **聚合查询** - GROUP BY、HAVING、COUNT 等聚合功能
- **原生 SQL** - 无缝集成原生 SQL 查询
- **条件构建** - 丰富的查询条件构建方法

### 🛠 开发体验
- **链式调用** - 流畅的 API 设计，代码简洁易读
- **事务支持** - 完整的事务管理，包括嵌套事务
- **钩子函数** - Before/After 回调机制
- **日志记录** - 完善的 SQL 日志记录和性能监控
- **多数据库** - 支持 MySQL、PostgreSQL、SQLite、SQL Server 等

### ⚡ 性能优势
- **高性能** - 基于 Go 语言的高性能实现，接近原生 SQL 性能 (96%+)
- **连接池** - 智能连接池管理
- **批量操作** - 高效的批量插入和更新
- **预编译** - 预编译语句支持，防止 SQL 注入
- **缓存支持** - 查询结果缓存机制

## 📦 安装

```bash
go get gitee.com/gbatis/gbatis
```

## 🚀 快速开始

### 1. 连接数据库

```go
package main

import (
    "fmt"
    "log"

    "gitee.com/gbatis/gbatis"
    "gitee.com/gbatis/gbatis/driver/mysql"
)

func main() {
    // 连接 MySQL 数据库
    db, err := gbatis.Open(mysql.Open("user:password@tcp(localhost:3306)/dbname?charset=utf8&parseTime=True&loc=Local"), &gbatis.Config{})
    if err != nil {
        log.Fatal("Failed to connect database:", err)
    }
    defer db.Close()

    // 获取底层 sql.DB 对象进行连接池配置
    sqlDB, err := db.DB()
    if err != nil {
        log.Fatal("Failed to get sql.DB:", err)
    }

    // 配置连接池
    sqlDB.SetMaxIdleConns(10)
    sqlDB.SetMaxOpenConns(100)

    fmt.Println("Database connected successfully!")
}
```

### 2. 定义模型

```go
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

### 3. 使用 BaseMapper 进行 CRUD 操作

```go
// 初始化 BaseMapper
baseMapper.Init(db)
userMapper := baseMapper.Mapper[User]{}

// 创建用户
user := User{Name: "张三", Email: "zhangsan@example.com", Age: 25}
result := userMapper.Insert(&user)
fmt.Printf("创建用户成功，ID: %d\n", user.ID)

// 根据 ID 查询
foundUser, db := userMapper.SelectById(user.ID)
if db.Error == nil {
    fmt.Printf("查询到用户: %+v\n", foundUser)
}

// 使用 QueryWrapper 查询
q, _ := userMapper.QueryWrapper()
q.Gt("age", 20).OrderByDesc("created_at")
users, db := userMapper.SelectList(q)
fmt.Printf("查询到 %d 个年龄大于20岁的用户\n", len(users))

// 使用 Lambda 查询（类型安全）
lambda, _ := baseMapper.LambdaQuery[User]()
query := lambda.
    Like(func(u *User) string { return u.Email }, "@example.com").
    OrderByAsc(func(u *User) string { return u.Name })
    
users, db = userMapper.SelectList(query.GetQueryCond())
fmt.Printf("Lambda 查询到 %d 个用户\n", len(users))
```

## 🗄️ 支持的数据库

| 数据库 | 驱动导入 | 连接示例 |
|--------|---------|---------|
| MySQL | `gitee.com/gbatis/gbatis/driver/mysql` | `mysql.Open("user:pass@tcp(localhost:3306)/dbname?...")` |
| PostgreSQL | `gitee.com/gbatis/gbatis/driver/postgres` | `postgres.Open("host=localhost user=user password=pass dbname=db port=5432 ...")` |
| SQLite | `gitee.com/gbatis/gbatis/driver/sqlite` | `sqlite.Open("file::memory:?cache=shared")` |
| SQL Server | `gitee.com/gbatis/gbatis/driver/sqlserver` | `sqlserver.Open("sqlserver://user:pass@localhost:1433?database=dbname")` |
| ClickHouse | `gitee.com/gbatis/gbatis/driver/clickhouse` | `clickhouse.Open("clickhouse://user:pass@localhost:9000/dbname")` |

## 📚 详细文档

有关更详细的使用说明，请参阅我们的文档：

- [快速开始指南](./docs/QUICK_START.md) - 5分钟快速上手教程
- [使用说明](./docs/USAGE.md) - 完整的功能使用说明
- [QueryWrapper 指南](./docs/QUERY_WRAPPER_GUIDE.md) - QueryWrapper 详细使用方法
- [API 参考](./docs/API_REFERENCE.md) - 完整的 API 文档

## 🤝 贡献

欢迎任何形式的贡献！

1. Fork 本仓库
2. 创建您的特性分支 (`git checkout -b feature/AmazingFeature`)
3. 提交您的更改 (`git commit -m 'Add some amazing feature'`)
4. 推送到分支 (`git push origin feature/AmazingFeature`)
5. 开启一个 Pull Request

## 📄 许可证

本项目采用 MIT 许可证。详情请见 [LICENSE](./LICENSE) 文件。

## 🙏 致谢

感谢所有为 GBatis 项目做出贡献的人们！
```

/Users/dayu/go/gbatis/README.md
```markdown
<<<<<<< SEARCH
- 🐛 **Issues**: [GitHub Issues](https://gitee.com/gbatis/gbatis/issues)
- 💬 **讨论**: [GitHub Discussions](https://gitee.com/gbatis/gbatis/discussions)
- 📖 **文档**: [官方文档](https://gbatis.io)
- 🐛 **Issues**: [GitHub Issues](https://github.com/go-gbatis/gbatis/issues)
- 💬 **讨论**: [GitHub Discussions](https://github.com/go-gbatis/gbatis/discussions)
- 📖 **文档**: [官方文档](https://gbatis.io)

## 📄 许可证

本项目采用 [MIT 许可证](LICENSE)。

## 🙏 致谢

- [MyBatis Plus](https://baomidou.com/) - 设计灵感来源
- [MyBatis Plus](https://baomidou.com/) - QueryWrapper 设计参考
- Go 语言社区的所有贡献者

## 📞 联系我们

- 📧 **邮箱**: peng.deyou@gmail.com
- 🐛 **Issues**: [GitHub Issues](https://gitee.com/gbatis/gbatis/issues)
- 💬 **讨论**: [GitHub Discussions](https://gitee.com/gbatis/gbatis/discussions)
- 📖 **文档**: [官方文档](https://gbatis.io)

---

<p align="center">
  <strong>如果 GBatis 对你有帮助，请给我们一个 ⭐️ Star！</strong>
</p>

<p align="center">
  Made with ❤️ by the GBatis Team
</p>