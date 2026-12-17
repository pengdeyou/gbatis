// Package gbatis 是 Go 语言的关系型数据库 ORM。
//
// 语法风格对齐 pbatis（Python）、jBatis（Java）、hbatis（PHP），
// 实体定义沿用 struct tag 方式：
//
//	type User struct {
//	    ID   uint   `gbatis:"column:id;primaryKey;autoIncrement"`
//	    Name string `gbatis:"column:name;size:100;notNull"`
//	}
//
// 本包是**门面层**：所有实现位于子包（metadata / expr / dialect / engine /
// query / orm / cache / session / migrator / idgen / typehandler / repository），
// 本包统一重导出常用 API，使用方只需 import 这一个包。
//
// 分层结构：
//
//	internal     底层工具（不对外承诺 API）
//	metadata     实体元数据：tag 解析、表名推导、关联定义
//	expr         条件表达式体系
//	dialect      SQL 方言抽象与内置方言
//	mapper       结果映射与类型转换
//	engine       引擎、连接池、事务
//	cache        一级 / 二级缓存
//	query        链式查询构造器与关联预加载
//	orm          增删改查、批量操作、软删除、乐观锁
//	session      带缓存的查询作用域
//	migrator     表结构迁移
//	idgen        雪花 ID 生成器
//	typehandler  内置类型转换器
//	repository   与存储形态无关的仓储契约
package gbatis

import (
	"context"
	"database/sql"
	"time"

	"gitee.com/gbatis/gbatis/v2/cache"
	"gitee.com/gbatis/gbatis/v2/dialect"
	"gitee.com/gbatis/gbatis/v2/engine"
	"gitee.com/gbatis/gbatis/v2/expr"
	"gitee.com/gbatis/gbatis/v2/idgen"
	"gitee.com/gbatis/gbatis/v2/interceptor"
	"gitee.com/gbatis/gbatis/v2/metadata"
	"gitee.com/gbatis/gbatis/v2/migrator"
	"gitee.com/gbatis/gbatis/v2/orm"
	"gitee.com/gbatis/gbatis/v2/query"
	"gitee.com/gbatis/gbatis/v2/repository"
	"gitee.com/gbatis/gbatis/v2/service"
	"gitee.com/gbatis/gbatis/v2/session"
	"gitee.com/gbatis/gbatis/v2/typehandler"
	"gitee.com/gbatis/gbatis/v2/wrapper"
)

// ---------- 元数据 ----------

// FieldMeta 描述实体中一个字段与数据库列的映射关系。
type FieldMeta = metadata.FieldMeta

// ModelMeta 描述一个实体的完整元数据。
type ModelMeta = metadata.ModelMeta

// Relation 描述实体之间的关联关系。
type Relation = metadata.Relation

// RelationKind 描述关联类型。
type RelationKind = metadata.RelationKind

// FillStrategy 是自动填充策略（对应 @TableField(fill=...)）。
type FillStrategy = metadata.FillStrategy

// UpdateStrategy 是字段写入策略（对应 @TableField(updateStrategy=...)）。
type UpdateStrategy = metadata.UpdateStrategy

// 填充策略常量。
const (
	// FillNone 不自动填充。
	FillNone = metadata.FillNone
	// FillInsert 仅插入时填充。
	FillInsert = metadata.FillInsert
	// FillUpdate 仅更新时填充。
	FillUpdate = metadata.FillUpdate
	// FillInsertUpdate 插入与更新都填充。
	FillInsertUpdate = metadata.FillInsertUpdate
)

// 写入策略常量。
const (
	// StrategyNotNull 零值不参与写入（需显式声明才生效）。
	StrategyNotNull = metadata.StrategyNotNull
	// StrategyIgnored 零值也参与写入。
	StrategyIgnored = metadata.StrategyIgnored
	// StrategyAlways 总是写入。
	StrategyAlways = metadata.StrategyAlways
)

