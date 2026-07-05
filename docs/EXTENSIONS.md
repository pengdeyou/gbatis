# gbatis 扩展功能指南 (v1.0.30+)

本指南汇总 gbatis 在官方 gorm 基础上的扩展能力：
数据脱敏、国产数据库驱动、读写分离、分库分表方案建议。

---

## 1. 数据脱敏 (Data Masking)

零侵入、tag 驱动，支持 10 种内置规则 + 自定义。

```go
type User struct {
    ID          int64  `gbatis:"primaryKey;column:id"`
    Phone       string `gbatis:"column:phone" mask:"phone"`         // 138****1234
    Email       string `gbatis:"column:email" mask:"email"`         // a***@example.com
    IDCard      string `gbatis:"column:id_card" mask:"idcard"`      // 110***********1234
    Name        string `gbatis:"column:name" mask:"name"`           // 张*
    BankCard    string `gbatis:"column:bank_card" mask:"bankcard"`  // 6228 **** **** 1234
    Address     string `gbatis:"column:address" mask:"address"`     // 北京市朝阳区****
    LicensePlate string `gbatis:"column:plate" mask:"plate"`        // 京A*****
    IPv4        string `gbatis:"column:ip" mask:"ipv4"`             // 192.168.*.*
    FixedPhone  string `gbatis:"column:tel" mask:"fixedphone"`      // 010-****1234
    Password    string `gbatis:"column:pwd" mask:"password"`        // ********
}

// 业务代码 (与正常 ORM 用法无异)
var u User
gbatis.RawScan(db, &u, "SELECT phone,email,id_card,name FROM t_user WHERE id=?", 1)
// u.Phone    = "138****1234"
// u.Email    = "a***@example.com"
// u.IDCard   = "110***********1234"
// u.Name     = "张*"
```

**自定义规则**

```go
// 注册一个 "keep-last-2" 规则：只保留后 2 字符
gbatis.RegisterMaskRule("keep-last-2", func(s string) string {
    if utf8.RuneCountInString(s) <= 2 {
        return s
    }
    rs := []rune(s)
    return strings.Repeat("*", utf8.RuneCountInString(s)-2) + string(rs[len(rs)-2:])
})

type Card struct {
    No string `mask:"keep-last-2"`
}
```

**支持的容器**：`string`、嵌套 `struct`、`*struct`、`[]struct`、`[]*struct`、`map[string]struct`。

测试覆盖：`mask_test.go` (15 个用例)。

---

## 2. 国产数据库驱动

提供 3 个驱动包，与 gorm 风格一致：

### 2.1 OceanBase (MySQL 兼容)

```go
import "gitee.com/gbatis/gbatis/driver/oceanbase"

db, err := gorm.Open(oceanbase.Open("user:pass@tcp(ob-host:2881)/myapp?..."), &gorm.Config{})

// 或自定义 Config
db, err := gorm.Open(oceanbase.New(oceanbase.Config{
    DSN:                  "user:pass@tcp(ob-host:2881)/myapp",
    DefaultStringSize:    1024,
    DisableDatetimePrecision: false,
}), &gorm.Config{})
```

底层复用 `github.com/go-sql-driver/mysql` (OceanBase MySQL 模式完全兼容)。

### 2.2 GaussDB (Postgres 兼容)

```go
import "gitee.com/gbatis/gbatis/driver/gaussdb"

db, err := gorm.Open(gaussdb.Open("host=gauss host=localhost port=5432 user=postgres password=*** dbname=test sslmode=disable"), &gorm.Config{})

db, err := gorm.Open(gaussdb.New(gaussdb.Config{
    DSN: "host=localhost port=5432 user=postgres password=*** dbname=test sslmode=disable",
    PreferSimpleProtocol: true,
    WithoutReturning:     false,
}), &gorm.Config{})
```

底层复用 `github.com/jackc/pgx/v5/stdlib`。

### 2.3 KingbaseES (Postgres 兼容)

```go
import "gitee.com/gbatis/gbatis/driver/kingbase"

db, err := gorm.Open(kingbase.Open("host=kb host=localhost port=54321 user=system password=*** dbname=test sslmode=disable"), &gorm.Config{})

db, err := gorm.Open(kingbase.New(kingbase.Config{
    DSN: "host=localhost port=54321 user=system password=*** dbname=test sslmode=disable",
    PreferSimpleProtocol: false,
    WithoutReturning:     false,
}), &gorm.Config{})
```

