# 性能基准

本文件记录 gbatis v2 的性能基线，用于后续优化的**前后对比**。

## 运行方式

```bash
go test -run XXX -bench . -benchtime 200x -count=1 .
```

带内存剖析：

```bash
go test -run XXX -bench FindBy -benchtime 200x -memprofile /tmp/mem.prof .
go tool pprof -top -sample_index=alloc_objects /tmp/mem.prof
```

## 基线（2026-12-17，Apple Silicon / Go 1.26 / SQLite 内存库）

| 基准项 | 耗时 | 分配字节 | 分配次数 | 说明 |
| --- | --- | --- | --- | --- |
| `BuildSQL` | 2.1 µs | 531 B | 19 | 生成带 2 个条件的 SELECT（纯内存） |
| `MetaOf` | 297 ns | 128 B | 1 | 元数据解析（缓存命中） |
| `Insert` | 39.3 µs | 1.7 KB | 35 | 单条插入 |
| `BatchInsert` | 18.2 ms | 1.6 MB | 16 266 | 批量插入 1000 条 |
| `FindBy` | 8.35 ms | 661 KB | 18 796 | 查询 1000 行 |
| `FindOneBy` | 346 µs | 4.7 KB | 64 | 按主键查单条 |
| `WrapperFind` | 432 µs | 38 KB | 1 011 | Wrapper 条件查询（返回 50 行） |
| `Paginate` | 362 µs | 17 KB | 430 | 分页（20 行 + count） |
| `CacheHit` | 28.1 µs | 27.6 KB | 127 | 二级缓存命中（返回 100 行） |
| `Preload` | 3.05 ms | 316 KB | 6 418 | 一对多预加载（100 用户 + 订单） |

> 耗时受机器负载影响较大，**对比优化前后请用相同 `-benchtime` 与 `-count`**，
> 并以分配次数（allocs/op）为主要判据 —— 它不受负载波动干扰。

## 性能剖析结论

`FindBy`（查询 1000 行）的分配分布：

| 位置 | 占比 | 说明 |
| --- | --- | --- |
| `modernc.org/sqlite` 驱动 | ~79% | 纯 Go SQLite 的 TEXT→string 转换与行解码 |
| `mapper.setFieldValue` | ~7% | `reflect.ValueOf(time.Time)` 的装箱分配 |
| `query.FindWith` | ~6% | 结果切片增长 |
| `dialect.Quote` | ~1% | 已通过引用缓存消除 |

**结论**：使用纯 Go 的 SQLite 驱动时，**驱动自身占了绝大部分开销**；
在 MySQL / PostgreSQL 上（驱动为 C 实现或更高效的 Go 实现），gbatis 自身占比会明显上升。
因此 gbatis 侧的性能优化重点应放在**减少 gbatis 自身的分配**，而非与驱动竞争。

## 已实施的优化

| 优化 | 效果 |
| --- | --- |
| 表达式渲染改用 `strings.Builder`（去掉 `fmt.Sprintf`） | `BuildSQL` 分配 25 → 19 allocs |
| 方言标识符引用加缓存（`sync.Map`） | 消除每次 `Quote` 的字符串拼接 |
| WHERE 条件组直接写入 Builder（去掉中间切片与 Join） | 消除 `andParts`/`orParts`/`groups` 三层分配 |
| 结果集扫描复用缓冲区（`mapper.Scanner`） | 消除**每行**新建扫描切片的分配 |

## 后续可优化点

1. **time.Time 赋值的装箱分配** —— `setFieldValue` 每次 `reflect.ValueOf(t)` 都会分配。
   可通过按字段类型缓存 `reflect.Value` 转换器消除。
2. **结果切片预增长** —— 当前 `out := make([]T, 0, 16)` 按需增长，
   已知大结果集时可按 `rows.Next` 预估容量。
3. **SQL 语句缓存** —— 结构相同的查询可缓存 SQL 文本（仅参数变化），
   适合高频重复查询场景。
4. **列到字段的映射预编译** —— `resolveField` 每次按列名查表，
   可在元数据中预存「列名 → 字段索引」的映射。
