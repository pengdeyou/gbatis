# GoBatis（新版 v2）

<p align="center">
  <strong>Go 语言的关系型数据库 ORM —— 与 pbatis / jBatis / hbatis 语法风格对齐</strong>
</p>

Go 版 FastAPI 式 ORM 的姊妹项目：用**贴近 PyBatis（pbatis）、jBatis、hbatis 的语法**，
在 Go 里写出类型安全、链式、可读性强的数据库代码。

## 📦 版本与分支

| 分支 / 标签 | 内容 |
| --- | --- |
| `master`（v1.0.x） | **旧版项目**，MyBatis-Plus 风格 QueryWrapper 体系，保持原样不动 |
| **`v2` 分支 / `v2.0.0` tag** | **本项目（新版）**，完全重写，语法对齐 pbatis / jBatis / hbatis |

按 Go 官方语义化导入版本规范，v2 的 module path 带 `/v2` 后缀（仓库地址不变）：

```bash
go get gitee.com/gbatis/gbatis/v2@v2.0.0
```

```go
import "gitee.com/gbatis/gbatis/v2"
```

## ✨ 设计目标

| 参照 | 借鉴的语法风格 |
| --- | --- |
| **pbatis（Python）** | 声明式实体、链式查询、惰性属性、`Model` 基类语义 |
| **jBatis（Java）** | `ClauseList` 不可变条件、`Query.where(...)` 覆盖/追加语义、分页对象 |
| **hbatis（PHP）** | 列引用快捷访问、`select()` 自动推断 FROM、`leftJoin` 语义 |
| **旧 gbatis（Go）** | `gbatis:"..."` struct tag 实体定义、链式 QueryWrapper |

## 📦 实体定义

用 struct tag 声明字段与列的映射，标签名向 Java 生态标准靠拢：

```go
type User struct {
	ID        uint      `gbatis:"column:id;primaryKey;autoIncrement"`
	Name      string    `gbatis:"column:name;size:100;notNull"`
	Email     string    `gbatis:"column:email;size:120;uniqueIndex"`
	Age       int       `gbatis:"column:age;default:0"`
	Status    int       `gbatis:"column:status;default:1"`
	CreatedAt time.Time `gbatis:"column:created_at;autoCreateTime"`
	UpdatedAt time.Time `gbatis:"column:updated_at;autoUpdateTime"`
	Deleted   bool      `gbatis:"column:deleted;default:false;softDelete"`
	Version   int64     `gbatis:"column:version;default:0;version"`

	Secret    string    `gbatis:"-"`                     // 完全不映射
	Note      string    `gbatis:"column:note;transient"` // 不参与持久化
}
```

### 标签速查

| 标签 | 含义 | 对应 Java 注解 |
| --- | --- | --- |
| `column:xxx` | 指定列名（`field:xxx` 为旧版兼容别名） | `@Column(name=...)` |
| `primaryKey` | 主键 | `@Id` / `@TableId` |
| `autoIncrement` | 自增主键，插入后自动回填 | `@GeneratedValue` |
| `autoCreateTime` | 插入时自动填入创建时间 | `@CreatedDate` |
| `autoUpdateTime` | 插入/更新时自动填入更新时间 | `@LastModifiedDate` |
| `softDelete` | 软删除标记列，查询自动过滤 | `@LogicDelete` |
| `version` | 乐观锁版本列 | `@Version` |
| `notNull` | 非空约束 | `@NotNull` |
| `size:64` | 字符串长度 | `@Column(length=64)` |
| `default:0` | 默认值 | `@ColumnDefault` |
| `uniqueIndex` | 唯一索引 | `@TableIndex(unique=true)` |
| `index` | 普通索引 | `@TableIndex` |
| `transient` | 不参与持久化 | `@Transient` |
| `-` | 完全忽略该字段 | —— |

### 表名推导

优先级：**显式注册** > **`TableName()` 接口** > **默认推导**（结构体名蛇形化 + 复数化）：

```go
// 方式一：实现接口
func (u *User) TableName() string { return "app_user" }

// 方式二：注册表名
gbatis.RegisterTable[User]("app_user")
```

`User` → `users`，`Category` → `categories`，`Box` → `boxes`，`News` → `news`（不可数名词不变化）。

### 嵌入结构体

匿名嵌入的结构体字段会被**摊平**到父表中：

```go
type Base struct {
	TenantID uint `gbatis:"column:tenant_id;notNull"`
}

type Order struct {
	Base
	ID     uint   `gbatis:"column:id;primaryKey"`
	Amount int64  `gbatis:"column:amount"`
}
```

## 🚀 快速开始

```go
package main

import (
	"context"
	"log"

	"gitee.com/gbatis/gbatis/v2"
)

func main() {
	ctx := context.Background()
	engine, err := gbatis.Open("mysql", "user:pass@tcp(127.0.0.1:3306)/demo")
	if err != nil {
		log.Fatal(err)
	}
	defer engine.Close()

	// 建表
	m := gbatis.NewMigrator(engine)
	if err := m.CreateTable(ctx, &User{}); err != nil {
		log.Fatal(err)
	}

	// 插入（自增主键自动回填，创建/更新时间自动填充）
	u := &User{Name: "张三", Email: "zhang@example.com", Age: 30, Status: 1}
	if _, err := gbatis.Insert(ctx, engine, engine.Dialect(), u); err != nil {
		log.Fatal(err)
	}
	log.Println("新用户 ID:", u.ID)

	// 链式查询
	users, err := gbatis.NewQuery[User]().
		Where(gbatis.Eq("status", 1)).
		Where(gbatis.Gt("age", 18)).
		OrderBy("created_at", gbatis.Desc).
		Limit(10).
		Find(ctx, engine)
	if err != nil {
		log.Fatal(err)
	}

	// 分页
	page, err := gbatis.NewQuery[User]().Paginate(ctx, engine, 1, 20)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("共 %d 条，第 %d 页 %d 条", page.Total, page.Page, len(page.Items))

	// 事务
	err = engine.TxFunc(ctx, func(tx *gbatis.Tx) error {
		if _, err := gbatis.Insert(ctx, tx, engine.Dialect(), u); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		log.Fatal(err)
	}
}
```

