# Wrapper 规范（MyBatis-Plus 风格 · 家族统一）

> 「Wrapper」= **链式条件构造器** ✓ 名字与语义各语言统一 ✓
> —— 换语言时不用重新学一遍 ✓。
>
> 参考：MyBatis-Plus 的 `QueryWrapper` / `UpdateWrapper` / `LambdaQueryWrapper` ✓。

## 已实现

| 语言 | 实现 | 位置 |
|---|---|---|
| Java | `QueryWrapper` / `UpdateWrapper` / `LambdaQueryWrapper` / `LambdaUpdateWrapper` / `Wrappers` | `pbatis/jbatis` · `org.jbatis.orm.query.wrapper` |
| Go | `QueryWrapper` / `UpdateWrapper` + **Lambda 版**（按 Go 字段名自动转列名 ✓） | 本仓库 `wrapper/` |
| PHP | `QueryWrapper` / `UpdateWrapper` | `phpbatis/pbatis` · `Pbatis\Orm\Wrapper` |
| Python | `QueryWrapper` / `UpdateWrapper` | `pbatis/pbatis` · `pbatis.ext.wrapper` |
| Rust | `QueryWrapper` / `UpdateWrapper` | `rsbatis` · `rsbatis_orm::wrapper` |

## 方法集（条件部分 · 三个实现一致 ✓）

| 方法 | 语义 |
|---|---|
| `eq(col, v)` / `ne(col, v)` | 等于 / 不等于 |
| `gt` / `ge` / `lt` / `le` | 大小比较 |
| `like(col, pattern)` | 模糊（**不自动加 %** ✓ 与 MP 一致 ✓） |
| `likeLeft` / `likeRight` | 自动加左 / 右 % |
| `notLike(col, pattern)` | 不模糊 |
| `in(col, values)` / `notIn(col, values)` | 集合 |
| `between(col, lo, hi)` / `notBetween` | 区间（含边界 ✓） |
| `isNull(col)` / `isNotNull(col)` | 空 / 非空 |
| `exists(sql, args)` / `notExists` | 子查询存在性 |
| `apply(sql)` | 追加原生 SQL 片段 |
| `and(conds...)` / `or(conds...)` | 条件组合（`or` 语义：**这一组与前面所有条件 OR** ✓） |
| `not(cond)` | 取反 |

## 投影与排序

`select(cols...)` · `groupBy(cols...)` · `having(cond)` · `orderByAsc(cols...)` ·
`orderByDesc(cols...)` · `limit(n)` · `offset(n)` · `page(page, size)`（页码从 1 开始 ✓）· `last(sql)`

## UpdateWrapper 独有

`set(col, v)` · `setIfPresent(col, v)`（null 就不设 ✓）· `setSql(col, sql)` ·
`incr(col, step)` · `decr(col, step)`

## 命名差异（语言本身的限制 ✓）

| 语义 | Java | Go | PHP | Python | Rust |
|---|---|---|---|---|---|
| IN | `in` | `In` | `in` | `in_` ✓ | `in_list` ✓ |
| NOT IN | `notIn` | `NotIn` | `notIn` | `not_in` ✓ | `not_in_list` ✓ |
| AND 组合 | `and` | `And` | `and` | `and_` ✓ | `and` ✓ |
| OR 组合 | `or` | `Or` | `or` | `or_` ✓ | `or` ✓ |
| NOT | `not` | `Not` | `not` | `not_` ✓ | `not` ✓ |
| 升/降序 | `orderByAsc/Desc` | `OrderByAsc/Desc` | `orderByAsc/Desc` | `order_by_asc/desc` ✓ | `order_by_asc/desc` ✓ |

> Python 的 `in` / `and` / `or` / `not` 是**关键字** ✗ 不能当方法名 ✓ → 加下划线 ✓；
> Rust 不用 `in`（不是关键字 ✓）但 `in_list` 更清楚 ✓（避免与 `Vec::contains` 混淆 ✓）。

## 语义约定（跨语言一致）

1. **列名的形态**由语言决定 ✓：Java 用方法引用（`User::getName` ✓），
   Go 用字符串或 Go 字段名（Lambda 版自动转列名 ✓），
   PHP / Python / Rust 用字符串 ✓ —— **方法名保持一致 ✓**；
2. **`like` 不自动加 %** ✓ —— 要左模糊用 `likeLeft` ✓ 右模糊用 `likeRight` ✓；
3. **`or` 的语义**是「这一组与前面所有条件 OR」✓（不是「与上一个条件 OR」✗）；
4. **`between` 含边界** ✓；
5. **`setIfPresent(null)` 不设置该列** ✓（不是写 NULL ✓）；
6. **`apply` 是原样 SQL** ✓ —— 不做参数绑定 ✓（有注入风险 ✗ 常规条件用带绑定的写法 ✓）；
7. **链式调用返回自身** ✓ —— 条件顺序即 SQL 顺序 ✓。

## 跨语言对照语料

**一份语料，五家各跑一遍** ✓ —— 防漂移 ✓（像 SQL 语料那样 ✓）。

- 语料本体：`wrapper_corpus/corpus.json`（本仓库 ✓）
- 副本：Java `jbatis-core/src/test/resources/wrapper_corpus/` ·
  PHP `tests/fixtures/wrapper_corpus/` · Python `test/fixtures/wrapper_corpus/` ·
  Rust `wrapper_corpus/` ✓

12 条用例 ✓：比较 ×6 · 模糊 ×4 · 集合与区间 · 空值 · OR 分组 · AND 组合 ·
取反 · 投影排序 · 更新设置 ×2 · 空条件 ✓

**断言的是结构**（**叶子谓词数** + 参数条数与值 + 顺序 ✓）——
SQL 文本各语言渲染不同（引号 / 占位符 ✓）所以不断言 SQL 串 ✓。

> **为什么用叶子谓词数而不是顶层条数** ✓：各语言的**嵌套方式不同** ✓
> （Java / Go 把 AND 组**嵌套** ✓，PHP / Python / Rust **摊平** ✓），
> 顶层条数天然对不上 ✓；而叶子数与嵌套方式无关 ✓ 各语言一定相同 ✓。
> 各语言的叶子计数器：Go `expr.LeafCount` ✓ Java `leafCount()` ✓
> PHP `leafCount()` ✓ Python `_leaf_count()` ✓ Rust `leaf_count()` ✓。

## like 家族语义（家族统一 ✓）

| 方法 | 语义 | 生成的 LIKE |
|---|---|---|
| `like(col, v)` | **原样透传** ✓（不自动加 % ✓） | `LIKE v` |
| `likeLeft(col, v)` | 左边加 % ✓ | `LIKE %v` |
| `likeRight(col, v)` | 右边加 % ✓ | `LIKE v%` |
| `notLike(col, v)` | 取反 ✓ | `NOT LIKE v` |

> ⚠️ 这与 **MyBatis-Plus 不同** ✓ —— MP 的 `like` 会自动加两侧 % ✓
> 且它的 `likeLeft` / `likeRight` 左右含义与这里**相反** ✓。
> 家族统一选「原样透传」✓（四比一 ✓ 改动面最小 ✓）——
> 调用方要模糊匹配就显式写 `%v` ✓ 或用 `likeLeft` / `likeRight` ✓。

## 与行为规范的关系

- 条件语义 → `BEHAVIOR.md` 的 B07（NULL 语义）✓ B22~B27（查询行为）✓；
- ORM 的**行为**由 `tools/check_behavior.sh` 逐条对照 ✓；
- 本文件管的是**写法**（API 形状）✓ —— 两者互补 ✓。
