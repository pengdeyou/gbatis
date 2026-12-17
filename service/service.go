// Package service 提供 MyBatis-Plus 风格的通用服务层。
//
// Service 把「实体 + 条件构造器 + 引擎」封装成面向业务的服务接口，
// 是 MyBatis-Plus 日常使用的主要入口：
//
//	type UserService struct {
//	    gbatis.BaseService[User]
//	}
//
//	svc := gbatis.NewService[User](engine)
//	users, err := svc.List(ctx, gbatis.NewQueryWrapper[User]().Eq("status", 1))
//	one,  err := svc.GetById(ctx, 1)
//	n,    err := svc.UpdateById(ctx, &User{ID: 1, Status: 2})
package service

import (
	"context"
	"fmt"

	"gitee.com/gbatis/gbatis/v2/dialect"
	"gitee.com/gbatis/gbatis/v2/engine"
	"gitee.com/gbatis/gbatis/v2/metadata"
	"gitee.com/gbatis/gbatis/v2/query"
	"gitee.com/gbatis/gbatis/v2/wrapper"
)

// Service 是通用服务层。
type Service[T any] struct {
	engine  *engine.Engine
	dialect dialect.Dialect
	meta    *metadata.ModelMeta
	// exec 可替换为事务句柄（构造带事务的服务）。
	exec engine.Executor
}

// NewService 创建服务（绑定引擎）。
func NewService[T any](e *engine.Engine) *Service[T] {
	s := &Service[T]{engine: e}
	s.dialect = e.Dialect()
	s.exec = e
	s.meta, _ = metadata.MetaOf(new(T))
	return s
}

// NewServiceWithTx 创建绑定事务的服务。
func NewServiceWithTx[T any](tx *engine.Tx) *Service[T] {
	s := &Service[T]{engine: tx.Engine(), exec: tx}
	s.dialect = tx.Engine().Dialect()
	s.meta, _ = metadata.MetaOf(new(T))
	return s
}

// Engine 返回底层引擎。
func (s *Service[T]) Engine() *engine.Engine { return s.engine }

// Meta 返回实体元数据。
func (s *Service[T]) Meta() *metadata.ModelMeta { return s.meta }

// Table 返回表名。
func (s *Service[T]) Table() string {
	if s.meta == nil {
		return ""
	}
	return s.meta.Table
}

// Executor 返回当前执行器。
func (s *Service[T]) Executor() engine.Executor { return s.exec }

// wrapperOf 把条件构造器转成 query（兼容 nil）。
func (s *Service[T]) wrapperOf(w *wrapper.QueryWrapper[T]) *query.Query[T] {
	if w == nil {
		return query.NewQuery[T]()
	}
	return w.ToQuery()
}

// ---------- 查询 ----------

// List 按条件查询列表。
func (s *Service[T]) List(ctx context.Context, w *wrapper.QueryWrapper[T]) ([]T, error) {
	return s.wrapperOf(w).Find(ctx, s.exec)
}

// ListByPage 分页查询并返回总数。
func (s *Service[T]) ListByPage(ctx context.Context, w *wrapper.QueryWrapper[T], page, size int) (*query.Page[T], error) {
	return s.wrapperOf(w).Paginate(ctx, s.exec, page, size)
}

// GetById 按主键查询单条，未命中返回 ErrNoRows。
func (s *Service[T]) GetById(ctx context.Context, id any) (*T, error) {
	if s.meta == nil || len(s.meta.PrimaryKeys) == 0 {
		return nil, fmt.Errorf("gbatis: 实体没有主键，无法按主键查询")
	}
	q := query.NewQuery[T]()
	q.Where(eqExpr(s.meta.PrimaryKeys[0].Column, id))
	item, ok, err := q.FindOne(ctx, s.exec)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, query.ErrNoRows
	}
	return &item, nil
}

// GetOne 按条件查询单条，未命中返回 ErrNoRows。
func (s *Service[T]) GetOne(ctx context.Context, w *wrapper.QueryWrapper[T]) (*T, error) {
	q := s.wrapperOf(w)
	item, ok, err := q.FindOne(ctx, s.exec)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, query.ErrNoRows
	}
	return &item, nil
}

// GetOneOrNil 按条件查询单条，未命中返回 nil。
func (s *Service[T]) GetOneOrNil(ctx context.Context, w *wrapper.QueryWrapper[T]) (*T, error) {
	q := s.wrapperOf(w)
	item, ok, err := q.FindOne(ctx, s.exec)
	if err != nil || !ok {
		return nil, err
	}
	return &item, nil
}

