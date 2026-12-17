package gbatis

import (
	"fmt"
	"reflect"
	"strings"
)

// Migrator 负责依据实体元数据同步数据库表结构。
type Migrator struct {
	engine *Engine
}

// NewMigrator 创建迁移器。
func NewMigrator(e *Engine) *Migrator { return &Migrator{engine: e} }

// CreateTable 根据实体元数据生成并执行建表语句。
func (m *Migrator) CreateTable(ctx Context, entity any) error {
	meta, err := MetaOf(entity)
	if err != nil {
		return err
	}
	d := m.engine.dialect
	sql, err := m.buildCreateTable(meta, d)
	if err != nil {
		return err
	}
	if _, err := m.engine.ExecContext(ctx, sql); err != nil {
		return fmt.Errorf("gbatis: 建表失败: %w", err)
	}
	return nil
}

// buildCreateTable 生成建表 DDL。
func (m *Migrator) buildCreateTable(meta *ModelMeta, d Dialect) (string, error) {
	var b strings.Builder
	b.WriteString("CREATE TABLE IF NOT EXISTS ")
	b.WriteString(d.Quote(meta.Table))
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
func (m *Migrator) buildColumnDef(f *FieldMeta, d Dialect) string {
	var b strings.Builder
	b.WriteString(d.Quote(f.Column))
	b.WriteString(" ")
	b.WriteString(d.ColumnType(f))

	switch d.(type) {
	case SQLiteDialect:
		// SQLite 的 AUTOINCREMENT 只能用在恰好是 "INTEGER PRIMARY KEY" 的列上，
		// 因此自增主键必须内联 PRIMARY KEY，不能由表级约束另行声明。
		if f.AutoIncrement && f.PrimaryKey {
			b.WriteString(" PRIMARY KEY AUTOINCREMENT")
		}
	case PostgresDialect:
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
	if !f.Nullable && !f.UniqueIndex && !f.Unique {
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
func (m *Migrator) primaryKeyClause(meta *ModelMeta, d Dialect) string {
	var primaryCols []string
	inline := false
	for _, f := range meta.Fields {
		if !f.PrimaryKey {
			continue
		}
		if _, ok := d.(SQLiteDialect); ok && f.AutoIncrement {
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
func (m *Migrator) AddColumn(ctx Context, entity any, fieldName string) error {
	meta, err := MetaOf(entity)
	if err != nil {
		return err
	}
	f := meta.FieldByName(fieldName)
	if f == nil {
		return fmt.Errorf("gbatis: 实体 %s 没有字段 %s", meta.Type.Name(), fieldName)
	}
	sql := fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s",
		m.engine.dialect.Quote(meta.Table),
		m.engine.dialect.Quote(f.Column)+" "+m.engine.dialect.ColumnType(f))
	if _, err := m.engine.ExecContext(ctx, sql); err != nil {
		return fmt.Errorf("gbatis: 添加列失败: %w", err)
	}
	return nil
}

// DropColumn 删除列。
func (m *Migrator) DropColumn(ctx Context, entity any, fieldName string) error {
	meta, err := MetaOf(entity)
	if err != nil {
		return err
	}
	f := meta.FieldByName(fieldName)
	if f == nil {
		return fmt.Errorf("gbatis: 实体 %s 没有字段 %s", meta.Type.Name(), fieldName)
	}
	sql := fmt.Sprintf("ALTER TABLE %s DROP COLUMN %s",
		m.engine.dialect.Quote(meta.Table),
		m.engine.dialect.Quote(f.Column))
	if _, err := m.engine.ExecContext(ctx, sql); err != nil {
		return fmt.Errorf("gbatis: 删除列失败: %w", err)
	}
	return nil
}

// DropTable 删除表。
func (m *Migrator) DropTable(ctx Context, entity any) error {
	meta, err := MetaOf(entity)
	if err != nil {
		return err
	}
	sql := fmt.Sprintf("DROP TABLE IF EXISTS %s", m.engine.dialect.Quote(meta.Table))
	if _, err := m.engine.ExecContext(ctx, sql); err != nil {
		return fmt.Errorf("gbatis: 删除表失败: %w", err)
	}
	return nil
}

// TableExists 判断表是否存在。
func (m *Migrator) TableExists(ctx Context, entity any) (bool, error) {
	meta, err := MetaOf(entity)
	if err != nil {
		return false, err
	}
	d := m.engine.dialect
	var query string
	switch d.(type) {
	case PostgresDialect:
		query = "SELECT COUNT(*) FROM information_schema.tables WHERE table_name = $1 AND table_schema = 'public'"
	case SQLiteDialect:
		query = "SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?"
	default:
		query = "SELECT COUNT(*) FROM information_schema.tables WHERE table_name = ?"
	}
	var n int64
	if err := m.engine.QueryRowContext(ctx, query, meta.Table).Scan(&n); err != nil {
		return false, fmt.Errorf("gbatis: 检查表是否存在失败: %w", err)
	}
	return n > 0, nil
}
