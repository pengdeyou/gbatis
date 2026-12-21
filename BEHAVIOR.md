# 跨语言行为规范（Behavior Spec）

本规范定义 gbatis 生态**五个实现**必须保持一致的行为：

| 实现 | 语言 | 模块 |
| --- | --- | --- |
| gbatis | Go | `gitee.com/gbatis/gbatis/v2` |
| jBatis | Java | `org.jbatis` |
| hbatis | PHP | `hbatis/hbatis` |
| pbatis | Python | `pbatis` |
| rsbatis | Rust | `rsbatis` |

每个条目有唯一编号（如 `B07`），各语言的**行为测试用同一编号命名**
（如 Go 的 `TestBehavior_B07_NullSemantics`、Java 的 `behavior_B07_NullSemantics`、
Rust 的 `behavior_b07_null_semantics`），便于逐条对照。

对照脚本：`tools/check_behavior.sh`

---

## B01 表名推导

**显式表名优先**：注册表 / `TableName()` 方法 / `#[Table]` > 推导值。

未显式声明时按类型名推导为**蛇形**。**是否复数化由各实现自行约定**
（表名只是约定，不影响语义；但同一实现内必须保持一致）：

- Go：`User` → `users`，`OrderItem` → `order_items`，`Category` → `categories`（y 结尾 → ies），
  `Person` → `people`（不规则复数）
- PHP：`User` → `user`（不复数）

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

> 支持情况：
> - Go：原生支持（嵌入结构体字段摊平）
> - Java：以**父类字段继承摊平**实现等价语义（父类列与子类列同表，父类 `@TableId` 生效）
> - PHP：`#[Embedded]` 属性标注嵌入对象，其字段**递归摊平**到宿主表
>   （列名取内部属性蛇形，可加 `prefix` 前缀；点路径 `base.tenantId` 读写；列名冲突报错；循环引用报错）
>
> **继承字段摊平（各语言等价语义）**：父类（基类）声明的字段与子类字段映射到同一张表。
> - Java：`ReflectionKit.getFieldList` 含父类**全部**字段（含 private）
> - PHP：PHP 的 `ReflectionClass::getProperties()` **不含父类 private 属性** → 直接遍历会静默丢字段；
>   需沿继承链补齐（`MetadataRegistry::collectProperties` + `Orm\PropertyAccessor` 按声明类反射读写）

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

标记为「忽略」的字段不参与列映射（不建列、不读写）。

- Go：`transient` / `ignore` 标签
- PHP：**不加任何映射注解**（`#[Column]` / `#[Id]` 等）的属性即不参与映射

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
  —— Go 特有约束；PHP / Java 读取后实体持明文，符合各自惯例

> 支持情况：Go 内置（AES-GCM + 盲索引）；PHP 内置（`EncryptedType` + `BlindIndexType`）；
> Java 暂未内置加密类型。

## B31 分片写入路由

分片表的写操作按分片键路由到目标**物理分片**（逻辑分片不落数据）。

> 「物理分片」是抽象概念：可以是同一库里的多张物理表，也可以是多个独立数据库。
> 各语言实现自行选择，但路由**语义**必须一致。
>
> - Go / Java：**物理表级分片**（同一库多张物理表）
> - PHP：**独立数据库级分片**（一个分片 = 一个独立 Engine）

- 分片键缺失（实体没有该列）→ 报错，不静默写入默认分片
- 分片键零值是**合法取值**（按算法路由，不等于「缺少分片键」）
- 批量写入按分片键**分组**后逐分片执行

## B32 分片查询命中

条件带分片键等值条件时，只查询命中的分片（不做全分片扫描）。

- 等值条件：`col = 值`
- IN 条件：按各值路由到对应分片，去重后合并
- OR 组合中的等值条件**不算命中**（无法保证该列等值成立）

## B33 分片广播查询

条件不带分片键时，广播到全部分片并**合并**结果。

- 结果按分片顺序依次追加
- 排序（ORDER BY）只在分片内生效（跨分片全局排序不属于本规范）
- 任一分片出错 → 整体报错

## B34 分片计数

统计行数时为**各分片之和**（带分片键时只统计命中的分片）。

## B35 分片条件更新与删除

条件里带分片键 → 只作用于命中的分片；不带 → 广播到全部分片。

- 受影响行数为各分片之和
- 事务只在单个分片内有效（跨分片事务不属于本规范）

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

## B36 跨分片全局排序

分片结果合并后必须做**全局排序**（分片内排序不构成全局有序）。

- 排序键按列名指定（`SortKey{Column, Desc}`）
- 比较规则：数值按大小、字符串按字典序、时间按先后
- 排序列不存在 → 报错（不静默忽略）

