/*
 * Licensed to the AcmeStack under one or more contributor license
 * agreements. See the NOTICE file distributed with this work for
 * additional information regarding copyright ownership.
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *   http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */
package baseMapper

import (
	"context"
	"database/sql"
	"fmt"
	"reflect"
	"strings"
	"time"

	"gitee.com/gbatis/gbatis"
	"gitee.com/gbatis/gbatis/config"
	"gitee.com/gbatis/gbatis/metadata"
	"gitee.com/gbatis/gbatis/schema"
	"gitee.com/gbatis/gbatis/utils"
)

var defaultBatchSize = 1000

type Mapper[T any] struct{}

var globalDb *gbatis.DB

func Init(db *gbatis.DB) {
	globalDb = db
}

func (mapper Mapper[T]) QueryWrapper() (*QueryCond[T], *T) {
	return QueryWrapper[T]()
}

// LambdaQuery 创建Lambda查询构造器
func (mapper Mapper[T]) LambdaQuery() (*LambdaQueryWrapper[T], *T) {
	return LambdaQuery[T]()
}

// SelectMapsPage 根据条件分页查询记录并返回Map形式的结果
func (mapper Mapper[T]) SelectMapsPage(page *metadata.Page[map[string]interface{}], q *QueryCond[T], opts ...OptionFunc) (*metadata.Page[map[string]interface{}], *gbatis.DB) {
	return SelectMapsPage[T](page, q, opts...)
}

type Comparable interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 | ~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 | ~float32 | ~float64 | time.Time
}

type StreamingPage[T any, V Comparable] struct {
	ColumnName any   `json:"columnName"` // 进行分页的列字段名称
	StartValue V     `json:"startValue"` // 分页起始值
	Limit      int   `json:"limit"`      // 页大小
	Forward    bool  `json:"forward"`    // 上下页翻页标识
	Total      int64 `json:"total"`      // 总记录数
	Records    []*T  `json:"records"`    // 查询记录
	RecordsMap []T   `json:"recordsMap"` // 查询记录Map
}

func NewStreamingPage[T any, V Comparable](columnName any, startValue V, limit int) *StreamingPage[T, V] {
	return &StreamingPage[T, V]{
		ColumnName: columnName,
		StartValue: startValue,
		Limit:      limit,
		Forward:    true,
	}
}

// Insert 插入一条记录
func Insert[T any](entity *T, opts ...OptionFunc) *gbatis.DB {
	db := getDb(opts...)
	resultDb := db.Create(entity)
	return resultDb
}
func Preload[T any](query string, args *T, opts ...OptionFunc) *gbatis.DB {
	db := getDb(opts...)
	resultDb := db.Preload(query, args)
	return resultDb
}

// InsertBatch 批量插入多条记录
func InsertBatch[T any](entities []*T, opts ...OptionFunc) *gbatis.DB {
	db := getDb(opts...)
	if len(entities) == 0 {
		return db
	}
	resultDb := db.CreateInBatches(entities, defaultBatchSize)
	return resultDb
}

// InsertBatchSize 批量插入多条记录
func InsertBatchSize[T any](entities []*T, batchSize int, opts ...OptionFunc) *gbatis.DB {
	db := getDb(opts...)
	if len(entities) == 0 {
		return db
	}
	if batchSize <= 0 {
		batchSize = defaultBatchSize
	}
	resultDb := db.CreateInBatches(entities, batchSize)
	return resultDb
}

// DeleteById 根据 ID 删除记录
func DeleteById[T any](id any, opts ...OptionFunc) *gbatis.DB {
	db := getDb(opts...)
	var entity T
	resultDb := db.Where(getPkColumnName[T](), id).Delete(&entity)
	return resultDb
}

// DeleteByIds 根据 ID 批量删除记录
func DeleteByIds[T any](ids any, opts ...OptionFunc) *gbatis.DB {
	q, _ := QueryWrapper[T]()
	q.In(getPkColumnName[T](), ids)
	resultDb := Delete[T](q, opts...)
	return resultDb
}

// Delete 根据条件删除记录
func Delete[T any](q *QueryCond[T], opts ...OptionFunc) *gbatis.DB {
	var entity T
	resultDb := buildCondition[T](q, opts...)
	resultDb.Delete(&entity)
	return resultDb
}