底层复用 `github.com/jackc/pgx/v5/stdlib`。

> **驱动名注册**：3 个驱动都通过 `sql.Register` 注册为独立 driver name
> (`oceanbase` / `gaussdb` / `kingbase`)，调用方无感知，业务 SQL 与对应原生驱动一致。

---

## 3. 读写分离 (ReadWrite Splitting)

`ReadWritePlugin` 仿 gorm `dbresolver` 思路：一行 `db.Use()` 启用，业务代码零改动。

### 3.1 启动配置

```go
import (
    "database/sql"
    "gitee.com/gbatis/gbatis"
    _ "github.com/go-sql-driver/mysql"
)

func main() {
    // 1. 主库 (Master) — 走 gorm 默认连接池
    db, _ := gorm.Open(mysql.Open(masterDSN), &gorm.Config{})

    // 2. 注册从库 DSN 列表
    slaves := []string{
        "user:pass@tcp(slave1:3306)/myapp",
        "user:pass@tcp(slave2:3306)/myapp",
        "user:pass@tcp(slave3:3306)/myapp",
    }
    gbatis.RegisterSlaves(slaves)

    // 3. 创建独立 sql.DB 并绑定到 DSN
    for _, dsn := range slaves {
        pool, err := sql.Open("mysql", dsn)
        if err != nil { log.Fatal(err) }
        pool.SetMaxOpenConns(50)
        pool.SetMaxIdleConns(10)
        pool.SetConnMaxLifetime(time.Hour)
        gbatis.RegisterSlavePool(dsn, pool)
    }

    // 4. 启用 plugin
    if err := db.Use(&gbatis.ReadWritePlugin{}); err != nil {
        log.Fatal(err)
    }
}
```

### 3.2 路由规则

| 操作 | 目标 |
|------|------|
| `db.Find(...)` / `db.First(...)` (SELECT) | Slave (轮询) |
| `db.Create(...)` / `db.Update(...)` / `db.Delete(...)` | Master |
| `db.Transaction(func(tx) {...})` | Master |
| 裸 SQL SELECT/SHOW | Slave |
| 裸 SQL INSERT/UPDATE/DELETE | Master |
| `gbatis.WithMaster(ctx)` 强制 | Master |

### 3.3 业务侧用法

```go
// 自动选 Slave
var users []User
db.Find(&users)

// 写后立即读 (强制 Master, 避免主从延迟)
db.Create(&u)
var fresh User
db.WithContext(gbatis.WithMaster(ctx)).First(&fresh, u.ID)

// 检查是否强制
if gbatis.IsMasterForced(ctx) { ... }
```

### 3.4 监控指标

```go
metrics := db.Use(&gbatis.ReadWritePlugin{}).GetMetrics()
// {
//   "total_queries":   12345,
//   "master_queries":  234,
//   "slave_queries":   12111,
//   "bypassed_queries": 0,  // 没找到可用 Slave 时 fallback Master
//   "retried_queries": 0,
//   "slaves_count":    3
// }

// 重置
plugin.ResetMetrics()
```

### 3.5 注意事项

1. **Slave 连接池独立配置**：每个 Slave 都有自己的 `MaxOpen/MaxIdle`，
   业务侧根据读流量单独调，不要共享。
2. **事务强制 Master**：进入 `db.Transaction` 后所有 SQL 都走 Master，
   plugin 通过 `shouldUseMaster` 检测 Statement 状态自动绕过 Slave。
3. **重试机制**：当前默认 `SlaveMaxRetries=0`（失败不重试，直接 fallback Master）。
   如需开启，业务侧包装 callback。
4. **不适用场景**：跨库 JOIN、从库延迟敏感（如监控面板） → 用 `WithMaster(ctx)`。

---

## 4. 分库分表 — 推荐使用 ShardingSphere 代理层

### 4.1 决策说明

gbatis (继承自 gorm) 在分库分表方面有**已知痛点**：
- gorm 内置 sharding callback 与业务强耦合，分片键变更需重写
- 跨分片事务、分布式 ID、广播表等场景，ORM 层很难做完整
- 读写分离粒度粗，无法做到 `hint` 级路由