## B37 跨分片分页

分页语义 = 跨分片查询 → 全局排序 → 切片。

- 页码从 1 开始
- 总条数为**全部**匹配行数（不是当页条数）
- 越界页返回空页，总数不变

---

## 支持情况总览

下列是各实现当前**已通过**行为测试的条目（`tools/check_behavior.sh go php java java-rds python rust` 实测）；
这张总览表由 `tools/check_behavior_table.sh` 守卫，与各语言测试里的真实条目逐条核对，防文档漂移：

> `java` = **jBatis 自研新版**（`pbatis/jbatis`，主线）；`java-rds` = **jBatis 旧版 rds**
> （`jbatis`，MyBatis 增强版，已冻结）。

```
条目     B01 B02 B03 B04 B05 B06 B07 B08 B09 B10 B11 B12 B13 B14 B15
go       ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓
php      ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓
java     ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓
java-rds ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓
python    ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓
rust    ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓

条目     B16 B17 B18 B19 B20 B21 B22 B23 B24 B25 B26 B27 B28 B29 B30
go       ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓
php      ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓
java     ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓
java-rds ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ · ✓ ✓
python    ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓
rust    ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓ ✓

条目     B31 B32 B33 B34 B35
go       ✓ ✓ ✓ ✓ ✓
php      ✓ ✓ ✓ ✓ ✓
java     ✓ ✓ ✓ ✓ ✓
java-rds ✓ ✓ ✓ ✓ ✓
python    ✓ ✓ ✓ ✓ ✓
rust    ✓ ✓ ✓ ✓ ✓

条目     B36 B37
go       ✓ ✓
php      ✓ ✓
java     ✓ ✓
java-rds ✓ ✓
python    ✓ ✓
rust    ✓ ✓
```

- **·** = 该实现暂未覆盖（不等于行为不符，只是没写对应测试）
- **jBatis 自研新版（`java` 行）已覆盖 B01~B37 全部 37 条**；
  行为测试套件在 `jbatis-orm/src/test/java/org/jbatis/orm/behavior/`，
  方法名 `testBehavior_B<NN>_*`，共 63 项
- B03 嵌入结构体摊平：**Go** 原生支持；**PHP** 以 `#[Embedded]` 属性递归摊平支持；
  **Java** 以**父类字段继承摊平**、Python 以**单表继承**（父类字段与子类字段同表）
  实现等价语义；仅 **Rust** 不适用（无结构体嵌入/继承摊平概念）
- B31~B35 分片条目：PHP（会话级分片）与 Go（物理表级分片）已对齐，
  Java 侧（新版 jBatis）已实现**物理表级分片**
- B36 跨分片全局排序 / B37 跨分片分页：**Go / PHP / Java / Python 四者均已实现**
  （合并全部结果 → 全局排序 → 统一切片；分片内各自 LIMIT 会切错数据）
- **Rust（rsbatis）实现情况**：**37/37 全覆盖**。实现要点：
  - B03 嵌入字段摊平：嵌入结构体 derive `Flatten`（生成 `FLAT_COLUMNS`/`flat_values`/`from_flat_row`），
    宿主字段标 `#[rsbatis(embedded)]` → 摊平列参与运行时读写。
    **限制**：Rust 无反射 + 稳定版 `const fn` 不支持泛型 const 运算，故 `Entity::COLUMNS`
    常量只含宿主自有列；摊平列的 DDL 需手写（迁移工具不会自动为嵌入列建表），
    完整列名见嵌入类型的 `FLAT_COLUMNS`。
  - B08 忽略字段：`#[rsbatis(ignore)]`
  - B09 自动时间戳：`#[rsbatis(auto_create_time)]` / `auto_update_time`（需开 chrono feature）
  - B10~B12 逻辑删除：`#[rsbatis(soft_delete)]` + `delete::<T>()` 转 UPDATE +
    `delete_hard::<T>()` 物理删除 + `restore::<T>()` 恢复
  - B13 乐观锁：`#[rsbatis(version)]` + `UpdateStmt::version(col, current)`
  - B14 唯一零值：`#[rsbatis(unique)]` → 零值写 NULL
  - B20/B21 查询缓存：`QueryCache`（键 = 表名 + 实体类型 + SQL + 参数）；
    写操作后该表全部条目失效
  - B30 字段加密：core 的 `crypto` 模块（SHA-256 / HMAC-SHA256 自实现，零依赖）
  - B31~B37 水平分片：`rsbatis-orm::sharding`（物理表级分片，与 Go / Java 同一口径）