// 关联类型常量。
const (
	// HasMany 一对多：外键在目标表。
	HasMany = metadata.HasMany
	// HasOne 一对一：外键在目标表。
	HasOne = metadata.HasOne
	// BelongsTo 多对一：外键在当前表。
	BelongsTo = metadata.BelongsTo
	// ManyToMany 多对多：通过中间表关联。
	ManyToMany = metadata.ManyToMany
)

// MetaOf 返回实体类型的元数据，首次调用时解析并缓存。
func MetaOf(model any) (*ModelMeta, error) { return metadata.MetaOf(model) }

// RegisterTable 注册实体类型对应的表名。
func RegisterTable[T any](table string) { metadata.RegisterTable[T](table) }

// DefaultTableName 由实体名推导表名。
func DefaultTableName(entityName string) string { return metadata.DefaultTableName(entityName) }

// Pluralize 将英文单词复数化。
func Pluralize(word string) string { return metadata.Pluralize(word) }

// TypeHandler 负责自定义类型与数据库值之间的转换。
type TypeHandler = metadata.TypeHandler

// RegisterTypeHandler 注册一个 TypeHandler。
func RegisterTypeHandler(name string, h TypeHandler) { metadata.RegisterTypeHandler(name, h) }

// GetTypeHandler 按名称查找 TypeHandler。
func GetTypeHandler(name string) (TypeHandler, bool) { return metadata.GetTypeHandler(name) }

// 内置类型转换器。
type (
	// JSONHandler 把结构体/切片/映射与 JSON 字符串互转。
	JSONHandler = typehandler.JSONHandler
	// Base64Handler 把字节与 Base64 字符串互转。
	Base64Handler = typehandler.Base64Handler
	// BlindIndexHandler 加密字段的盲索引处理器。
	BlindIndexHandler = typehandler.BlindIndexHandler
	// AESHandler 用 AES-GCM 做字段级加密。
	AESHandler = typehandler.AESHandler
)

// NewAESHandler 创建 AES 加密处理器。
func NewAESHandler(passphrase string) *AESHandler { return typehandler.NewAESHandler(passphrase) }

// NewBlindIndexHandler 创建盲索引处理器。
func NewBlindIndexHandler(secret, prefix string) *BlindIndexHandler {
	return typehandler.NewBlindIndexHandler(secret, prefix)
}

// BlindIndex 计算加密字段的盲索引值（用于 WHERE 精确匹配加密字段）。
//
//	gbatis.Eq("token_hash", gbatis.BlindIndex("aes", "my-secret", "明文"))
func BlindIndex(handlerName, secret, plain string) string {
	return typehandler.BlindIndex(handlerName, secret, plain)
}

// ---------- 表达式 ----------

// Expr 是可渲染为 SQL 片段的条件表达式。
type Expr = expr.Expr

// 条件表达式构造函数。
var (
	// Eq 等值。
	Eq = expr.Eq
	// Neq 不等。
	Neq = expr.Neq
	// Gt 大于。
	Gt = expr.Gt
	// Ge 大于等于。
	Ge = expr.Ge
	// Lt 小于。
	Lt = expr.Lt
	// Le 小于等于。
	Le = expr.Le
	// In 构造 IN 条件。
	In = expr.In
	// NotIn 构造 NOT IN 条件。
	NotIn = expr.NotIn
	// Between 构造区间条件。
	Between = expr.Between
	// Like 构造模糊匹配条件。
	Like = expr.Like
	// NotLike 构造反向模糊匹配条件。
	NotLike = expr.NotLike
	// IsNull 构造 IS NULL 条件。
	IsNull = expr.IsNull
	// NotNull 构造 IS NOT NULL 条件。
	NotNull = expr.NotNull
	// Raw 构造原生 SQL 条件片段。
	Raw = expr.Raw
	// And 组合多个条件为 AND。
	And = expr.And
	// Or 组合多个条件为 OR。
	Or = expr.Or
	// Not 对条件取反。
	Not = expr.Not
	// Exists 构造 EXISTS 子查询条件。
	Exists = expr.Exists
	// NotExists 构造 NOT EXISTS 子查询条件。
	NotExists = expr.NotExists
)