## 🔍 条件表达式

```go
gbatis.Eq("status", 1)              // status = ?
gbatis.Neq("status", 1)             // status <> ?
gbatis.Gt("age", 18)                // age > ?
gbatis.Ge("age", 18)                // age >= ?
gbatis.Lt("age", 60)                // age < ?
gbatis.Le("age", 60)                // age <= ?
gbatis.In("status", 1, 2, 3)        // status IN (?, ?, ?)
gbatis.NotIn("status", 0)           // status NOT IN (?)
gbatis.Between("age", 18, 60)       // age BETWEEN ? AND ?
gbatis.Like("name", "%张%")          // name LIKE ?
gbatis.NotLike("name", "%张%")       // name NOT LIKE ?
gbatis.IsNull("email")              // email IS NULL
gbatis.NotNull("email")             // email IS NOT NULL
gbatis.Raw("age + ? > ?", 1, 2)     // 原生 SQL 片段
```

组合：

```go
gbatis.And(expr1, expr2)   // (a AND b)
gbatis.Or(expr1, expr2)    // (a OR b)
gbatis.Not(expr)           // NOT (...)
gbatis.Exists("SELECT 1 FROM orders o WHERE o.user_id = users.id")
```

`Where` 与 `WhereOr` 的优先级正确处理 —— AND 组与 OR 组之间是 OR 关系：

```go
q := gbatis.NewQuery[User]().
    Where(gbatis.Eq("a", 1)).        // AND 组
    Where(gbatis.Eq("b", 2)).
    WhereOr(gbatis.Eq("c", 3))       // OR 组
// → WHERE (a = ? AND b = ?) OR (c = ?)
```

## 🔗 关联查询

### 关联定义

用 `relation:` 标签声明关联类型，`foreignKey` 指定外键：

```go
type User struct {
	ID     uint    `gbatis:"column:id;primaryKey;autoIncrement"`
	Name   string  `gbatis:"column:name;size:100"`
	CompanyID uint `gbatis:"column:company_id"`

	// 一对多：外键在目标表（orders.user_id → users.id）
	Orders   []Order   `gbatis:"relation:hasMany;foreignKey:user_id"`
	// 一对一：外键在目标表（profiles.user_id → users.id）
	Profile  *Profile  `gbatis:"relation:hasOne;foreignKey:user_id"`
	// 多对一：外键在当前表（users.company_id → companies.id）
	Company  *Company  `gbatis:"relation:belongsTo;foreignKey:company_id"`
	// 多对多：通过中间表（rel_user_role）
	Roles    []Role    `gbatis:"relation:manyToMany;foreignKey:user_id;joinTable:rel_user_role;joinForeignKey:user_id;joinTargetKey:role_id"`
}
```

| 关联类型 | 外键位置 | 说明 |
| --- | --- | --- |
| `hasMany` | 目标表 | 一对多（用户 → 订单） |
| `hasOne` | 目标表 | 一对一（用户 → 资料） |
| `belongsTo` | 当前表 | 多对一（订单 → 用户） |
| `manyToMany` | 中间表 | 多对多（用户 ↔ 角色） |

标签项：`relation`（类型）、`foreignKey`（外键列或 Go 字段名，两种都认）、`targetKey`（目标表主键，默认取目标主键）、
`joinTable`（中间表）、`joinForeignKey` / `joinTargetKey`（中间表两列）。

> **兼容旧版写法**：`gbatis:"foreignKey:UserID"`（不写 `relation:`）会按字段类型自动推导：
> 切片 → 一对多，指针 → 一对一，值类型 → 多对一。

### 预加载

预加载用**两次查询**完成（而不是 join），避免一对多时的笛卡尔积：

```go
users, err := gbatis.NewQuery[User]().
    Preload("Orders").        // 预加载订单
    Preload("Profile").       // 预加载资料
    Preload("Roles").         // 预加载角色（多对多）
    Find(ctx, engine)

// 嵌套预加载
users, err = gbatis.NewQuery[User]().
    Preload("Orders.Items").  // 用户 → 订单 → 订单明细
    Find(ctx, engine)
```

### 关联赋值自动写外键

`belongsTo` 关联在插入/更新时自动把关联对象的主键回填到外键列（外键已有值时不覆盖）：

```go
company := &Company{Name: "科技公司"}
gbatis.Insert(ctx, engine, d, company)

user := &User{Name: "张三"}
user.Company = company
gbatis.Insert(ctx, engine, d, user)
// → users.company_id 自动写入 company.ID
```

## ⚡ 批量操作

批量写入按**数据库参数上限自动拆批**（MySQL 900 / PostgreSQL 65535 / SQLite 999）：

