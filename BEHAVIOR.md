# 跨语言行为规范（Behavior Spec）

本规范定义 gbatis 生态四个实现**必须保持一致**的行为：

| 实现 | 语言 | 模块 |
| --- | --- | --- |
| gbatis | Go | `gitee.com/gbatis/gbatis/v2` |
| jBatis | Java | `org.jbatis` |
| hbatis | PHP | `hbatis/hbatis` |
| pbatis | Python | `pbatis` |

每个条目有唯一编号（如 `B07`），各语言的**行为测试用同一编号命名**
（如 Go 的 `TestBehavior_B07_NullSemantics`、Java 的 `behavior_B07_NullSemantics`），
便于逐条对照。

对照脚本：`tools/check_behavior.sh`

---

## B01 表名推导

实体类型名 → 蛇形 → 复数。

- `User` → `users`
- `OrderItem` → `order_items`
- `Category` → `categories`（以 y 结尾 → ies）
- `Person` → `people`（不规则复数）

显式表名优先：注册表 / `TableName()` 方法 > 推导值。

## B02 列名推导

字段名 → 蛇形。

- `UserName` → `user_name`
- `ID` → `id`
- `CreatedAt` → `created_at`

显式列名（`column:xxx`）优先于推导值。

## B03 嵌入结构体摊平

嵌入（非具名）结构体的字段与本体字段同级映射到同一张表。

```go
type Order struct {
    Base        // Base.TenantID → 列 tenant_id
    ID    uint  `gbatis:"column:id;primaryKey"`
}
```

## B04 主键

- 单列主键：`primaryKey` 标记
- 复合主键：多个字段标记 `primaryKey`，按**字段声明顺序**拼接 WHERE
- 无主键实体：主键相关操作（按主键查/更新/删除）报「没有主键」错误

## B05 自增主键回填

插入成功后，自增主键值必须回填到实体字段。

- 回填类型与字段类型一致（int / int64 / uint / uint64）
- 批量插入**不回填**（多值 INSERT 无法逐行取回自增 ID）

## B06 非自增主键

雪花 ID / UUID 等由应用生成的主键：

- 插入时若主键为零值，自动生成并写入
- 生成算法：Snowflake（1+41+10+12 位，毫秒时间戳）

## B07 NULL 语义

| 场景 | 行为 |
| --- | --- |
| 数据库 NULL → Go 零值 | 指针字段为 nil，值字段为零值 |
| Go 零值 → 数据库 | 默认写入零值（**不是 NULL**） |
| 空字符串 | 与 NULL **不同**，空串写入空串 |

## B08 忽略字段

`transient` / `ignore` 标记的字段不参与列映射（不建列、不读写）。

## B09 自动时间戳

- `autoCreateTime`：插入时若为零值则填当前时间
- `autoUpdateTime`：插入与更新时若为零值则填当前时间
- 显式设置的值不被覆盖

## B10 软删除标记

- `softDelete` / `logicDelete` 标记的字段为逻辑删除列
- 查询自动追加 `列 = 未删除值` 条件
- 默认未删除值 `0`、已删除值 `1`（全局可配）

## B11 逻辑删除的删除行为

- 默认：删除操作转为 `UPDATE 列 = 已删除值`
- 显式物理删除 API 必须单独提供
- 逻辑删除的记录仍可查询（需显式关闭过滤）

## B12 恢复

恢复操作把逻辑删除列置回未删除值。

## B13 乐观锁

- `version` 标记的字段为版本列
- 更新时 `version = version + 1`，且 WHERE 含 `version = 原值`
- 版本不匹配时影响行数为 **0**（不是报错）

## B14 唯一索引与零值

唯一索引列的零值必须写 **NULL**（否则多条记录互相冲突）。

## B15 事务语义

- 事务内操作全部成功才提交
- 回调返回错误 → 回滚
- 回滚后数据不可见（未提交事务内的修改对其他连接不可见）

## B16 批量插入返回行数

返回**受影响行数**（不是实体条数）。参数超限时自动拆批，总行数不变。

## B17 批量更新返回行数