// ---------- 方言 ----------

// Dialect 抽象不同数据库的 SQL 差异。
type Dialect = dialect.Dialect

// 内置方言。
type (
	// MySQLDialect 是 MySQL 方言。
	MySQLDialect = dialect.MySQLDialect
	// PostgresDialect 是 PostgreSQL 方言。
	PostgresDialect = dialect.PostgresDialect
	// SQLiteDialect 是 SQLite 方言。
	SQLiteDialect = dialect.SQLiteDialect
)

// DialectFor 按驱动名推断方言。
func DialectFor(driverName string) Dialect { return engine.DialectFor(driverName) }

// ---------- 引擎 ----------

// Engine 是 gbatis 的执行入口。
type Engine = engine.Engine

// Tx 是事务句柄。
type Tx = engine.Tx

// Executor 是执行器接口，Engine 与 Tx 都实现它。
type Executor = engine.Executor

// Config 是引擎配置。
type Config = engine.Config

// Option 是引擎配置选项。
type Option = engine.Option

// Logger 是引擎日志接口。
type Logger = engine.Logger

// 引擎配置选项。
var (
	// WithDialect 指定方言。
	WithDialect = engine.WithDialect
	// WithMaxOpenConns 设置最大连接数。
	WithMaxOpenConns = engine.WithMaxOpenConns
	// WithMaxIdleConns 设置最大空闲连接数。
	WithMaxIdleConns = engine.WithMaxIdleConns
	// WithConnMaxLifetime 设置连接最长存活时间。
	WithConnMaxLifetime = engine.WithConnMaxLifetime
	// WithLogger 设置日志实现。
	WithLogger = engine.WithLogger
	// WithClock 注入时钟，便于测试时间戳字段。
	WithClock = engine.WithClock
	// WithCache 启用二级缓存。
	WithCache = engine.WithCache
	// WithCacheTTL 设置二级缓存过期时间。
	WithCacheTTL = engine.WithCacheTTL
	// WithInterceptors 注册 SQL 拦截器。
	WithInterceptors = engine.WithInterceptors
)

// Open 按数据源字符串打开引擎。
func Open(driverName, dsn string, opts ...Option) (*Engine, error) {
	return engine.Open(driverName, dsn, opts...)
}

// MultiEngine 是多数据源引擎（读写分离 + 动态路由）。
type MultiEngine = engine.MultiEngine

// RouteKind 表示路由类型。
type RouteKind = engine.RouteKind

// 路由类型常量。
const (
	// RouteWrite 写操作走主库。
	RouteWrite = engine.RouteWrite
	// RouteRead 读操作可走从库。
	RouteRead = engine.RouteRead
	// RouteMaster 强制走主库。
	RouteMaster = engine.RouteMaster
)

// NewMultiEngine 创建多数据源引擎。
func NewMultiEngine(master *Engine, slaves ...*Engine) *MultiEngine {
	return engine.NewMultiEngine(master, slaves...)
}

// WithDataSource 在 context 中指定本次操作使用的数据源。
func WithDataSource(ctx context.Context, name string) context.Context {
	return engine.WithDataSource(ctx, name)
}

// DataSourceFrom 返回 context 中指定的数据源名。
func DataSourceFrom(ctx context.Context) string { return engine.DataSourceFrom(ctx) }

// NewEngine 用已有 *sql.DB 构造引擎。
func NewEngine(db *sql.DB, dl Dialect, opts ...Option) *Engine {
	return engine.NewEngine(db, dl, opts...)
}

// ---------- 查询 ----------

// Query 是链式查询构造器。
type Query[T any] = query.Query[T]

// Page 是分页结果。
type Page[T any] = query.Page[T]