```go
// 批量插入（多值 INSERT，超限自动拆成多条语句）
affected, err := gbatis.BatchInsert(ctx, engine, d, &users)

// 批量更新（按主键，自动包事务）
err = gbatis.BatchUpdate(ctx, engine, d, &users)

// 批量删除（按主键，自动包事务）
err = gbatis.BatchDeleteBy(ctx, engine, d, &users)
```

> ⚠️ 批量插入**不回填自增主键**（多值 INSERT 无法逐行取回自增 ID），
> 需要主键时请在插入后按业务键查回，或使用自增主键之外的显式主键。

## 🔐 TypeHandler（自定义类型转换）

对齐 MyBatis-Plus 的 `typeHandler` 机制：字段用 `typeHandler:xxx` 指定转换器名，转换器全局注册。

```go
type User struct {
	ID     uint         `gbatis:"column:id;primaryKey;autoIncrement"`
	Attrs  UserAttrs    `gbatis:"column:attrs;typeHandler:json"`   // 结构体 ↔ JSON
	Token  string       `gbatis:"column:token;typeHandler:aes"`    // 字段级加密
	Avatar []byte       `gbatis:"column:avatar;typeHandler:base64"`
}
```

内置转换器：`json`（结构体/切片 ↔ JSON 文本）、`base64`、`hex`。
加密转换器需自行注册并保管密钥：

```go
gbatis.RegisterTypeHandler("aes", gbatis.NewAESHandler("你的密钥"))
```

自定义转换器实现 `TypeHandler` 接口：

```go
type TypeHandler interface {
    ToDB(src any) (any, error)              // Go 值 → 数据库值
    FromDB(src any, dest reflect.Value) error // 数据库值 → Go 值
}
```

## 🎯 MyBatis-Plus 风格 Wrapper

### 条件构造器（QueryWrapper）

```go
list, err := gbatis.NewQueryWrapper[User]().
    Eq("status", 1).            // 等值
    Ne("type", 0).              // 不等
    Gt("age", 18).              // 大于
    Ge("age", 18).              // 大于等于
    Lt("age", 60).              // 小于
    Le("age", 60).              // 小于等于
    In("city", "深圳", "广州").   // IN
    NotIn("city", "深圳").       // NOT IN
    Between("age", 18, 60).     // BETWEEN
    NotBetween("age", 18, 60).  // NOT BETWEEN
    Like("name", "%张%").        // LIKE
    NotLike("name", "%张%").     // NOT LIKE
    LikeLeft("name", "三").      // %三
    LikeRight("name", "张").     // 张%
    IsNull("email").            // IS NULL
    NotNull("email").           // IS NOT NULL
    Exists("SELECT 1 FROM orders o WHERE o.user_id = users.id").
    OrderByDesc("created_at").
    GroupBy("city").
    Select("id", "name").
    Distinct().
    Limit(10).
    Find(ctx, engine)
```

**Lambda 版本**用 Go 字段名（自动转列名，字段不存在直接报错）：

```go
list, err := gbatis.NewLambdaQuery[User]().
    Eq("Status", 1).
    Gt("Age", 18).
    OrderByDesc("CreatedAt").
    Find(ctx, engine)
```

### 更新与删除（UpdateWrapper）

```go
n, err := gbatis.NewUpdateWrapper[User]().
    Set("status", 2).
    Set("score", 100).
    Eq("id", 1).
    Update(ctx, engine, dialect)

n, err = gbatis.NewUpdateWrapper[User]().
    Eq("city", "深圳").
    Delete(ctx, engine, dialect)
```

### Service 层

```go
svc := gbatis.NewService[User](engine)

users, err := svc.List(ctx, gbatis.NewQueryWrapper[User]().Eq("status", 1))
one,   err := svc.GetById(ctx, 1)
page,  err := svc.ListByPage(ctx, wrapper, 1, 20)
n,     err := svc.Save(ctx, &User{Name: "张三"})
n,     err := svc.SaveBatch(ctx, users)
n,     err := svc.UpdateById(ctx, &User{ID: 1, Status: 2})
n,     err := svc.Update(ctx, wrapper, &User{Score: 50})
n,     err := svc.RemoveById(ctx, 1)
n,     err := svc.Remove(ctx, wrapper)
```

> `UpdateById` / `Update` 只更新**非零字段**（与 MyBatis-Plus 默认策略一致）；
> 事务中用 `gbatis.NewServiceWithTx[T](tx)`。

## 🔀 多数据源与读写分离

对齐 MyBatis-Plus 的 `DynamicDataSource`。

```go
master, _ := gbatis.Open("mysql", masterDSN)
slave1, _ := gbatis.Open("mysql", slaveDSN1)
slave2, _ := gbatis.Open("mysql", slaveDSN2)

multi := gbatis.NewMultiEngine(master, slave1, slave2)
multi.SetReadWriteSplit(true)   // 写走主库，读轮询从库
multi.Register("replica", slave1) // 注册命名数据源
```

### 动态指定数据源

```go
ctx = gbatis.WithDataSource(ctx, "replica")
users, err := gbatis.FindBy[User](ctx, multi, dialect)
```

优先级：`context` 显式指定 > 读写分离规则（写→主库，读→从库轮询）。

### 行为说明

