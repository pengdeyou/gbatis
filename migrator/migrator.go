// Package migrator 依据实体元数据同步数据库表结构。
//
// 支持建表、加列、删列、删表与表存在性检查。
package migrator

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"gitee.com/gbatis/gbatis/v2/dialect"
	"gitee.com/gbatis/gbatis/v2/engine"
	"gitee.com/gbatis/gbatis/v2/metadata"
)

// Migrator 负责依据实体元数据同步数据库表结构。
type Migrator struct {
	engine *engine.Engine
}

// NewMigrator 创建迁移器。
func NewMigrator(e *engine.Engine) *Migrator { return &Migrator{engine: e} }

// CreateTable 根据实体元数据生成并执行建表语句。
func (m *Migrator) CreateTable(ctx context.Context, entity any) error {
	return m.CreateTableAs(ctx, entity, "")
}

// CreateTableAs 按实体元数据建表，但使用指定表名。
//
// 分片场景用来创建物理表（逻辑表结构一致，表名不同）：
//
//	m.CreateTableAs(ctx, &User{}, "users_0")
func (m *Migrator) CreateTableAs(ctx context.Context, entity any, table string) error {
	meta, err := metadata.MetaOf(entity)
	if err != nil {
		return err
	}
	d := m.engine.Dialect()
	if table == "" {
		table = meta.Table
	}
	sql, err := m.buildCreateTable(meta, d, table)
	if err != nil {
		return err
	}
	if _, err := m.engine.ExecContext(ctx, sql); err != nil {
		return fmt.Errorf("gbatis: 建表失败: %w", err)
	}
	return nil
}

// buildCreateTable 生成建表 DDL。
func (m *Migrator) buildCreateTable(meta *metadata.ModelMeta, d dialect.Dialect, table string) (string, error) {
	var b strings.Builder
	b.WriteString("CREATE TABLE IF NOT EXISTS ")
	b.WriteString(d.Quote(table))
	b.WriteString(" (")

	var defs []string
	for _, f := range meta.Fields {
		defs = append(defs, m.buildColumnDef(f, d))
	}
	if pk := m.primaryKeyClause(meta, d); pk != "" {
		defs = append(defs, pk)
	}

	// 唯一索引
	var uniqueCols []string
	var indexCols []string
	for _, f := range meta.Fields {
		switch {
		case f.UniqueIndex:
			uniqueCols = append(uniqueCols, d.Quote(f.Column))
		case f.HasIndex:
			indexCols = append(indexCols, d.Quote(f.Column))
		}
	}
	if len(uniqueCols) > 0 {
		defs = append(defs, "CONSTRAINT "+d.Quote("uk_"+meta.Table+"_"+strings.Join(uniqueCols, "_"))+
			" UNIQUE ("+strings.Join(uniqueCols, ", ")+")")
	}
	if len(indexCols) > 0 {
		defs = append(defs, "INDEX "+d.Quote("idx_"+meta.Table+"_"+strings.Join(indexCols, "_"))+
			" ("+strings.Join(indexCols, ", ")+")")
	}

	b.WriteString(strings.Join(defs, ", "))
	b.WriteString(")")
	return b.String(), nil
}

// buildColumnDef 生成单列定义。
func (m *Migrator) buildColumnDef(f *metadata.FieldMeta, d dialect.Dialect) string {
	var b strings.Builder
	b.WriteString(d.Quote(f.Column))
	b.WriteString(" ")
	b.WriteString(d.ColumnType(f))

	switch d.(type) {
	case dialect.SQLiteDialect:
		// SQLite 的 AUTOINCREMENT 只能用在恰好是 "INTEGER PRIMARY KEY" 的列上，
		// 因此自增主键必须内联 PRIMARY KEY，不能由表级约束另行声明。
		if f.AutoIncrement && f.PrimaryKey {
			b.WriteString(" PRIMARY KEY AUTOINCREMENT")
		}
	case dialect.PostgresDialect:
		// PostgreSQL 用 SERIAL/BIGSERIAL 表达自增
		if f.AutoIncrement && f.PrimaryKey {
			switch f.GoType.Kind() {
			case reflect.Int64:
				b.WriteString(" BIGSERIAL")
			default:
				b.WriteString(" SERIAL")
			}
		}
	default:
		if f.AutoIncrement && f.PrimaryKey {
			b.WriteString(" ")
			b.WriteString(d.AutoIncrementClause())
		}
	}

	// 唯一索引列不允许声明 NOT NULL：多条记录的默认空值会互相冲突，
	// 插入时零值统一写 NULL（见 Insert 的处理）。
	//
	// 声明了 insertStrategy:not_null 的列同样不加 NOT NULL：
	// 该策略的含义就是「零值不写入」，列必须允许 NULL 才不冲突。
	if !f.Nullable && !f.UniqueIndex && !f.Unique && f.InsertStrategy != metadata.StrategyNotNull {
		b.WriteString(" NOT NULL")
	}
	if f.HasDefault && !f.AutoIncrement {
		b.WriteString(" DEFAULT ")
		b.WriteString(f.Default)
	}
	if f.Comment != "" {
		b.WriteString(" COMMENT ")
		b.WriteString(fmt.Sprintf("'%s'", f.Comment))
	}
	return b.String()
}