// Direction 是排序方向。
type Direction = query.Direction

// 排序方向常量。
const (
	// Asc 升序。
	Asc = query.Asc
	// Desc 降序。
	Desc = query.Desc
)

// NewQuery 创建泛型查询构造器。
func NewQuery[T any]() *Query[T] { return query.NewQuery[T]() }

// ---------- 缓存与会话 ----------

// Cache 是缓存接口。
type Cache = cache.Cache

// MemoryCache 是带 LRU 淘汰与 TTL 的内存缓存。
type MemoryCache = cache.MemoryCache

// NamespaceCache 是按表命名空间组织的二级缓存。
type NamespaceCache = cache.NamespaceCache

// NewMemoryCache 创建内存缓存。
func NewMemoryCache(maxSize int) *MemoryCache { return cache.NewMemoryCache(maxSize) }

// NewNamespaceCache 创建命名空间缓存。
func NewNamespaceCache(c Cache) *NamespaceCache { return cache.NewNamespaceCache(c) }

// Session 是带一级缓存与可选事务的查询作用域。
type Session = session.Session

// NewSession 创建会话。
func NewSession(e *Engine) *Session { return session.New(e) }

// NewSessionWithTx 创建绑定事务的会话。
func NewSessionWithTx(tx *Tx) *Session { return session.NewWithTx(tx) }

// SessionFindBy 在会话中按条件查询实体列表。
func SessionFindBy[T any](ctx context.Context, s *Session, exprs ...Expr) ([]T, error) {
	return session.SessionFindBy[T](ctx, s, exprs...)
}

// SessionFindOneBy 在会话中按条件查询单条实体。
func SessionFindOneBy[T any](ctx context.Context, s *Session, exprs ...Expr) (*T, error) {
	return session.SessionFindOneBy[T](ctx, s, exprs...)
}

// SessionCount 在会话中统计符合条件的行数。
func SessionCount[T any](ctx context.Context, s *Session, exprs ...Expr) (int64, error) {
	return session.SessionCount[T](ctx, s, exprs...)
}

// ---------- 迁移 ----------

// Migrator 负责依据实体元数据同步数据库表结构。
type Migrator = migrator.Migrator

// NewMigrator 创建迁移器。
func NewMigrator(e *Engine) *Migrator { return migrator.NewMigrator(e) }

// ---------- ID 生成 ----------

// Snowflake 是分布式唯一 ID 生成器。
type Snowflake = idgen.Snowflake

// NewSnowflake 创建雪花 ID 生成器。
func NewSnowflake(nodeID int64) *Snowflake { return idgen.NewSnowflake(nodeID) }

// NewSnowflakeWithEpoch 创建指定起始时间戳的雪花 ID 生成器。
func NewSnowflakeWithEpoch(nodeID, epoch int64) *Snowflake {
	return idgen.NewSnowflakeWithEpoch(nodeID, epoch)
}

// DefaultSnowflake 返回默认的雪花 ID 生成器。
func DefaultSnowflake() *Snowflake { return idgen.DefaultSnowflake() }

// SetDefaultSnowflake 替换默认雪花 ID 生成器。
func SetDefaultSnowflake(s *Snowflake) { idgen.SetDefaultSnowflake(s) }

// ParseSnowflake 解析雪花 ID 中的时间戳与节点 ID。
func ParseSnowflake(id, epoch int64) (time.Time, int64) { return idgen.ParseSnowflake(id, epoch) }

// ---------- 仓储契约 ----------

// Repository 是与存储形态无关的仓储契约。
type Repository[T any] = repository.Repository[T]

// FindOption 是查询选项。
type FindOption = repository.FindOption

// ErrNoRows 表示查询未命中任何记录。
var ErrNoRows = repository.ErrNoRows

// NewFindOptions 应用选项并返回结果。
func NewFindOptions(opts ...FindOption) *FindOptions { return repository.NewFindOptions(opts...) }