- **写操作**（INSERT / UPDATE / DELETE）始终走主库
- **读操作**（SELECT）在开启读写分离后轮询从库
- **事务固定在主库**（跨库事务不成立）
- 未注册的数据源名默认**回落主库**（高可用优先），`multi.SetStrictRouting(true)` 可改为直接报错
- `multi.Validate()` 用于启动时校验配置

> ⚠️ 拦截器链统一使用**主库**的链与方言：ORM 层先改写 SQL 再执行，
> 若两者各自路由会导致「改写落在 A 库、执行落到 B 库」的不一致。

## 🗑️ 逻辑删除（对齐 MyBatis-Plus @TableLogic）

```go
type User struct {
    ID      uint   `gbatis:"column:id;primaryKey;autoIncrement"`
    Name    string `gbatis:"column:name;size:100"`
    Deleted int    `gbatis:"column:deleted;softDelete"`     // 标记逻辑删除字段
}
```

- **查询自动过滤**：默认追加 `deleted = 未删除值`，软删除的数据查不到
- **删除自动转逻辑删除**：实体含软删除字段时，`DeleteBy` / `DeleteWhere` 转成 UPDATE
- **全局配置**：

```go
gbatis.SetLogicDeleteConfig(gbatis.LogicDeleteConfig{
    Field:          "deleted",   // 全局指定逻辑删除列，实体无需写标签
    DeleteValue:    1,           // 已删除的值
    NotDeleteValue: 0,           // 未删除的值
    Timestamp:      false,       // true 则删除时写入当前时间戳
})
gbatis.SetAutoLogicDelete(false)  // 关闭自动逻辑删除（恢复物理删除）
```

- **显式操作**：

```go
gbatis.DeleteLogicBy(ctx, engine, dialect, user)    // 按主键逻辑删除
gbatis.DeleteLogicWhere(ctx, engine, dialect, "users", gbatis.Eq("id", 1))
gbatis.RestoreLogicBy(ctx, engine, dialect, user)   // 恢复
gbatis.PhysicalDeleteBy(ctx, engine, dialect, user) // 物理删除（忽略逻辑删除）
gbatis.NewQuery[User]().WithoutLogicDelete().Find(ctx, engine) // 查已删除数据
```

Service 层对应 `RemoveLogic` / `RemoveLogicBy` / `Restore` / `RemovePhysical`。

## 📐 字段策略（对齐 MyBatis-Plus @TableField）

### 自动填充策略（fill）

```go
type User struct {
	CreatedBy string `gbatis:"column:created_by;fill:insert"`        // 仅插入时填充
	UpdatedBy string `gbatis:"column:updated_by;fill:update"`        // 仅更新时填充
	Operator  string `gbatis:"column:operator;fill:insert_update"`   // 插入与更新都填充
}
```

配合 MetaHandler 的**逐字段回调**：

```go
gbatis.SetMetaHandler(gbatis.MetaHandlerFunc{
	FieldInsertFillFunc: func(ctx context.Context, meta *gbatis.ModelMeta, f *gbatis.FieldMeta, entity any) error {
		if f.Name == "CreatedBy" {
			return gbatis.FillField(entity, f.Column, currentUser)
		}
		return nil
	},
})
```

### 写入策略（updateStrategy / insertStrategy）

```go
type User struct {
	Remark   string `gbatis:"column:remark;updateStrategy:not_null"`  // 零值不更新
	Nickname string `gbatis:"column:nickname;insertStrategy:not_null"` // 零值不插入（写 NULL）
}
```

> **与 MyBatis-Plus 的差异**：MP 默认 `not_null`（零值不写入），
> gbatis 保留「总是写入」的历史行为以避免升级即破坏 —— 需要零值不写入时**显式声明**。
> 声明 `insertStrategy:not_null` 的列，建表时**自动不加 NOT NULL**（否则插 NULL 必然冲突）。

## 🔐 加密字段的盲索引查询

密文无法直接用 WHERE 精确匹配。盲索引方案：把 HMAC-SHA256 摘要存到同表的哈希列。

```go
type User struct {
	Token     string `gbatis:"column:token;typeHandler:aes"`          // 密文列
	TokenHash string `gbatis:"column:token_hash;typeHandler:blind:token"` // 盲索引（基于 token 字段）
}

gbatis.RegisterTypeHandler("aes", gbatis.NewAESHandler("加密密钥"))
gbatis.RegisterTypeHandler("blind", gbatis.NewBlindIndexHandler("索引密钥", "aes"))

// 查询
hash := gbatis.BlindIndex("aes", "索引密钥", "明文")
users, _ := gbatis.FindBy[User](ctx, e, d, gbatis.Eq("token_hash", hash))
```

- `typeHandler:blind:token` 中的 `token` 是**源字段**（Go 字段名或列名都认），
  哈希列的值由该字段的明文算出
- 摘要用 **HMAC-SHA256 带密钥**，避免彩虹表攻击
- 盲索引是**确定性**的（相同明文恒得相同摘要），才能用于等值查询

## 🔌 拦截器链（MyBatis-Plus InnerInterceptor 体系）

拦截器在 SQL 执行前统一改写 SQL 与参数，按注册顺序链式生效（前一���的输出是后一个的输入）。

```go
engine, _ := gbatis.Open("mysql", dsn,
    gbatis.WithInterceptors(
        gbatis.NewTenantInterceptor(gbatis.Tenant{Column: "tenant_id", Value: currentTenantID}),
        gbatis.NewBlockAttackInterceptor(),
    ))
```

内置拦截器：