// UpdateById 根据 ID 更新,默认零值不更新
func UpdateById[T any](entity *T, opts ...OptionFunc) *gbatis.DB {
	db := getDb(opts...)
	resultDb := db.Model(entity).Updates(entity)
	return resultDb
}

// UpdateZeroById 根据 ID 零值更新
func UpdateZeroById[T any](entity *T, opts ...OptionFunc) *gbatis.DB {
	db := getDb(opts...)

	// 如果用户没有设置选择更新的字段，默认更新所有的字段，包括零值更新
	updateAllIfNeed(entity, opts, db)

	resultDb := db.Model(entity).Updates(entity)
	return resultDb
}

func updateAllIfNeed(entity any, opts []OptionFunc, db *gbatis.DB) {
	option := getOption(opts)
	if len(option.Selects) == 0 {
		columnNameMap := getColumnNameMap(entity)
		var columnNames []string
		for _, columnName := range columnNameMap {
			columnNames = append(columnNames, columnName)
		}
		db.Select(columnNames)
	}
}

// Update 根据 Map 更新
func Update[T any](q *QueryCond[T], opts ...OptionFunc) *gbatis.DB {
	resultDb := buildCondition[T](q, opts...)
	resultDb.Updates(&q.updateMap)
	return resultDb
}

// SelectById 根据 ID 查询单条记录
func SelectById[T any](id any, opts ...OptionFunc) (*T, *gbatis.DB) {
	q, _ := QueryWrapper[T]()
	q.Eq(getPkColumnName[T](), id)
	var entity T
	resultDb := buildCondition(q, opts...)
	return &entity, resultDb.Take(&entity)
}

// SelectByIds 根据 ID 查询多条记录
func SelectByIds[T any](ids any, opts ...OptionFunc) ([]*T, *gbatis.DB) {
	q, _ := QueryWrapper[T]()
	q.In(getPkColumnName[T](), ids)
	return SelectList[T](q, opts...)
}

// SelectOne 根据条件查询单条记录
func SelectOne[T any](q *QueryCond[T], opts ...OptionFunc) (*T, *gbatis.DB) {
	var entity T
	resultDb := buildCondition(q, opts...)
	return &entity, resultDb.Take(&entity)
}

// SelectList 根据条件查询多条记录
func SelectList[T any](q *QueryCond[T], opts ...OptionFunc) ([]*T, *gbatis.DB) {
	resultDb := buildCondition(q, opts...)
	var results []*T
	resultDb.Find(&results)
	return results, resultDb
}

// SelectPage 根据条件分页查询记录
func SelectPage[T any](page *metadata.Page[T], q *QueryCond[T], opts ...OptionFunc) (*metadata.Page[T], *gbatis.DB) {
	option := getOption(opts)

	// 如果需要分页忽略总数，不查询总数
	if !option.IgnoreTotal {
		total, countDb := SelectCount[T](q, opts...)
		if countDb.Error != nil {
			return page, countDb
		}
		page.Total = total
	}

	resultDb := buildCondition(q, opts...)
	var results []*T
	resultDb.Scopes(paginate(page)).Find(&results)
	page.Records = results
	return page, resultDb
}

// SelectMapsPage 根据条件分页查询记录并返回Map形式的结果
func SelectMapsPage[T any](page *metadata.Page[map[string]interface{}], q *QueryCond[T], opts ...OptionFunc) (*metadata.Page[map[string]interface{}], *gbatis.DB) {
	option := getOption(opts)

	// 如果需要分页忽略总数，不查询总数
	if !option.IgnoreTotal {
		total, countDb := SelectCount[T](q, opts...)
		if countDb.Error != nil {
			return page, countDb
		}
		page.Total = total
	}

	resultDb := buildCondition(q, opts...)
	var results []map[string]interface{}
	resultDb.Scopes(paginate(page)).Scan(&results)
	page.RecordsMap = results
	return page, resultDb
}

// SelectStreamingPage 根据条件分页查询记录
func SelectStreamingPage[T any, V Comparable](page *StreamingPage[T, V], q *QueryCond[T], opts ...OptionFunc) (*StreamingPage[T, V], *gbatis.DB) {
	option := getOption(opts)

	// 如果需要分页忽略总数，不查询总数
	if !option.IgnoreTotal {
		total, countDb := SelectCount[T](q, opts...)
		if countDb.Error != nil {
			return page, countDb
		}
		page.Total = total
	}

	resultDb := buildCondition(q, opts...)
	var results []*T
	resultDb.Scopes(streamingPaginate(page)).Find(&results)
	page.Records = results
	return page, resultDb
}