// FindOptions 是查询选项集合。
type FindOptions = repository.FindOptions

// 查询选项构造函数。
var (
	// WithLimit 设置返回条数上限。
	WithLimit = repository.WithLimit
	// WithSkip 设置跳过条数。
	WithSkip = repository.WithSkip
	// WithSort 按字段排序。
	WithSort = repository.WithSort
)

// ---------- CRUD ----------

// 增删改查。
var (
// Save 插入或更新。
// Update 按主键更新实体。
// DeleteBy 按主键删除实体。
// DeleteWhere 按条件删除。
// UpdateWhere 按条件批量更新字段。
// Get 按主键查询单条记录。
// FindBy 按条件查询列表。
// FindOneBy 按条件查询单条。
// CountBy 统计符合条件的行数。
// BatchInsert 批量插入实体。
// BatchUpdate 按主键批量更新。
// BatchDeleteBy 按主键批量删除。
// DeleteSoft 按条件软删除。
// RestoreSoft 按条件恢复软删除记录。
// VersionedUpdate 带乐观锁的更新。
)

// ---------- CRUD ----------

// Insert 插入实体，返回受影响行数。
func Insert(ctx context.Context, exec Executor, d Dialect, entity any) (int64, error) {
	return orm.Insert(ctx, exec, d, entity)
}

// Save 插入或更新：按主键是否存在决定走 INSERT 还是 UPDATE。
func Save(ctx context.Context, exec Executor, d Dialect, entity any) (int64, error) {
	return orm.Save(ctx, exec, d, entity)
}

// Update 按主键更新实体，返回受影响行数。
func Update(ctx context.Context, exec Executor, d Dialect, entity any) (int64, error) {
	return orm.Update(ctx, exec, d, entity)
}

// DeleteBy 按主键删除实体，返回受影响行数。
func DeleteBy(ctx context.Context, exec Executor, d Dialect, entity any) (int64, error) {
	return orm.DeleteBy(ctx, exec, d, entity)
}

// DeleteWhere 按条件删除，返回受影响行数。
//
// 实体含逻辑删除字段且开启自动逻辑删除时，会转为 UPDATE（对齐 MyBatis-Plus）。
func DeleteWhere(ctx context.Context, exec Executor, d Dialect, table string, exprs ...Expr) (int64, error) {
	return orm.DeleteWhere(ctx, exec, d, table, exprs...)
}

// DeleteLogicBy 按主键逻辑删除（把逻辑删除字段置为删除值）。
func DeleteLogicBy(ctx context.Context, exec Executor, d Dialect, entity any) (int64, error) {
	return orm.DeleteLogicBy(ctx, exec, d, entity)
}

// DeleteLogicWhere 按条件逻辑删除。
func DeleteLogicWhere(ctx context.Context, exec Executor, d Dialect, table string, exprs ...Expr) (int64, error) {
	return orm.DeleteLogicWhere(ctx, exec, d, table, exprs...)
}

// RestoreLogicBy 按主键恢复（把逻辑删除字段置为未删除值）。
func RestoreLogicBy(ctx context.Context, exec Executor, d Dialect, entity any) (int64, error) {
	return orm.RestoreLogicBy(ctx, exec, d, entity)
}

// PhysicalDeleteBy 按主键物理删除（忽略逻辑删除设置）。
func PhysicalDeleteBy(ctx context.Context, exec Executor, d Dialect, entity any) (int64, error) {
	return orm.PhysicalDeleteBy(ctx, exec, d, entity)
}

// PhysicalDeleteWhere 按条件物理删除（忽略逻辑删除设置）。
func PhysicalDeleteWhere(ctx context.Context, exec Executor, d Dialect, table string, exprs ...Expr) (int64, error) {
	return orm.PhysicalDeleteWhere(ctx, exec, d, table, exprs...)
}