| 拦截器 | 作用 |
| --- | --- |
| `NewTenantInterceptor` | **多租户**：SELECT/UPDATE/DELETE 自动追加 `tenant_id = ?`，INSERT 自动补租户列 |
| `NewBlockAttackInterceptor` | **全表操作防护**：拒绝没有 WHERE 的 UPDATE / DELETE |
| `NewDynamicTableInterceptor` | **动态表名**：按上下文把表名改写为分表名 |
| `NewPaginationInterceptor` | **分页上限**：限制单页最大条数（防止超大 LIMIT） |
| `NewOptimisticLockInterceptor` | **乐观锁**：UPDATE 自动 `version = version + 1` 并把版本加入 WHERE |

多租户用法：

```go
tenant := gbatis.NewTenantInterceptor(gbatis.Tenant{Column: "tenant_id", Value: 1001})
// 切换租户
tenant.SetTenant(1002)
// 跳过某些表
gbatis.NewTenantInterceptor(gbatis.Tenant{Value: 1, SkipTables: []string{"dict"}})
```

> 拦截器是 **SQL 层**改写，不回填 Go 实体字段；需要回填请用自动填充（见下）。

## 🧩 自动填充（MetaObjectHandler）

对齐 MyBatis-Plus 的 `MetaObjectHandler`，用于填充数据库无法生成的字段（创建人、租户 ID 等）：

```go
gbatis.SetMetaHandler(gbatis.MetaHandlerFunc{
    InsertFillFunc: func(ctx context.Context, meta *gbatis.ModelMeta, entity any) error {
        return gbatis.FillFields(entity, map[string]any{
            "created_by": currentUser,
            "tenant_id":  currentTenantID,
        })
    },
    UpdateFillFunc: func(ctx context.Context, meta *gbatis.ModelMeta, entity any) error {
        return gbatis.FillField(entity, "updated_by", currentUser)
    },
})
```

`FillField` / `FillFields` 按**列名**赋值，列不存在直接报错。

## 🧩 水平分表（分片）

把一张逻辑表拆成多张物理表（`users_0` ~ `users_7`），写操作按**分片键**路由，
不带分片键的读操作广播到全部分片并合并结果。

```go
import "gitee.com/gbatis/gbatis/v2/sharding"

// 逻辑表 users，4 个分片，按 user_id 取模
cfg := sharding.NewConfig(
    sharding.NewTable("users", 4, sharding.ModRouter{}, "user_id"),
)
sh := sharding.New(engine, gbatis.MySQLDialect{}, cfg)

// 建表：逻辑表 + 4 张物理表（结构一致，仅表名不同）
sharding.CreateTables(ctx, engine, cfg, &User{})

// 写入：按 user_id 落到 users_0 ~ users_3
sharding.Insert(ctx, sh, &User{UserID: 42, Name: "张三"})

// 查询：WHERE 带分片键 → 只查命中的分片
sharding.FindBy[User](ctx, sh, gbatis.Eq("user_id", 42))

// 查询：WHERE 不带分片键 → 广播全部分片并合并
sharding.FindBy[User](ctx, sh, gbatis.Eq("status", 1))

// 统计：各分片之和
sharding.CountBy[User](ctx, sh)
```

支持的 API：`Insert` / `Save` / `Update` / `DeleteBy` / `BatchInsert` /
`Get` / `FindBy` / `FindOneBy` / `CountBy` / `UpdateWhere` / `DeleteWhere`。
未配置分片的表会**退化为普通 CRUD**，可以混用。

跨分片场景还需要**全局排序与分页**（分片内排序不构成全局有序）：

```go
// 合并全部分片后按 age 升序
list, err := sharding.FindByOrder[User](ctx, sh, sharding.SortKey{Column: "age"})

// 排序后取第 2 页（每页 2 条），同时返回总条数
page, total, err := sharding.FindByPage[User](ctx, sh, sharding.SortKey{Column: "age", Desc: true}, 2, 2)
```

### 路由算法

| 路由器 | 说明 | 示例 |
| --- | --- | --- |
| `ModRouter` | 取模（整数直接取模，字符串按哈希取模） | `user_id=42` → `42 % 4 = 2` |
| `HashRouter` | FNV-1a 哈希取模 | 字符串键分布更均匀 |
| `RangeRouter` | 区间路由 | `Boundaries: []int64{0, 100, 500}` |
| `TimeRouter` | 时间窗口（按天 / 月 / 年） | 订单表按天分表 |
| `FuncRouter` | 自定义函数 | 任意策略 |

```go
sharding.NewTable("orders", 8, sharding.TimeRouter{}, "created_at")
sharding.NewTable("users", 4, sharding.FuncRouter{Fn: func(key any, count int) (int, bool) {
    return hashUser(key) % count, true
}}, "user_id")
```

### 行为约定

- 物理表名默认 `<逻辑表>_<序号>`，可用 `Pattern` 自定义（如 `t_{logical}_{index}`）
- **表名改写发生在拦截器链之后** —— 多租户、动态表名等插件看到的仍是逻辑表名
- 分片键零值是**合法取值**（照常路由）；实体缺少分片键列才报错
- `IN` 条件按各值路由到对应分片后合并；`OR` 分支里的等值条件不算命中
- 跨分片的 `ORDER BY` 只在分片内生效（全局排序需应用层处理）
- 分库分表：`sh.WithEngines(engine1, engine2, ...)` 按分片序号选择连接

## 📋 查询能力

