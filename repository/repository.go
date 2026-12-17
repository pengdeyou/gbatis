// Package repository 定义与存储形态无关的仓储契约。
//
// 关系型实现基于 Query/CRUD；非关系型（如 MongoDB）实现同一契约，
// 上层业务代码不感知底层是 SQL 还是文档存储。
package repository

import (
	"context"
	"fmt"
)

// ErrNoRows 表示查询未命中任何记录。
var ErrNoRows = fmt.Errorf("gbatis: 查询未命中记录")

// Repository 是与存储形态无关的仓储契约。
//
// 关系型实现基于 Query/CRUD；非关系型（如 MongoDB）实现同一契约，
// 上层业务代码不感知底层是 SQL 还是文档存储。
type Repository[T any] interface {
	// Insert 插入一个文档。
	Insert(ctx context.Context, doc *T) error
	// InsertMany 批量插入。
	InsertMany(ctx context.Context, docs []T) error
	// FindByID 按主键查询，未命中返回 ErrNoRows。
	FindByID(ctx context.Context, id any) (*T, error)
	// Find 按过滤条件查询。
	Find(ctx context.Context, filter any, opts ...FindOption) ([]T, error)
	// FindOne 按过滤条件查询单条。
	FindOne(ctx context.Context, filter any, opts ...FindOption) (*T, error)
	// Count 统计符合条件的文档数。
	Count(ctx context.Context, filter any) (int64, error)
	// Update 按过滤条件更新（$set 语义）。
	Update(ctx context.Context, filter any, update any) (int64, error)
	// Delete 按过滤条件删除。
	Delete(ctx context.Context, filter any) (int64, error)
}

// FindOption 是查询选项。
type FindOption func(*FindOptions)

// FindOptions 是查询选项集合。
type FindOptions struct {
	// Limit 限制条数，0 表示不限制。
	Limit int64
	// Skip 跳过条数。
	Skip int64
	// Sort 排序字段与方向，如 "created_at" 或 "-created_at"。
	Sort map[string]int
}

// WithLimit 设置返回条数上限。
func WithLimit(n int64) FindOption {
	return func(o *FindOptions) { o.Limit = n }
}

// WithSkip 设置跳过条数。
func WithSkip(n int64) FindOption {
	return func(o *FindOptions) { o.Skip = n }
}

// WithSort 按字段排序，asc 为 true 升序。
func WithSort(field string, asc bool) FindOption {
	return func(o *FindOptions) {
		if o.Sort == nil {
			o.Sort = map[string]int{}
		}
		if asc {
			o.Sort[field] = 1
		} else {
			o.Sort[field] = -1
		}
	}
}

// NewFindOptions 应用选项并返回结果。
func NewFindOptions(opts ...FindOption) *FindOptions {
	o := &FindOptions{}
	for _, opt := range opts {
		if opt != nil {
			opt(o)
		}
	}
	return o
}

// 确保编译期满足契约
var _ = func() bool {
	var _ Repository[struct{}]
	return true
}