// SaveOrUpdateBatch 批量保存：主键为空走 INSERT，已存在走 UPDATE（对齐 MyBatis-Plus）。
func SaveOrUpdateBatch(ctx context.Context, exec Executor, d Dialect, entities any) (int64, error) {
	return orm.SaveOrUpdateBatch(ctx, exec, d, entities)
}

// UpdateWhere 按条件批量更新字段，返回受影响行数。
func UpdateWhere(ctx context.Context, exec Executor, d Dialect, table string, values map[string]any, exprs ...Expr) (int64, error) {
	return orm.UpdateWhere(ctx, exec, d, table, values, exprs...)
}

// Get 按主键查询单条记录，未命中返回 false。
func Get[T any](ctx context.Context, exec Executor, d Dialect, id any) (*T, bool, error) {
	return orm.Get[T](ctx, exec, d, id)
}

// FindBy 按条件查询列表。
func FindBy[T any](ctx context.Context, exec Executor, d Dialect, exprs ...Expr) ([]T, error) {
	return orm.FindBy[T](ctx, exec, d, exprs...)
}

// FindOneBy 按条件查询单条。
func FindOneBy[T any](ctx context.Context, exec Executor, d Dialect, exprs ...Expr) (*T, bool, error) {
	return orm.FindOneBy[T](ctx, exec, d, exprs...)
}

// CountBy 统计符合条件的行数。
func CountBy[T any](ctx context.Context, exec Executor, d Dialect, exprs ...Expr) (int64, error) {
	return orm.CountBy[T](ctx, exec, d, exprs...)
}

// BatchInsert 批量插入实体，按数据库参数上限自动拆批。
func BatchInsert(ctx context.Context, exec Executor, d Dialect, entities any) (int64, error) {
	return orm.BatchInsert(ctx, exec, d, entities)
}

// BatchUpdate 按主键批量更新实体。
func BatchUpdate(ctx context.Context, exec Executor, d Dialect, entities any) (int64, error) {
	return orm.BatchUpdate(ctx, exec, d, entities)
}

// BatchDeleteBy 按主键批量删除实体。
func BatchDeleteBy(ctx context.Context, exec Executor, d Dialect, entities any) (int64, error) {
	return orm.BatchDeleteBy(ctx, exec, d, entities)
}

// DeleteSoft 按条件软删除（把软删除标记列置为 true）。
func DeleteSoft(ctx context.Context, exec Executor, d Dialect, entity any, exprs ...Expr) (int64, error) {
	return orm.DeleteSoft(ctx, exec, d, entity, exprs...)
}

// RestoreSoft 按条件恢复软删除记录。
func RestoreSoft(ctx context.Context, exec Executor, d Dialect, entity any, exprs ...Expr) (int64, error) {
	return orm.RestoreSoft(ctx, exec, d, entity, exprs...)
}

// VersionedUpdate 带乐观锁的更新，返回受影响行数（0 表示版本冲突）。
func VersionedUpdate(ctx context.Context, exec Executor, d Dialect, entity any) (int64, error) {
	return orm.VersionedUpdate(ctx, exec, d, entity)
}

// AutoFill 在插入前填充自动时间戳字段。
func AutoFill(entity any, now time.Time) error { return orm.AutoFill(entity, now) }

// ---------- Wrapper（MyBatis-Plus 风格条件构造器） ----------

// QueryWrapper 是 MyBatis-Plus 风格的链式查询构造器。
type QueryWrapper[T any] = wrapper.QueryWrapper[T]

// UpdateWrapper 是 MyBatis-Plus 风格的更新 / 删除构造器。
type UpdateWrapper[T any] = wrapper.UpdateWrapper[T]

// NewQueryWrapper 创建查询构造器（使用数据库列名）。
func NewQueryWrapper[T any]() *QueryWrapper[T] { return wrapper.NewQueryWrapper[T]() }

// NewLambdaQuery 创建查询构造器（使用 Go 字段名，自动转列名）。
func NewLambdaQuery[T any]() *QueryWrapper[T] { return wrapper.NewLambdaQuery[T]() }