```go
gbatis.NewQuery[User]().
    Select("id", "name").
    Distinct().
    Alias("u").
    LeftJoin("orders o", "o.user_id = u.id").
    Where(...).
    GroupBy("status").
    Having(...).
    OrderBy("age", gbatis.Desc).
    Page(2, 20).          // 每页 20 条，第 2 页
    Limit(10).Offset(30). // 或直接用 Limit/Offset
    ForUpdate()           // 行锁
```

顶层函数式 API：

```go
gbatis.FindBy[User](ctx, engine, dialect, exprs...)
gbatis.FindOneBy[User](ctx, engine, dialect, exprs...)
gbatis.Get[User](ctx, engine, dialect, id)
gbatis.CountBy[User](ctx, engine, dialect, exprs...)
gbatis.Insert(ctx, engine, dialect, entity)
gbatis.Save(ctx, engine, dialect, entity)     // 有主键则更新，否则插入
gbatis.Update(ctx, engine, dialect, entity)
gbatis.DeleteBy(ctx, engine, dialect, entity)
gbatis.DeleteWhere(ctx, engine, dialect, "users", exprs...)
gbatis.UpdateWhere(ctx, engine, dialect, "users", map[string]any{"status": 2}, exprs...)
```

## 🧩 特性

| 特性 | 说明 |
| --- | --- |
| **自动时间戳** | `autoCreateTime` / `autoUpdateTime` 自动填充 |
| **自增主键回填** | 插入后自动写回实体字段 |
| **软删除** | `softDelete` 标记列，查询自动过滤，`DeleteSoft` / `RestoreSoft` |
| **乐观锁** | `version` 字段，`VersionedUpdate` 带版本条件更新，冲突返回 0 行 |
| **唯一索引零值转 NULL** | 避免多条默认空值互相冲突（与 Hibernate 行为一致） |
| **嵌入结构体摊平** | 匿名嵌入的字段自动映射到同一张表 |
| **多方言** | MySQL / PostgreSQL / SQLite，编号占位符与标识符引号自动适配 |
| **事务** | `TxFunc` 闭包式事务，panic 自动回滚 |
| **表结构迁移** | 按实体元数据生成建表 DDL、`AddColumn` / `DropColumn` / `TableExists` |
| **关联查询** | 一对一 / 一对多 / 多对一 / 多对多，`Preload` 预加载（两次查询，无笛卡尔积）+ 嵌套预加载 |
| **关联赋值** | `belongsTo` 关联在插入/更新时自动回填外键 |
| **批量操作** | `BatchInsert` / `BatchUpdate` / `BatchDeleteBy`，按数据库参数上限自动拆批 |
| **TypeHandler** | 自定义类型转换：内置 JSON / Base64 / Hex，可注册 AES-GCM 字段级加密 |
| **Wrapper** | MyBatis-Plus 风格条件构造器：QueryWrapper / UpdateWrapper / Lambda 版本（Go 字段名） |
| **Service** | MyBatis-Plus 风格服务层：List / GetById / Save / UpdateById / Remove 等 |
| **拦截器链** | SQL 改写链：多租户 / 全表防护 / 动态表名 / 分页上限 / 乐观锁 |
| **自动填充** | MetaObjectHandler：插入与更新前按列名回填字段 |
| **逻辑删除** | @TableDelete 式软删除：查询自动过滤、删除自动转 UPDATE、全局值配置 |
| **批量保存** | `SaveOrUpdateBatch`：主键为空走 INSERT，已存在走 UPDATE |
| **多数据源** | `MultiEngine`：读写分离、从库轮询、`WithDataSource` 动态指定 |
| **count 优化** | 分页统计自动剥离 ORDER BY、简单查询直接 `COUNT(*)`（对齐 MP optimizeCountSql） |
| **字段策略** | `fill` 填充策略、`updateStrategy` / `insertStrategy` 写入策略（对齐 MP @TableField） |
| **盲索引** | 加密字段的 HMAC 摘要列，可被 WHERE 精确命中 |
| **水平分表** | `sharding` 包：分片键路由、跨分片广播合并、批量按分片分组 |

## 🧩 与旧版（v1）的关系

本项目是 v1 系列的**完全重写**，不是渐进式升级：

| 维度 | v1（master 分支） | v2（本分支） |
| --- | --- | --- |
| 查询风格 | QueryWrapper / Lambda 链式 | `Where` / `OrderBy` / `Page` 语义化链式 |
| 条件体系 | `QueryWrapper.eq(...)` 等方法 | `gbatis.Eq(...)` / `gbatis.And(...)` 表达式对象 |
| 实体定义 | `gbatis:"field:xxx;primaryKey"` | `gbatis:"column:xxx;primaryKey"`（`field:` 仍兼容） |
| 依赖 | 引入 mysql / mssql 等驱动 | **核心零第三方依赖**，驱动由使用方引入 |

`field:` 标签作为旧版兼容别名仍可使用，新代码建议统一用 `column:`。

## 🗄 支持的数据库

| 数据库 | 方言 | 驱动 |
| --- | --- | --- |
| MySQL 5.7+ / 8.x | `MySQLDialect` | `github.com/go-sql-driver/mysql` |
| PostgreSQL 12+ | `PostgresDialect` | `github.com/lib/pq` 或 `pgx` |
| SQLite 3.35+ | `SQLiteDialect` | `modernc.org/sqlite`（纯 Go） |

