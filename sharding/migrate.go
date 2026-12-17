package sharding

import (
	"context"

	"gitee.com/gbatis/gbatis/v2/engine"
	"gitee.com/gbatis/gbatis/v2/metadata"
	"gitee.com/gbatis/gbatis/v2/migrator"
)

// CreateTables 按分片配置创建逻辑表与全部物理表。
//
// 物理表结构与逻辑表完全一致（主键、自增、索引都保留），
// 只有表名不同——这正是分片表建表需要的语义。
//
//	err := sharding.CreateTables(ctx, engine, cfg, &User{})
func CreateTables(ctx context.Context, e *engine.Engine, cfg *Config, entity any) error {
	meta, err := metadata.MetaOf(entity)
	if err != nil {
		return err
	}
	m := migrator.NewMigrator(e)
	if err := m.CreateTable(ctx, entity); err != nil {
		return err
	}
	t, ok := cfg.Table(meta.Table)
	if !ok {
		return nil
	}
	for i := 0; i < t.Count; i++ {
		if err := m.CreateTableAs(ctx, entity, t.Physical(i)); err != nil {
			return err
		}
	}
	return nil
}

// DropTables 删除逻辑表与全部物理表。
func DropTables(ctx context.Context, e *engine.Engine, cfg *Config, entity any) error {
	meta, err := metadata.MetaOf(entity)
	if err != nil {
		return err
	}
	m := migrator.NewMigrator(e)
	if err := m.DropTable(ctx, entity); err != nil {
		return err
	}
	t, ok := cfg.Table(meta.Table)
	if !ok {
		return nil
	}
	for i := 0; i < t.Count; i++ {
		if err := m.DropTableAs(ctx, entity, t.Physical(i)); err != nil {
			return err
		}
	}
	return nil
}