// NewUpdateWrapper 创建更新构造器（使用数据库列名）。
func NewUpdateWrapper[T any]() *UpdateWrapper[T] { return wrapper.NewUpdateWrapper[T]() }

// NewLambdaUpdate 创建更新构造器（使用 Go 字段名，自动转列名）。
func NewLambdaUpdate[T any]() *UpdateWrapper[T] { return wrapper.NewLambdaUpdate[T]() }

// ---------- Service 层（MyBatis-Plus 风格） ----------

// Service 是通用服务层。
type Service[T any] = service.Service[T]

// NewService 创建服务（绑定引擎）。
func NewService[T any](e *Engine) *Service[T] { return service.NewService[T](e) }

// NewServiceWithTx 创建绑定事务的服务。
func NewServiceWithTx[T any](tx *Tx) *Service[T] { return service.NewServiceWithTx[T](tx) }

// ---------- 拦截器与自动填充 ----------

// Interceptor 是 SQL 拦截器。
type Interceptor = interceptor.Interceptor

// InterceptorContext 是拦截器可见的执行上下文。
type InterceptorContext = interceptor.Context

// MetaHandler 是自动填充处理器（对齐 MyBatis-Plus MetaObjectHandler）。
type MetaHandler = interceptor.MetaHandler

// MetaHandlerFunc 是以函数实现的 MetaHandler。
type MetaHandlerFunc = interceptor.MetaHandlerFunc

// 拦截器构造函数。
var (
	// NewTenantInterceptor 创建多租户拦截器。
	NewTenantInterceptor = interceptor.NewTenantInterceptor
	// NewBlockAttackInterceptor 创建全表更新 / 删除防护拦截器。
	NewBlockAttackInterceptor = interceptor.NewBlockAttackInterceptor
	// NewDynamicTableInterceptor 创建动态表名拦截器。
	NewDynamicTableInterceptor = interceptor.NewDynamicTableInterceptor
	// NewPaginationInterceptor 创建分页条数限制拦截器。
	NewPaginationInterceptor = interceptor.NewPaginationInterceptor
	// NewOptimisticLockInterceptor 创建乐观锁拦截器。
	NewOptimisticLockInterceptor = interceptor.NewOptimisticLockInterceptor
)

// Tenant 描述多租户配置。
type Tenant = interceptor.Tenant

// SetMetaHandler 设置全局自动填充处理器。
func SetMetaHandler(h MetaHandler) { interceptor.SetMetaHandler(h) }

// GetMetaHandler 返回全局自动填充处理器。
func GetMetaHandler() MetaHandler { return interceptor.GetMetaHandler() }

// LogicDeleteConfig 逻辑删除全局配置。
type LogicDeleteConfig = metadata.LogicDeleteConfig

// SetLogicDeleteConfig 设置全局逻辑删除配置。
func SetLogicDeleteConfig(cfg LogicDeleteConfig) { metadata.SetLogicDeleteConfig(cfg) }

// GetLogicDeleteConfig 返回全局逻辑删除配置。
func GetLogicDeleteConfig() LogicDeleteConfig { return metadata.GetLogicDeleteConfig() }

// SetAutoLogicDelete 设置删除操作是否自动转为逻辑删除（默认开启）。
func SetAutoLogicDelete(enabled bool) { metadata.SetAutoLogicDelete(enabled) }

// CacheKey 生成缓存键（含表名与实体类型，保证不同实体不串数据）。
func CacheKey(table, entityType, sql string, args ...any) string {
	return cache.Key(table, entityType, sql, args...)
}

// FillField 按列名给实体字段赋值。
func FillField(entity any, column string, value any) error {
	return interceptor.FillField(entity, column, value)
}

// FillFields 按列名批量赋值。
func FillFields(entity any, values map[string]any) error {
	return interceptor.FillFields(entity, values)
}