方言可自动按驱动名推断，也可显式指定：

```go
gbatis.Open("postgres", dsn, gbatis.WithDialect(gbatis.PostgresDialect{}))
```

## 📁 项目结构

gbatis 分为多个 `gitee.com/gbatis/gbatis-*` 子项目，依赖方向单向、无循环：

| 项目 | 模块路径 | 职责 |
| --- | --- | --- |
| **gbatis**（核心） | `gitee.com/gbatis/gbatis/v2` | ORM 核心：元数据、表达式、方言、查询、CRUD、缓存、迁移 |
| **gbatis-driver** | `gitee.com/gbatis/gbatis-driver/v2` | 数据库驱动与方言：ClickHouse / SQL Server / Oracle / 国产库 / MongoDB |
| **gbatis-codegen** | `gitee.com/gbatis/gbatis-codegen/v2` | 从库表结构反向生成 Go 实体（含 CLI） |

```
gitee.com/gbatis/gbatis-driver/v2   ──▶  gitee.com/gbatis/gbatis/v2
gitee.com/gbatis/gbatis-codegen/v2  ──▶  gitee.com/gbatis/gbatis/v2
```

### 核心库内部分层

核心库按职责分为子包，根包 `gbatis` 是**门面层**（统一重导出，用户只需 import 一个包）：

```
gbatis/
├── gbatis.go       门面层：重导出全部常用 API
├── internal/       底层工具（不对外承诺 API）
├── metadata/       实体元数据：tag 解析、表名推导、关联定义
├── expr/           条件表达式体系（含表达式内省）
├── dialect/        SQL 方言抽象与内置方言（MySQL/PG/SQLite）
├── mapper/         结果映射与类型转换
├── engine/         引擎、连接池、事务、多数据源
├── cache/          一级 / 二级缓存
├── query/          链式查询构造器与关联预加载
├── orm/            增删改查、批量操作、软删除、乐观锁
├── session/        带缓存的查询作用域
├── migrator/       表结构迁移
├── idgen/          雪花 ID 生成器
├── typehandler/    内置类型转换器（JSON / Base64 / Hex / AES）
├── interceptor/    SQL 拦截器链（多租户 / 全表防护 / 乐观锁 / 自动填充）
├── wrapper/        MyBatis-Plus 风格条件构造器
├── service/        MyBatis-Plus 风格服务层
├── sharding/       水平分表：路由算法、物理表改写、跨分片聚合
└── repository/     与存储形态无关的仓储契约
```

依赖方向自底向上单向流动：

```
internal → metadata → dialect → expr
                ↓         ↓        ↓
             mapper → engine → query → orm
                            ↓       ↓
                          cache → session
```

> **Go 版本要求 1.24+**：门面层使用泛型类型别名（`gbatis.Query[T]`、`gbatis.Page[T]`），
> 该特性自 Go 1.24 起默认可用。

## 🧭 跨语言行为一致性

五个实现（gbatis / jBatis / hbatis / pbatis / rsbatis）共享同一套**行为规范**与编号化行为测试：

- 规范：[BEHAVIOR.md](BEHAVIOR.md)（B01~B37，覆盖表名推导、NULL 语义、软删除、乐观锁、
  缓存键、表达式语义、关联预加载、字段加密、水平分片等）
- 对照脚本：`tools/check_behavior.sh` —— 逐条汇总各语言的通过情况

```bash
tools/check_behavior.sh          # 全部语言
tools/check_behavior.sh go java  # 指定语言
```

- **覆盖表守卫**：`tools/check_behavior_table.sh` —— 把 `BEHAVIOR.md` 里的手写总览表
  与各语言测试文件里**真实存在的 B 编号**逐条核对。改了测试忘改表 → 当场抓；
  表里打勾但测试没写 → 也抓。与 `check_behavior.sh` 互补（后者跑真实测试，前者防文档漂移）。

```bash
tools/check_behavior_table.sh          # 全部语言（go/php/java/java-rds/python/rust）
tools/check_behavior_table.sh go php   # 指定语言
```

- CI：`.github/workflows/corpus.yml` —— 五个语言各一个 job，跑各自的行为测试 +
  四层 SQL 语料对照 + Wrapper 语料对照（`push` 到 v2 / PR / 手动触发）

> 各语言仓库的位置可用环境变量覆盖：`GBATIS_GO` / `GBATIS_JAVA` / `GBATIS_PHP` /
> `GBATIS_PYTHON` / `GBATIS_RUST`（CI 里各仓库 checkout 到不同目录时用）。

各语言的行为测试用同一编号命名（Go: `TestBehavior_B01_*`、Java: `testBehavior_B01_*`），
未实现显示 `?`，仓库不存在显示 `-`。

实际结果（`tools/check_behavior.sh go php java`）：

```
go  : pass=37 fail=0 none=0
php : pass=37 fail=0 none=0    ← B03 以 #[Embedded] 递归摊平实现
java: pass=37 fail=0 none=0
rust: pass=37 fail=0 none=0    ← B03 以 #[derive(Flatten)] + embedded 摊平实现
```

> Java 一列指的是 **jBatis 自研新版**（`pbatis/jbatis`）；旧版 rds 用 `java-rds` 指定。

## 🧪 跨语言 SQL 语料一致性

五个实现还共享同一份**语言无关的 SQL 语料**（`pbatis/test/sql_corpus/corpus.json`，
157 条语句 / 17 类写法），按四层复现：