**建议方案**：把分库分表下沉到 **ShardingSphere-Proxy** (Apache 2.0 开源)，
应用层只看到一个 MySQL/Postgres 端口，ORM 完全无感知。

### 4.2 架构

```
+--------------------+        +-------------------------+
|  Go 应用 (gbatis)  |  ----> | ShardingSphere-Proxy    |
+--------------------+        |  (MySQL 3307 协议)      |
                              +----+--------------------+
                                   |
                  +----------------+----------------+
                  |                                 |
        +---------v---------+              +--------v--------+
        | Sharding 0 (订单)  |              | Sharding 1 (订单)|
        | t_order_0 / _1     |              | t_order_0 / _1   |
        +-------------------+              +------------------+
```

### 4.3 ShardingSphere 配置示例 (server.yaml + config-sharding.yaml)

```yaml
# schemaName: myapp_sharding
dataSources:
  ds_0:
    url: jdbc:mysql://mysql-0:3306/myapp?useSSL=false
    username: root
    password: ***
  ds_1:
    url: jdbc:mysql://mysql-1:3306/myapp?useSSL=false
    username: root
    password: ***

rules:
  - !SHARDING
    tables:
      t_order:
        actualDataNodes: ds_${0..1}.t_order_${0..15}
        databaseStrategy:
          standard:
            shardingColumn: user_id
            shardingAlgorithmName: user_db_inline
        tableStrategy:
          standard:
            shardingColumn: order_id
            shardingAlgorithmName: order_tbl_inline
        keyGenerateStrategy:
          column: id
          keyGeneratorName: snowflake
    shardingAlgorithms:
      user_db_inline:
        type: INLINE
        props:
          algorithm-expression: ds_${user_id % 2}
      order_tbl_inline:
        type: INLINE
        props:
          algorithm-expression: t_order_${order_id % 16}
    keyGenerators:
      snowflake:
        type: SNOWFLAKE
```

### 4.4 gbatis 侧 — 无改动

```go
// 应用侧只看到一个 MySQL 端口, 跟平时一样写 ORM 代码
db, _ := gorm.Open(mysql.Open("user:pass@tcp(ss-proxy:3307)/myapp_sharding"), &gorm.Config{})

db.Create(&Order{UserID: 42, OrderID: 9999})  // 自动路由到 ds_0.t_order_7
db.Where("user_id = ?", 42).Find(&orders)     // 自动广播/单库
```

### 4.5 备选方案：gorm sharding / gbatis 内置 sharding

`gitee.com/gbatis/gbatis/sharding` 模块已存在 ORM 内置实现，可用于
**轻量场景**（如单库分表、读多写少的简单分片）。但生产环境建议用 ShardingSphere。

| 维度 | ORM 内置 sharding | ShardingSphere-Proxy |
|------|--------------------|-----------------------|
| 部署复杂度 | 0（应用内） | 中（独立 Proxy） |
| 跨分片 JOIN | ❌ | ✅ |
| 分布式事务 | ❌ | ✅ (Seata 集成) |
| 影子库 / 压测 | ❌ | ✅ |
| 异构数据源 | ❌ | ✅ |
| 运维可观测性 | 弱 | 强（独立控制台） |
| 适合场景 | 简单分表 | 生产级分库分表 |

---

## 5. 选型速查表

| 场景 | 推荐方案 |
|------|----------|
| 单库单表 | mysql / postgres / sqlite (默认) |
| 国产化替换 MySQL | oceanbase (OB MySQL 模式) |
| 国产化替换 Postgres | gaussdb / kingbase |
| 读多写少、报表/分析 | ReadWritePlugin + Slave |
| 单库分表 (订单按月) | gbatis 内置 sharding |
| 复杂分库分表 (订单/支付/库存拆分) | **ShardingSphere-Proxy** |
| 数据脱敏 (合规) | mask tag + 自定义规则 |
| 部门数据隔离 | DeptScopePlugin + BaseEntity |

---

## 6. 版本

- gbatis v1.0.30+
- 对应 gorm v1.25.x
- 测试用例：mask (15) + readwrite (10) + dept_scope (10) + data_scope (5)