// SelectCount 根据条件查询记录数量
func SelectCount[T any](q *QueryCond[T], opts ...OptionFunc) (int64, *gbatis.DB) {
	var count int64
	resultDb := buildCondition(q, opts...)
	//fix 查询有设置Select并且数量只有一个且有设置别名,生成sql不对问题
	resultDb.Statement.Selects = nil
	resultDb.Count(&count)
	return count, resultDb
}

// Exists 根据条件判断记录是否存在
func Exists[T any](q *QueryCond[T], opts ...OptionFunc) (bool, *gbatis.DB) {
	count, resultDb := SelectCount[T](q, opts...)
	return count > 0, resultDb
}

// SelectPageGeneric 根据传入的泛型封装分页记录
// 第一个泛型代表数据库表实体
// 第二个泛型代表返回记录实体
func SelectPageGeneric[T any, R any](page *metadata.Page[R], q *QueryCond[T], opts ...OptionFunc) (*metadata.Page[R], *gbatis.DB) {
	option := getOption(opts)
	// 如果需要分页忽略总数，不查询总数
	if !option.IgnoreTotal {
		total, countDb := SelectCount[T](q, opts...)
		if countDb.Error != nil {
			return page, countDb
		}
		page.Total = total
	}
	resultDb := buildCondition(q, opts...)
	var r R
	switch any(r).(type) {
	case map[string]any:
		var results []R
		resultDb.Scopes(paginate(page)).Scan(&results)
		page.RecordsMap = results
	default:
		var results []*R
		resultDb.Scopes(paginate(page)).Scan(&results)
		page.Records = results
	}
	return page, resultDb
}

// SelectStreamingPageGeneric 根据传入的泛型封装分页记录
// 第一个泛型代表数据库表实体
// 第二个泛型代表返回记录实体
func SelectStreamingPageGeneric[T any, R any, V Comparable](page *StreamingPage[R, V], q *QueryCond[T], opts ...OptionFunc) (*StreamingPage[R, V], *gbatis.DB) {
	option := getOption(opts)
	// 如果需要分页忽略总数，不查询总数
	if !option.IgnoreTotal {
		total, countDb := SelectCount[T](q, opts...)
		if countDb.Error != nil {
			return page, countDb
		}
		page.Total = total
	}
	resultDb := buildCondition(q, opts...)
	var r R
	switch any(r).(type) {
	case map[string]any:
		var results []R
		resultDb.Scopes(streamingPaginate(page)).Scan(&results)
		page.RecordsMap = results
	default:
		var results []*R
		resultDb.Scopes(streamingPaginate(page)).Scan(&results)
		page.Records = results
	}
	return page, resultDb
}

// SelectGeneric 根据传入的泛型封装记录
// 第一个泛型代表数据库表实体
// 第二个泛型代表返回记录实体
func SelectGeneric[T any, R any](q *QueryCond[T], opts ...OptionFunc) (R, *gbatis.DB) {
	var entity R
	resultDb := buildCondition(q, opts...)
	return entity, resultDb.Scan(&entity)
}

// SelectListGeneric 根据传入的泛型返回列表
//
// 新增：与 SelectPageGeneric 对应的列表版本，便于 Join 查询后直接 Scan 到 VO 列表。
// 老代码没有该函数，仅是新 API，老 SelectList 不受影响。
//
// 例（订单关联用户）：
//   q, _ := baseMapper.QueryWrapper[entity.Order]()
//   q.InnerJoins("user ON user.id = order.user_id").
//     Eq(&column.Status, 1)
//   list, db := baseMapper.SelectListGeneric[entity.Order, OrderVO](q)
func SelectListGeneric[T any, R any](q *QueryCond[T], opts ...OptionFunc) ([]*R, *gbatis.DB) {
	resultDb := buildCondition(q, opts...)
	var results []*R
	resultDb.Scan(&results)
	return results, resultDb
}

func Begin(opts ...*sql.TxOptions) *gbatis.DB {
	db := getDb()
	return db.Begin(opts...)
}

// Tx 事务 — 增强版（goroutine-local 嵌套识别）已迁移到 tx_nested.go