| 层 | 做什么 |
| --- | --- |
| ① 执行层 | 语句在 SQLite 上**真实跑通**，断言结果与语料 expect 一致 |
| ② 编译层 | 同一批语句按目标方言渲染，验证占位符风格与方言语法片段 |
| ③ ORM 对照层 | 用各语言自己的 **ORM / 表达式 API** 表达同一批语句，结果一致 |
| ④ 分片层 | 用各语言自己的分片 API 表达同一批意图，断言**结果集合**一致 |

- 对照脚本：`tools/check_corpus.sh` —— 汇总各语言四层的通过情况
  （同时核对各家语料副本的 md5 与基准一致 ✓ —— **语料分叉会被当场抓出来** ✓）

```bash
tools/check_corpus.sh          # 全部语言
tools/check_corpus.sh go php   # 指定语言
```

CI 里同样跑（见 `.github/workflows/corpus.yml`）✓

```
LANG     语料一致  执行层        编译层        ORM 对照层    分片层
--------------------------------------------------------------------
go       ✓        PASS(143)      PASS(157)      PASS(12)      PASS(9)
php      ✓        PASS(143)      PASS(157)      PASS(11)      PASS(9)
java     ✓        PASS(143)      PASS(157)      PASS(11)      PASS(9)
python   ✓        PASS(143)      PASS(157)      PASS(21)      PASS(9)
rust     ✓        PASS(143)      PASS(157)      PASS(11)      PASS(1)
```

> **五家全齐了** ✓（2026-12-21 补上 Python 的分片层 ✓ —— 此前它是 SKIP ✓
> 留空 = SKIP 而不是 PASS ✓ —— 否则就是假绿 ✓ → 现在 9 条分片用例五家都能跑 ✓）。
> Python 侧是**独立数据库级**分片（每分片一个 engine ✓），Go / Java / PHP / Rust 是
> 「同库多张物理表」✓ —— 模型不同但**语义一致** ✓（只断言与路由算法无关的不变量 ✓）。

> 运行依赖：`go`（/usr/local/bin）、`maven`（/Library/Maven/bin）、`python`（pbatis/.venv）、
> `php` + `vendor/bin/phpunit`。工具链路径可用环境变量覆盖：
> `GO_BIN` / `PHP_BIN` / `PYTHON_BIN` / `CARGO_BIN` / `MVN_BIN`，
> 以及 `MAVEN_FLAGS`（默认 `-o -B` 走本地仓库离线 ✓；CI 上要联网拉依赖 → 设成 `-B` ✓）。

## 🔗 跨语言 Wrapper 语料一致性

五家还共享同一份 **Wrapper 条件语料**（`wrapper_corpus/corpus.json`，12 条用例 ✓
比较 ×6 · 模糊 ×4 · 集合与区间 · 空值 · OR 分组 · AND 组合 · 取反 · 投影排序 ·
更新设置 ×2 · 空条件 ✓）—— 各语言按同一批 `ops` 构造自己的 Wrapper ✓
再断言**结构**一致 ✓：

| 断言 | 为什么可比 |
| --- | --- |
| 叶子谓词数 | 各语言嵌套方式不同（Java/Go 嵌套 AND 组 ✓ PHP/Python/Rust 摊平 ✓）→ 顶层条数天然对不上 ✓ **叶子数各语言一定相同** ✓ |
| 参数条数与值（顺序也一致） | 绑定参数与方言无关 ✓ |
| 更新场景的设置列数 | 同样是结构 ✓ |

> **不断言 SQL 串** ✓ —— 各语言的引号 / 占位符风格不同 ✓（`?` / `$1` / `:1` / `@p1` ✓），
> SQL 文本天然对不上 ✓ —— 结构才是可比的那部分 ✓。

- 对照脚本：`tools/check_wrapper_corpus.sh` —— 同样核对各家副本 md5 ✓

```bash
tools/check_wrapper_corpus.sh          # 全部语言
tools/check_wrapper_corpus.sh go java  # 指定语言
```

```
LANG     语料一致  用例数    结果
-------- ------------ -------- --------
go       ✓          12        PASS
php      ✓          2         PASS
java     ✓          2         PASS
python   ✓          2         PASS
rust     ✓          2         PASS
```

> 用例数口径各语言不同 ✓（Go 是逐条子测试 ✓ 其余是少量测试函数内循环 ✓）→ 只看 PASS/FAIL ✓。

## ⚡ 性能

内置完整的基准套件（SQL 生成、元数据、CRUD、Wrapper、缓存命中、关联预加载）：

```bash
go test -run XXX -bench . -benchtime 200x -count=1 .
```

基线数据与性能剖析结论见 [BENCHMARK.md](BENCHMARK.md)。

已实施的优化：表达式渲染去 `fmt.Sprintf`、方言标识符引用缓存、
WHERE 条件组直接写入 Builder、结果集扫描复用缓冲区
（`BuildSQL` 分配从 25 降到 19 allocs）。

## 🧪 测试

```bash
go test ./...              # 全部测试（使用内存 SQLite，无需外部依赖）
go test -v ./...           # 显示明细
go test ./... -cover       # 覆盖率
```

测试分两层：各子包的纯单元测试（SQL 生成、tag 解析、表达式、缓存、雪花 ID），
以及根包的端到端集成测试（CRUD、事务、迁移、软删除、乐观锁、缓存、TypeHandler、批量）。

## 📄 License

MIT