返回受影响行数。条件不匹配任何行时返回 **0**。

## B18 条件更新 / 删除

- `UpdateWhere` / `DeleteWhere` 按条件影响多行
- 无 WHERE 条件时应被**拒绝**（防全表操作），除非显式允许

## B19 分页

- `total` 为满足条件的**总行数**（不受分页参数影响）
- `items` 为当前页数据
- 页码从 **1** 开始；页码或页大小非法时回退到默认值

## B20 缓存键

缓存键必须包含：

1. 表名
2. **实体类型**（同一张表映射不同实体类型时不能串数据）
3. SQL 文本与参数值

## B21 写入后缓存失效

对表的任何写操作（插入 / 更新 / 删除）后，该表的**全部**缓存条目失效。

## B22 表达式语义

| 表达式 | 语义 |
| --- | --- |
| `eq` / `ne` | `=` / `<>` |
| `gt` / `ge` / `lt` / `le` | `>` / `>=` / `<` / `<=` |
| `in` / `notIn` | `IN (...)` / `NOT IN (...)` |
| `between` | `BETWEEN ? AND ?`（含边界） |
| `like` | `LIKE`，通配符由调用方传入 |
| `isNull` / `notNull` | `IS NULL` / `IS NOT NULL` |
| `exists` / `notExists` | `EXISTS (...)` / `NOT EXISTS (...)` |

## B23 OR 条件优先级

AND 组与 OR 组之间是 **OR** 关系，AND 组内部是 **AND**：

```
where(a, or(b, c))  →  a = ? OR (b = ? AND c = ?)
```

## B24 占位符风格

| 方言 | 风格 |
| --- | --- |
| MySQL / SQLite / ClickHouse | `?` |
| PostgreSQL / Oracle 系 | `$1` / `:1` |
| SQL Server | `@p1` |

参数顺序必须与占位符出现顺序**严格一致**。

## B25 类型转换

| 数据库值 | Go 值 |
| --- | --- |
| 整数字符串 `"123"` | 123 |
| 布尔 `"1"` / `"true"` | true |
| 时间字符串（多种布局） | time.Time |
| `[]byte` 文本列 | string |

转换失败返回错误，不静默取零值。

## B26 未命中

按主键或条件查询未命中时：

- 返回「未命中」信号（布尔值或哨兵错误），**不是 nil 指针崩溃**
- 各语言用等价的惯用法表达（Go 用 `(T, bool, error)` 或 `ErrNoRows`）

## B27 列名大小写

列名匹配**大小写敏感**（按元数据中的列名精确匹配），查询结果中未匹配的列被忽略而非报错。

## B28 关联预加载

| 关联 | 外键位置 | 预加载行为 |
| --- | --- | --- |
| 一对多 | 目标表 | 目标表 `WHERE 外键 IN (主键集合)` |
| 一对一 | 目标表 | 同上，每个宿主取一条 |
| 多对一 | 当前表 | 目标表 `WHERE 主键 IN (外键集合)` |
| 多对多 | 中间表 | 中间表查配对 → 目标表查实体 → 回填 |

预加载**用两次查询**而非 JOIN（避免笛卡尔积）。

## B29 关联赋值写外键

`belongsTo` 关联对象已设置时，插入/更新自动把关联对象的主键写入外键列。
外键列已有非零值时**不覆盖**（显式值优先）。

## B30 字段加密

- 写入时加密，读取时解密
- 密文无法直接等值查询 → 用盲索引列（HMAC-SHA256 带密钥）
- 盲索引是确定性的（相同明文恒得相同摘要），才能用于等值查询
- 加密字段的转换**不回写实体字段**（回写明文不安全）

---

## 行为测试命名约定

各语言库中，行为测试文件统一命名 `behavior_*_test.*`（Go/Python）或
`BehaviorTest.java`（Java）/ `*BehaviorTest.php`（PHP），
测试方法名包含条目编号：

```
B01 → TestBehavior_B01_TableNameDerivation
B07 → TestBehavior_B07_NullSemantics
```

对照脚本按编号汇总四个语言的通过情况。