// paginate offset分页
func paginate[T any](p *metadata.Page[T]) func(db *gbatis.DB) *gbatis.DB {
	page := p.Current
	pageSize := p.Size
	return func(db *gbatis.DB) *gbatis.DB {
		if page <= 0 {
			page = 1
		}
		if pageSize <= 0 {
			pageSize = 10
		}
		offset := (page - 1) * pageSize
		return db.Offset(offset).Limit(pageSize)
	}
}

// streamingPaginate 流式分页，根据自增ID、雪花ID、时间等数值类型或者时间类型分页
// Tips: 相比于 offset 分页性能更好，走的是 range，缺点是没办法跳页查询
func streamingPaginate[T any, V Comparable](p *StreamingPage[T, V]) func(db *gbatis.DB) *gbatis.DB {
	column := getColumnName(p.ColumnName)
	startValue := p.StartValue
	limit := p.Limit
	return func(db *gbatis.DB) *gbatis.DB {
		// 下一页
		if p.Forward {
			return db.Where(fmt.Sprintf("%v > ?", column), startValue).Limit(limit)
		}
		// 上一页
		return db.Where(fmt.Sprintf("%v < ?", column), startValue).Order(fmt.Sprintf("%v DESC", column)).Limit(limit)
	}
}

func buildCondition[T any](q *QueryCond[T], opts ...OptionFunc) *gbatis.DB {
	db := getDb(opts...)
	resultDb := db.Model(new(T))
	if q != nil {
		// 这里清空参数，避免用户重复使用一个query条件
		q.queryArgs = make([]any, 0)

		if len(q.distinctColumns) > 0 {
			resultDb.Distinct(q.distinctColumns)
		}

		if len(q.selectColumns) > 0 {
			resultDb.Select(q.selectColumns)
		}

		if len(q.omitColumns) > 0 {
			resultDb.Omit(q.omitColumns...)
		}

		expressions := q.queryExpressions
		if len(expressions) > 0 {
			var sqlBuilder strings.Builder
			q.queryArgs = buildSqlAndArgs[T](expressions, &sqlBuilder, q.queryArgs)
			resultDb.Where(sqlBuilder.String(), q.queryArgs...)
		}

		// 新增：将 QueryCond 上的 JOIN 子句应用到 gbatis.DB
		// 老 QueryCond 上 q.joins == nil，此分支天然跳过，零侵入
		for _, j := range q.joins {
			applyJoinToDb(resultDb, j)
		}

		if q.orderBuilder.Len() > 0 {
			resultDb.Order(q.orderBuilder.String())
		}

		if q.groupBuilder.Len() > 0 {
			resultDb.Group(q.groupBuilder.String())
		}

		if q.havingBuilder.Len() > 0 {
			resultDb.Having(q.havingBuilder.String(), q.havingArgs...)
		}

		if q.limit != nil {
			resultDb.Limit(*q.limit)
		}

		if q.offset != 0 {
			resultDb.Offset(q.offset)
		}
	}
	return resultDb
}

func buildSqlAndArgs[T any](expressions []any, sqlBuilder *strings.Builder, queryArgs []any) []any {
	for _, v := range expressions {
		// 判断是否是columnValue类型
		switch segment := v.(type) {
		case *columnPointer:
			sqlBuilder.WriteString(segment.getSqlSegment() + " ")
		case *sqlKeyword:
			sqlBuilder.WriteString(segment.getSqlSegment() + " ")
		case *columnValue:
			if segment.value == config.And {
				sqlBuilder.WriteString(segment.value.(string) + " ")
				continue
			}
			if segment.value != "" {
				sqlBuilder.WriteString("? ")
				queryArgs = append(queryArgs, segment.value)
			}
		case *QueryCond[T]:
			// 当子条件不存在查询表达式时，无需进行递归处理
			if len(segment.queryExpressions) == 0 {
				continue
			}
			sqlBuilder.WriteString(config.LeftBracket + " ")
			// 递归处理条件
			queryArgs = buildSqlAndArgs[T](segment.queryExpressions, sqlBuilder, queryArgs)
			sqlBuilder.WriteString(config.RightBracket + " ")
		case *rawSqlSegment:
			// 新增：原始 SQL 段（用于 EXISTS/NOT EXISTS 子查询）
			sqlBuilder.WriteString(segment.getSqlSegment() + " ")
			if len(segment.args) > 0 {
				queryArgs = append(queryArgs, segment.args...)
			}
		case *subquerySegment:
			// 新增：子查询段（用于 IN 子查询、比较子查询等）
			sqlBuilder.WriteString(segment.getSqlSegment() + " ")
			if len(segment.args) > 0 {
				queryArgs = append(queryArgs, segment.args...)
			}
		}
	}
	return queryArgs
}