// primaryKeyClause 生成表级主键约束，SQLite 的内联自增主键需要跳过。
func (m *Migrator) primaryKeyClause(meta *metadata.ModelMeta, d dialect.Dialect) string {
	var primaryCols []string
	inline := false
	for _, f := range meta.Fields {
		if !f.PrimaryKey {
			continue
		}
		if _, ok := d.(dialect.SQLiteDialect); ok && f.AutoIncrement {
			inline = true // 已在列定义中内联 PRIMARY KEY
			continue
		}
		primaryCols = append(primaryCols, d.Quote(f.Column))
	}
	if inline || len(primaryCols) == 0 {
		return ""
	}
	return "PRIMARY KEY (" + strings.Join(primaryCols, ", ") + ")"
}

// AddColumn 添加列。
func (m *Migrator) AddColumn(ctx context.Context, entity any, fieldName string) error {
	meta, err := metadata.MetaOf(entity)
	if err != nil {
		return err
	}
	f := meta.FieldByName(fieldName)
	if f == nil {
		return fmt.Errorf("gbatis: 实体 %s 没有字段 %s", meta.Type.Name(), fieldName)
	}
	sql := fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s",
		m.engine.Dialect().Quote(meta.Table),
		m.engine.Dialect().Quote(f.Column)+" "+m.engine.Dialect().ColumnType(f))
	if _, err := m.engine.ExecContext(ctx, sql); err != nil {
		return fmt.Errorf("gbatis: 添加列失败: %w", err)
	}
	return nil
}

// DropColumn 删除列。
func (m *Migrator) DropColumn(ctx context.Context, entity any, fieldName string) error {
	meta, err := metadata.MetaOf(entity)
	if err != nil {
		return err
	}
	f := meta.FieldByName(fieldName)
	if f == nil {
		return fmt.Errorf("gbatis: 实体 %s 没有字段 %s", meta.Type.Name(), fieldName)
	}
	sql := fmt.Sprintf("ALTER TABLE %s DROP COLUMN %s",
		m.engine.Dialect().Quote(meta.Table),
		m.engine.Dialect().Quote(f.Column))
	if _, err := m.engine.ExecContext(ctx, sql); err != nil {
		return fmt.Errorf("gbatis: 删除列失败: %w", err)
	}
	return nil
}

// DropTable 删除表。
func (m *Migrator) DropTable(ctx context.Context, entity any) error {
	meta, err := metadata.MetaOf(entity)
	if err != nil {
		return err
	}
	return m.DropTableAs(ctx, entity, meta.Table)
}

// DropTableAs 删除指定表名的表。
func (m *Migrator) DropTableAs(ctx context.Context, entity any, table string) error {
	if table == "" {
		meta, err := metadata.MetaOf(entity)
		if err != nil {
			return err
		}
		table = meta.Table
	}
	sql := fmt.Sprintf("DROP TABLE IF EXISTS %s", m.engine.Dialect().Quote(table))
	if _, err := m.engine.ExecContext(ctx, sql); err != nil {
		return fmt.Errorf("gbatis: 删除表失败: %w", err)
	}
	return nil
}

// TableExists 判断表是否存在。
func (m *Migrator) TableExists(ctx context.Context, entity any) (bool, error) {
	meta, err := metadata.MetaOf(entity)
	if err != nil {
		return false, err
	}
	return m.TableExistsAs(ctx, entity, meta.Table)
}

// TableExistsAs 判断指定表名的表是否存在。
func (m *Migrator) TableExistsAs(ctx context.Context, entity any, table string) (bool, error) {
	if table == "" {
		meta, err := metadata.MetaOf(entity)
		if err != nil {
			return false, err
		}
		table = meta.Table
	}
	d := m.engine.Dialect()
	var query string
	switch d.(type) {
	case dialect.PostgresDialect:
		query = "SELECT COUNT(*) FROM information_schema.tables WHERE table_name = $1 AND table_schema = 'public'"
	case dialect.SQLiteDialect:
		query = "SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?"
	default:
		query = "SELECT COUNT(*) FROM information_schema.tables WHERE table_name = ?"
	}
	var n int64
	if err := m.engine.QueryRowContext(ctx, query, table).Scan(&n); err != nil {
		return false, fmt.Errorf("gbatis: 检查表是否存在失败: %w", err)
	}
	return n > 0, nil
}