- **Python 逻辑删除实现（B10/B11/B12）**：`pbatis.ext.logic_delete` ——
  `logic_delete(model, column)` 声明后，查询 / 更新自动追加「列 = 未删除值」过滤，
  删除操作转为 `UPDATE 列 = 已删除值`（ORM 刷新路径经 `before_flush` 事件转换，
  Core 层经 `do_orm_execute` 事件转换）；`hard_delete()` 物理删除、
  `with_deleted()` 关闭过滤、`restore()` 恢复
- **Python 唯一索引零值（B14）**：`pbatis.ext.column_rules.zero_to_null(model)` ——
  唯一索引列的零值（数值 0 / 布尔 False / 空串）写 NULL
- **Python 查询缓存（B20/B21）**：`pbatis.ext.query_cache.QueryCache` ——
  按表分命名空间，键为 `表名:sha256(实体类型|sql|参数)`（同一张表的不同实体类型
  不共享条目）；`bind(session)` 后写操作自动整表失效
- **Python 分页（B19）**：`pbatis.orm.paginate(session, stmt, page, page_size)` ——
  `total` 为总行数，`items` 为当页数据，页码从 1 开始，非法参数回退默认值
- **Python 占位符风格（B24）**：按 **DBAPI 参数风格**实现
  （SQLite `?`、MySQL / PostgreSQL `%s`、Oracle / SQL Server 具名参数），
  与规范表里的原生风格（`@p1` 等）不完全等价，但「参数顺序与占位符出现顺序
  严格一致」这条核心约束一致
- Python 分片实现：`pbatis.ext.horizontal_shard` —— `ShardedSession.execute_sorted`
  （合并后全局排序）与 `ShardedSession.execute_page`（全局切片，返回当页 + 总数）；
  分页窗口二选一：显式 `page`/`page_size`，或语句自带 `offset()`/`limit()` 按全局解释
- Java 恢复实现（B12）：`BaseMapper.restoreById(id)` + `RestoreById` 注入器 ——
  SET 子句里**包含**逻辑删除列（普通更新里该列被结构性排除），
  WHERE 里**不带** `deleted = 0`（否则永远匹配不到已删除的行）；
  实体没有 `@TableLogic` 时调用会给出明确报错
- Java 关联实现（B29）：`@ManyToOne` 注解（`org.jbatis.rds.kernel.annotation`）+ 关联元数据
  `RelationInfo` + 写路径回填（`RelationFillSqlSource` 在**生成 SQL 之前**回填，
  否则插入语句里字段会因「值为空」而不参与拼接）；
  外键列已有非零值时**不覆盖**（显式值优先）
- Java 旧版分片实现（`java-rds`）：`org.jbatis.rds.extend.plugins.sharding` 包 ——
  `ShardRouter`（取模/哈希/区间）、`ShardTable`、`ShardingConfig`、`ShardingContext`、
  `ShardKeyResolver`（从实体或条件构造器解析分片键）、`ShardingTemplate`
  （routed / broadcast / broadcastCount / broadcastAffected / broadcastSorted /
  broadcastPage），表名改写复用既有的 `DistributedTableNameInnerInterceptor`
- **Java 新版（jBatis 自研）分片实现**：`org.jbatis.orm.sharding` 包 ——
  `ShardRouter`（mod / hash / range）、`ShardTable`、`ShardingConfig`、
  `ShardKeys`（只认 AND 组合下的等值 / IN，OR 分支不算命中）、`SortKey`、
  `ShardPage`、`ShardedSession`（persist / persistAll / selectList / count /
  update / delete / selectSorted / selectPage）；
  物理表逐分片执行，`Session` 提供 `update(entity, wrapper, tableName)`、
  `delete(entityClass, wrapper, tableName)`、`persistAll(entities, tableName)` 重载
- **Java 新版（B24 占位符风格）**：`org.jbatis.core.dialect.PlaceholderStyle`
  （JDBC `?` / PostgreSQL `$1` / Oracle `:1` / SQL Server `@p1`）+
  `Dialect.placeholderStyle()`；`org.jbatis.core.sql.SqlPlaceholders.rewrite(sql, style)`
  把 JDBC 风格 SQL 改写成方言原生风格，编号严格按占位符出现顺序递增
- **Java 新版（B30 字段加密）**：`org.jbatis.core.types.EncryptedStringType`
  （AES-256-GCM，写入加密 / 读取解密）+ `BlindIndexStringType`（HMAC-SHA256 摘要，
  确定性）；ORM 侧 `@Encrypted` / `@BlindIndex(source = ...)` 标注列；
  `org.jbatis.orm.query.TypeAwareConditions` 让盲索引列的查询参数按写入口径转成摘要，
  支持「按明文精确命中」（密文列本身仍无法等值查询）