func getDb(opts ...OptionFunc) *gbatis.DB {
	option := getOption(opts)
	// Clauses()目的是为了初始化Db，如果db已经被初始化了,会直接返回db
	var db = globalDb.Clauses()

	// ==========================================
	// 全局 AutoCtx 模式: 用户没传 Db 时, 自动从 CtxProvider 拿 ctx
	// 这样业务代码不需要 baseMapper.AutoCtx()
	// ==========================================
	if option.Db == nil && AutoCtxEnabled() {
		ctx := currentCtx()
		if ctx != nil && ctx != context.Background() {
			db = globalDb.Session(&gbatis.Session{Context: ctx}).Clauses()
		}
	}

	if option.Db != nil {
		db = option.Db.Clauses()
		// 全局 AutoCtx 启用时, 给用户传入的 db 也注入 ctx (与 AutoCtx() 行为一致)
		if AutoCtxEnabled() {
			if ctx := currentCtx(); ctx != nil && ctx != context.Background() {
				db = db.WithContext(ctx).Clauses()
			}
		}
	}

	// 设置需要忽略的字段
	setOmitIfNeed(option, db)

	// 设置选择的字段
	setSelectIfNeed(option, db)

	return db
}

func getOption(opts []OptionFunc) Option {
	var config Option
	for _, op := range opts {
		op(&config)
	}
	return config
}

func setSelectIfNeed(option Option, db *gbatis.DB) {
	if len(option.Selects) > 0 {
		var columnNames []string
		for _, column := range option.Selects {
			columnName := getColumnName(column)
			columnNames = append(columnNames, columnName)
		}
		db.Select(columnNames)
	}
}

func setOmitIfNeed(option Option, db *gbatis.DB) {
	if len(option.Omits) > 0 {
		var columnNames []string
		for _, column := range option.Omits {
			columnName := getColumnName(column)
			columnNames = append(columnNames, columnName)
		}
		db.Omit(columnNames...)
	}
}

func getPkColumnName[T any]() string {
	var entity T
	entityType := reflect.TypeOf(entity)
	numField := entityType.NumField()
	var columnName string
	for i := 0; i < numField; i++ {
		field := entityType.Field(i)
		tagSetting := schema.ParseTagSetting(field.Tag.Get("gbatis"), ";")
		isPrimaryKey := utils.CheckTruth(tagSetting["PRIMARYKEY"], tagSetting["PRIMARY_KEY"])
		if isPrimaryKey {
			name, ok := tagSetting["COLUMN"]
			if !ok {
				namingStrategy := schema.NamingStrategy{}
				name = namingStrategy.ColumnName("", field.Name)
			}
			columnName = name
			break
		}
	}
	if columnName == "" {
		return config.DefaultPrimaryName
	}
	return columnName
}

// getColumnNameMap 从实体获取字段名到列名的映射
func getColumnNameMap(entity any) map[string]string {
	columnNameMap := make(map[string]string)
	entityValue := reflect.ValueOf(entity)
	entityType := entityValue.Type()

	// 如果是指针，获取指向的类型
	if entityType.Kind() == reflect.Ptr {
		entityValue = entityValue.Elem()
		entityType = entityValue.Type()
	}

	// 只处理结构体
	if entityType.Kind() != reflect.Struct {
		return columnNameMap
	}

	numField := entityType.NumField()
	namingStrategy := schema.NamingStrategy{}

	for i := 0; i < numField; i++ {
		field := entityType.Field(i)
		// 跳过非导出字段
		if !field.IsExported() {
			continue
		}

		tagSetting := schema.ParseTagSetting(field.Tag.Get("gbatis"), ";")
		var columnName string

		if name, ok := tagSetting["COLUMN"]; ok {
			columnName = name
		} else {
			columnName = namingStrategy.ColumnName("", field.Name)
		}

		columnNameMap[field.Name] = columnName
	}

	return columnNameMap
}