// Count 按条件统计行数。
func (s *Service[T]) Count(ctx context.Context, w *wrapper.QueryWrapper[T]) (int64, error) {
	return s.wrapperOf(w).Count(ctx, s.exec)
}

// Exists 判断是否存在符合条件的行。
func (s *Service[T]) Exists(ctx context.Context, w *wrapper.QueryWrapper[T]) (bool, error) {
	return s.wrapperOf(w).Exists(ctx, s.exec)
}

// ---------- 写入 ----------

// Save 插入或更新单个实体。
func (s *Service[T]) Save(ctx context.Context, entity *T) (int64, error) {
	return ormSave(ctx, s.exec, s.dialect, entity)
}

// SaveBatch 批量插入。
func (s *Service[T]) SaveBatch(ctx context.Context, entities []*T) (int64, error) {
	return ormBatchInsert(ctx, s.exec, s.dialect, entities)
}

// UpdateById 按主键更新实体。
func (s *Service[T]) UpdateById(ctx context.Context, entity *T) (int64, error) {
	return ormUpdate(ctx, s.exec, s.dialect, entity)
}

// Update 按条件更新实体字段（entity 的非零字段作为待更新列）。
func (s *Service[T]) Update(ctx context.Context, w *wrapper.QueryWrapper[T], entity *T) (int64, error) {
	uw, err := s.toUpdateWrapper(w, entity)
	if err != nil {
		return 0, err
	}
	return uw.Update(ctx, s.exec, s.dialect)
}

// UpdateBatchBy 按条件批量更新实体字段。
func (s *Service[T]) UpdateBatchBy(ctx context.Context, w *wrapper.QueryWrapper[T], entity *T) (int64, error) {
	return s.Update(ctx, w, entity)
}

// RemoveById 按主键删除。
func (s *Service[T]) RemoveById(ctx context.Context, id any) (int64, error) {
	if s.meta == nil || len(s.meta.PrimaryKeys) == 0 {
		return 0, fmt.Errorf("gbatis: 实体没有主键，无法按主键删除")
	}
	q := query.NewQuery[T]()
	q.Where(eqExpr(s.meta.PrimaryKeys[0].Column, id))
	return ormDeleteWhere(ctx, s.exec, s.dialect, s.meta.Table, q.Conds()...)
}

// Remove 按条件删除。
//
// 实体含逻辑删除字段且开启自动逻辑删除时，会转为逻辑删除（对齐 MyBatis-Plus）。
func (s *Service[T]) Remove(ctx context.Context, w *wrapper.QueryWrapper[T]) (int64, error) {
	q := s.wrapperOf(w)
	return ormDeleteWhere(ctx, s.exec, s.dialect, s.meta.Table, q.Conds()...)
}

// RemoveLogic 按主键逻辑删除。
func (s *Service[T]) RemoveLogic(ctx context.Context, entity *T) (int64, error) {
	return ormDeleteLogicBy(ctx, s.exec, s.dialect, entity)
}

// RemoveLogicBy 按条件逻辑删除。
func (s *Service[T]) RemoveLogicBy(ctx context.Context, w *wrapper.QueryWrapper[T]) (int64, error) {
	q := s.wrapperOf(w)
	return ormDeleteLogicWhere(ctx, s.exec, s.dialect, s.meta.Table, q.Conds()...)
}

// Restore 按主键恢复（撤销逻辑删除）。
func (s *Service[T]) Restore(ctx context.Context, entity *T) (int64, error) {
	return ormRestoreLogicBy(ctx, s.exec, s.dialect, entity)
}

// RemovePhysical 按主键物理删除（忽略逻辑删除设置）。
func (s *Service[T]) RemovePhysical(ctx context.Context, entity *T) (int64, error) {
	return ormPhysicalDeleteBy(ctx, s.exec, s.dialect, entity)
}

// toUpdateWrapper 把实体字段转成更新条件构造器。
func (s *Service[T]) toUpdateWrapper(w *wrapper.QueryWrapper[T], entity *T) (*wrapper.UpdateWrapper[T], error) {
	uw := wrapper.NewUpdateWrapper[T]()
	if w != nil {
		for _, c := range w.Conds() {
			uw.Where(c)
		}
	}
	if entity == nil {
		return uw, nil
	}
	fields, err := nonZeroFields(entity)
	if err != nil {
		return nil, err
	}
	for _, f := range fields {
		uw.Set(f.column, f.value)
	}
	return uw, nil
}
