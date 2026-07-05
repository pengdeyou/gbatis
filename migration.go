// ==========================================
// gbatis Migration (v1.0.30+)
// ==========================================
// 类 golang-migrate 版本化迁移 + 与实体结构 diff 自动生成 SQL
//
// 设计:
//   - 每个迁移一个 .sql 文件 (或 struct 方法), 含 Up/Down
//   - Migration 表自动创建 (gbatis_migrations), 记录已执行版本
//   - Migrator 提供: Up / Down / To / Steps / Fresh
//   - Diff 通过对比 model struct vs 实际 DB schema, 生成 ALTER
//
// 用法:
//
//   type AddUserEmail struct{}
//   func (AddUserEmail) Version() string { return "001_add_email" }
//   func (AddUserEmail) Up(tx *gbatis.Migration) error {
//       return tx.Exec("ALTER TABLE users ADD COLUMN email VARCHAR(255)")
//   }
//   func (AddUserEmail) Down(tx *gbatis.Migration) error {
//       return tx.Exec("ALTER TABLE users DROP COLUMN email")
//   }
//
//   m := gbatis.NewMigrator(db, "gbatis_migrations")
//   m.Register(AddUserEmail{})
//   m.Up()
//
//   // 实体 diff 生成迁移
//   m.DiffFromEntity(&User{})  // 输出缺失字段的 ALTER SQL

package gbatis

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"
)

// Migration 单个迁移
type Migration interface {
	Version() string // 唯一版本号, 如 "001" / "20240705_add_email"
	Up(tx *MigrationTx) error
	Down(tx *MigrationTx) error
	Description() string // 描述 (可选)
}

// MigrationTx 迁移事务
type MigrationTx struct {
	db  *DB
	ctx context.Context
}

// Exec 执行 SQL
func (tx *MigrationTx) Exec(sql string, args ...interface{}) error {
	_, err := tx.db.Statement.ConnPool.ExecContext(tx.ctx, sql, args...)
	return err
}

// Query 查询
func (tx *MigrationTx) Query(sql string, args ...interface{}) (*DB, error) {
	return tx.db.Raw(sql, args...), nil
}

// MigrationManager 迁移管理器
type MigrationManager struct {
	db         *DB
	tableName  string
	migrations []Migration
	mu         sync.RWMutex
}

// NewMigrationManager
func NewMigrationManager(db *DB, tableName string) *MigrationManager {
	if tableName == "" {
		tableName = "gbatis_migrations"
	}
	return &MigrationManager{db: db, tableName: tableName}
}

// Register 注册迁移
func (m *MigrationManager) Register(ms ...Migration) *MigrationManager {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.migrations = append(m.migrations, ms...)
	return m
}

// Migrations 已注册列表
func (m *MigrationManager) Migrations() []Migration {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]Migration, len(m.migrations))
	copy(out, m.migrations)
	return out
}

// Ensure 确 保迁移表存在
func (m *MigrationManager) Ensure() error {
	sql := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
		version VARCHAR(255) PRIMARY KEY,
		description TEXT,
		applied_at DATETIME
	)`, m.tableName)
	_, err := m.db.Statement.ConnPool.ExecContext(context.Background(), sql)
	return err
}

// applied 已应用版本
func (m *MigrationManager) applied() (map[string]time.Time, error) {
	if err := m.Ensure(); err != nil {
		return nil, err
	}
	rows, err := m.db.Statement.ConnPool.QueryContext(context.Background(),
		fmt.Sprintf("SELECT version, applied_at FROM %s", m.tableName))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]time.Time)
	for rows.Next() {
		var ver string
		var ts time.Time
		if err := rows.Scan(&ver, &ts); err != nil {
			return nil, err
		}
		out[ver] = ts
	}
	return out, nil
}

// Up 应用所有未执行的迁移
func (m *MigrationManager) Up() error {
	return m.Steps(len(m.Migrations()))
}

// Down 回退所有迁移
func (m *MigrationManager) Down() error {
	return m.Steps(-len(m.Migrations()))
}

// To 迁移到指定版本 (含)
//
//   m.To("003")  → 应用到 003
//   m.To("001")  → 回退到 001
func (m *MigrationManager) To(version string) error {
	ms := m.Migrations()
	idx := -1
	for i, mm := range ms {
		if mm.Version() == version {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("migration %q not found", version)
	}
	return m.Steps(idx + 1) // 当前到 idx
}

// Steps 应用/回退 n 步 (正数=Up, 负数=Down)
func (m *MigrationManager) Steps(n int) error {
	if n == 0 {
		return nil
	}
	applied, err := m.applied()
	if err != nil {
		return err
	}
	ms := m.Migrations()

	// 按 Version 排序
	sort.SliceStable(ms, func(i, j int) bool {
		return ms[i].Version() < ms[j].Version()
	})

	if n > 0 {
		// Up
		count := 0
		for _, mm := range ms {
			if _, ok := applied[mm.Version()]; ok {
				continue
			}
			if err := m.runOne(mm, true); err != nil {
				return fmt.Errorf("migration %s up failed: %w", mm.Version(), err)
			}
			count++
			if count >= n {
				break
			}
		}
	} else {
		// Down (逆序)
		count := 0
		for i := len(ms) - 1; i >= 0; i-- {
			mm := ms[i]
			if _, ok := applied[mm.Version()]; !ok {
				continue
			}
			if err := m.runOne(mm, false); err != nil {
				return fmt.Errorf("migration %s down failed: %w", mm.Version(), err)
			}
			count++
			if -count <= n {
				break
			}
		}
	}
	return nil
}

func (m *MigrationManager) runOne(mm Migration, up bool) error {
	tx := m.db.Begin()
	if tx.Error != nil {
		return tx.Error
	}
	mt := &MigrationTx{db: tx, ctx: context.Background()}

	var err error
	if up {
		err = mm.Up(mt)
	} else {
		err = mm.Down(mt)
	}
	if err != nil {
		tx.Rollback()
		return err
	}

	// 记录 applied / 删除记录
	if up {
		_, err = tx.Statement.ConnPool.ExecContext(context.Background(),
			fmt.Sprintf("INSERT INTO %s (version, description, applied_at) VALUES (?, ?, ?)", m.tableName),
			mm.Version(), mm.Description(), time.Now())
	} else {
		_, err = tx.Statement.ConnPool.ExecContext(context.Background(),
			fmt.Sprintf("DELETE FROM %s WHERE version = ?", m.tableName),
			mm.Version())
	}
	if err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit().Error
}

// Fresh 回退所有 + 重新应用
func (m *MigrationManager) Fresh() error {
	if err := m.Down(); err != nil {
		return err
	}
	return m.Up()
}

// Status 当前迁移状态
type MigrationStatus struct {
	Version     string
	Description string
	Applied     bool
	AppliedAt   time.Time
}

// Status 获取所有迁移状态
func (m *MigrationManager) Status() ([]MigrationStatus, error) {
	applied, err := m.applied()
	if err != nil {
		return nil, err
	}
	out := make([]MigrationStatus, 0)
	for _, mm := range m.Migrations() {
		ts, ok := applied[mm.Version()]
		out = append(out, MigrationStatus{
			Version:     mm.Version(),
			Description: mm.Description(),
			Applied:     ok,
			AppliedAt:   ts,
		})
	}
	return out, nil
}

// ============== 实体 diff 自动迁移 ==============

// DiffResult diff 结果
type DiffResult struct {
	Table        string
	AddColumns   []ColumnDef
	DropColumns  []ColumnDef
	ModifyColumn []ColumnDiff
}

// ColumnDiff
type ColumnDiff struct {
	From ColumnDef
	To   ColumnDef
}

// ColumnDef 列定义
type ColumnDef struct {
	Name     string
	Type     string
	Nullable bool
	Default  string
	Length   int
	Comment  string
}

// DiffFromEntity 对比实体 vs 实际 DB schema, 生成迁移 SQL
//
// 业务侧可手动 Review diff 再应用:
//
//   diffs := m.DiffFromEntity(&User{})
//   for _, d := range diffs {
//       for _, sql := range d.ToSQL() {
//           fmt.Println(sql)
//       }
//   }
func (m *MigrationManager) DiffFromEntity(entity interface{}) ([]DiffResult, error) {
	t := reflect.TypeOf(entity)
	if t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	tableName := strings.ToLower(t.Name()) + "s"

	// 1. 读取 DB 中已有表结构
	dbCols, err := m.describeTable(tableName)
	if err != nil {
		return nil, err
	}

	// 2. 读取 entity 字段定义
	entityCols := describeStruct(t)

	// 3. diff
	result := DiffResult{Table: tableName}
	for _, ec := range entityCols {
		if _, ok := dbCols[ec.Name]; !ok {
			result.AddColumns = append(result.AddColumns, ec)
		}
	}
	for name := range dbCols {
		if _, ok := entityCols[name]; !ok {
			result.DropColumns = append(result.DropColumns, dbCols[name])
		}
	}
	for name, ec := range entityCols {
		if dc, ok := dbCols[name]; ok && ec.Type != dc.Type {
			result.ModifyColumn = append(result.ModifyColumn, ColumnDiff{From: dc, To: ec})
		}
	}

	if len(result.AddColumns) == 0 && len(result.DropColumns) == 0 && len(result.ModifyColumn) == 0 {
		return nil, nil
	}
	return []DiffResult{result}, nil
}

// ToSQL 转 SQL
func (d DiffResult) ToSQL(dialect string) []string {
	var sqls []string
	for _, c := range d.AddColumns {
		nullable := "NOT NULL"
		if c.Nullable {
			nullable = "NULL"
		}
		def := ""
		if c.Default != "" {
			def = " DEFAULT " + c.Default
		}
		sqls = append(sqls, fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s %s%s",
			d.Table, c.Name, c.Type, nullable, def))
	}
	for _, c := range d.DropColumns {
		sqls = append(sqls, fmt.Sprintf("ALTER TABLE %s DROP COLUMN %s", d.Table, c.Name))
	}
	for _, c := range d.ModifyColumn {
		sqls = append(sqls, fmt.Sprintf("ALTER TABLE %s MODIFY COLUMN %s %s", d.Table, c.To.Name, c.To.Type))
	}
	return sqls
}

func (m *MigrationManager) describeTable(table string) (map[string]ColumnDef, error) {
	// 简化: 不依赖具体 dialect, 业务侧可注入自定义
	// 这里用 INFORMATION_SCHEMA (MySQL/PG 通用)
	rows, err := m.db.Statement.ConnPool.QueryContext(context.Background(),
		`SELECT COLUMN_NAME, DATA_TYPE, IS_NULLABLE, COLUMN_DEFAULT, CHARACTER_MAXIMUM_LENGTH
		 FROM INFORMATION_SCHEMA.COLUMNS
		 WHERE TABLE_NAME = ?`, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]ColumnDef)
	for rows.Next() {
		var c ColumnDef
		var nullable, def *string
		var length *int
		if err := rows.Scan(&c.Name, &c.Type, &nullable, &def, &length); err != nil {
			return nil, err
		}
		if nullable != nil {
			c.Nullable = *nullable == "YES"
		}
		if def != nil {
			c.Default = *def
		}
		if length != nil {
			c.Length = *length
		}
		out[c.Name] = c
	}
	return out, nil
}

func describeStruct(t reflect.Type) map[string]ColumnDef {
	out := make(map[string]ColumnDef)
	if t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return out
	}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		tag := f.Tag.Get("gbatis")
		col := strings.Split(tag, ";")[0]
		if !strings.HasPrefix(col, "column:") {
			continue
		}
		name := strings.TrimPrefix(col, "column:")
		nullable := !strings.Contains(tag, "not null") && f.Type.Kind() != reflect.Ptr
		out[name] = ColumnDef{
			Name:     name,
			Type:     goTypeToDB(f.Type),
			Nullable: nullable,
		}
	}
	return out
}

func goTypeToDB(t reflect.Type) string {
	switch t.Kind() {
	case reflect.Int, reflect.Int32, reflect.Int64:
		return "BIGINT"
	case reflect.String:
		if t == reflect.TypeOf("") {
			return "VARCHAR(255)"
		}
		return "TEXT"
	case reflect.Bool:
		return "BOOLEAN"
	case reflect.Float32, reflect.Float64:
		return "DOUBLE"
	}
	return "TEXT"
}

// ============== 错误 ==============

var ErrMigrationNotFound = errors.New("gbatis: migration not found")