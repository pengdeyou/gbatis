// ==========================================
// gbatis VersionChain (v1.0.30+)
// ==========================================
// 完整版本链: 每次 UPDATE 存历史, 支持时点查询与自动清理
//
// 设计:
//   - 主表 + 历史表 (业务侧定义)
//   - 主表 tag: `gbatis:"column:..." versionChain:"historyTable=t_order_history"`
//   - UPDATE BeforeUpdate: 拷贝当前行 → history
//   - UPDATE AfterUpdate: 清旧历史 (按 retention)
//
// 用法:
//   type Order struct {
//       ID        int64     `gbatis:"primaryKey;column:id"`
//       Status    int       `gbatis:"column:status"`
//       Amount    float64   `gbatis:"column:amount"`
//       Version   int       `gbatis:"column:version"`
//       UpdatedAt time.Time `gbatis:"column:updated_at"`
//   }
//
//   type OrderHistory struct {
//       ID         int64     `gbatis:"primaryKey;column:id"`
//       OrderID    int64     `gbatis:"column:order_id"`
//       Snapshot   string    `gbatis:"column:snapshot"` // JSON
//       Version    int       `gbatis:"column:version"`
//       OperatorID int64     `gbatis:"column:operator_id"`
//       CreatedAt  time.Time `gbatis:"column:created_at"`
//   }
//
//   vc := gbatis.NewVersionChain("orders", "order_history",
//       gbatis.VersionChainConfig{
//           HistoryTable: "t_order_history",
//           PrimaryKey:   "order_id",
//           RetainDays:   90,
//       })
//   db.Use(vc)
//
//   // 时点查询
//   orderAt, _ := vc.AsOf(db, ctx, orderID, time.Date(2024, 3, 1, ...))

package gbatis

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"sync"
	"time"
)

// VersionChainConfig 版本链配置
type VersionChainConfig struct {
	HistoryTable  string // 历史表名
	PrimaryKey    string // 主表主键字段名 (用于 history 表关联)
	RetainDays    int    // 保留天数 (0 = 不清理)
	SnapshotField string // history 表中存快照的字段名 (默认 "snapshot")
	VersionField  string // 乐观锁版本字段名 (默认 "version")
	CleanupAt     string // 定时清理时间 (cron 表达式, 空=不自动)
}

// VersionChain 版本链 plugin
type VersionChain struct {
	cfg     VersionChainConfig
	mu      sync.RWMutex
	enabled bool
}

// NewVersionChain 创建版本链 plugin
func NewVersionChain(table string, cfg VersionChainConfig) *VersionChain {
	if cfg.SnapshotField == "" {
		cfg.SnapshotField = "snapshot"
	}
	if cfg.VersionField == "" {
		cfg.VersionField = "version"
	}
	if cfg.PrimaryKey == "" {
		cfg.PrimaryKey = "id"
	}
	return &VersionChain{cfg: cfg}
}

// Name 实现 Plugin
func (vc *VersionChain) Name() string {
	return "gbatis:version_chain"
}

// Initialize 注册回调
func (vc *VersionChain) Initialize(db *DB) error {
	// 在 UPDATE 之前快照当前行
	if err := db.Callback().Update().Before("gbatis:update").Register("gbatis:vc:update_before", vc.beforeUpdate); err != nil {
		return err
	}
	// 在 UPDATE 之后清理过期历史
	if err := db.Callback().Update().After("gbatis:update").Register("gbatis:vc:update_after", vc.afterUpdate); err != nil {
		return err
	}
	vc.enabled = true
	return nil
}

// Snapshot 当前行的快照
type Snapshot struct {
	Table     string                 `json:"table"`
	RowID     interface{}            `json:"row_id"`
	Data      map[string]interface{} `json:"data"`
	Version   int                    `json:"version"`
	UpdatedAt time.Time              `json:"updated_at"`
}

// beforeUpdate 在 UPDATE 前抓快照
func (vc *VersionChain) beforeUpdate(db *DB) {
	if db == nil || db.Statement == nil {
		return
	}
	if db.Statement.Schema == nil {
		return
	}

	// 取主键值
	rv := db.Statement.ReflectValue
	if rv.Kind() == reflect.Ptr {
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct {
		return
	}

	pkField := rv.FieldByName(db.Statement.Schema.PrioritizedPrimaryField.Name)
	if !pkField.IsValid() {
		return
	}
	pkVal := pkField.Interface()

	// 抓快照到 ctx
	snap := vc.captureSnapshot(db, rv)
	if snap == nil {
		return
	}

	if db.Statement.Context == nil {
		db.Statement.Context = context.Background()
	}
	db.Statement.Context = context.WithValue(db.Statement.Context, vcSnapshotKey{}, snap)
	db.Statement.Context = context.WithValue(db.Statement.Context, vcRowIDKey{}, pkVal)
}

func (vc *VersionChain) captureSnapshot(db *DB, rv reflect.Value) *Snapshot {
	schema := db.Statement.Schema
	if schema == nil {
		return nil
	}

	data := make(map[string]interface{})
	for _, field := range schema.Fields {
		f := rv.FieldByName(field.Name)
		if !f.IsValid() {
			continue
		}
		data[field.DBName] = f.Interface()
	}

	// 取 version
	version := 0
	if v := rv.FieldByName(vc.cfg.VersionField); v.IsValid() && v.Kind() == reflect.Int {
		version = int(v.Int())
	}

	return &Snapshot{
		Table:     schema.Table,
		Data:      data,
		Version:   version,
		UpdatedAt: time.Now(),
	}
}

// afterUpdate UPDATE 之后: 写入 history + 清理
func (vc *VersionChain) afterUpdate(db *DB) {
	if db == nil || db.Statement == nil || db.Statement.Context == nil {
		return
	}
	snapVal := db.Statement.Context.Value(vcSnapshotKey{})
	rowIDVal := db.Statement.Context.Value(vcRowIDKey{})
	snap, _ := snapVal.(*Snapshot)
	if snap == nil {
		return
	}

	// 1. 写 history
	snapJSON, _ := json.Marshal(snap.Data)
	vc.insertHistory(db, rowIDVal, snap.Version+1, string(snapJSON))

	// 2. 清理过期
	if vc.cfg.RetainDays > 0 {
		vc.cleanupOld(db, rowIDVal)
	}
}

// insertHistory 写入历史表 (走原生 SQL, 避免 ORM 嵌套)
func (vc *VersionChain) insertHistory(db *DB, rowID interface{}, version int, snapshot string) {
	sql := fmt.Sprintf(
		`INSERT INTO %s (%s, %s, %s, version, created_at) VALUES (?, ?, ?, ?, ?)`,
		vc.cfg.HistoryTable,
		vc.cfg.PrimaryKey,
		vc.cfg.SnapshotField,
		"operator_id",
	)
	db.Statement.ConnPool.ExecContext(
		context.Background(), sql,
		rowID, snapshot, 0, version, time.Now(),
	)
}

// cleanupOld 清理过期历史
func (vc *VersionChain) cleanupOld(db *DB, rowID interface{}) {
	if vc.cfg.RetainDays <= 0 {
		return
	}
	deadline := time.Now().AddDate(0, 0, -vc.cfg.RetainDays)
	sql := fmt.Sprintf(
		`DELETE FROM %s WHERE %s = ? AND created_at < ?`,
		vc.cfg.HistoryTable, vc.cfg.PrimaryKey,
	)
	db.Statement.ConnPool.ExecContext(context.Background(), sql, rowID, deadline)
}

// AsOf 时点查询: 返回某时刻的行快照
//
// 用法:
//   histOrder, err := vc.AsOf(db, ctx, orderID, time.Date(2024, 3, 1, ...))
func (vc *VersionChain) AsOf(db *DB, ctx context.Context, rowID interface{}, at time.Time) (map[string]interface{}, error) {
	sql := fmt.Sprintf(
		`SELECT %s, version FROM %s WHERE %s = ? AND created_at <= ? ORDER BY version DESC LIMIT 1`,
		vc.cfg.SnapshotField, vc.cfg.HistoryTable, vc.cfg.PrimaryKey,
	)
	row := db.Statement.ConnPool.QueryRowContext(ctx, sql, rowID, at)

	var snapJSON string
	var ver int
	if err := row.Scan(&snapJSON, &ver); err != nil {
		return nil, err
	}

	data := make(map[string]interface{})
	if err := json.Unmarshal([]byte(snapJSON), &data); err != nil {
		return nil, err
	}
	return data, nil
}

// History 返回所有历史版本
func (vc *VersionChain) History(db *DB, ctx context.Context, rowID interface{}) ([]Snapshot, error) {
	sql := fmt.Sprintf(
		`SELECT %s, version, created_at FROM %s WHERE %s = ? ORDER BY version DESC`,
		vc.cfg.SnapshotField, vc.cfg.HistoryTable, vc.cfg.PrimaryKey,
	)
	rows, err := db.Statement.ConnPool.QueryContext(ctx, sql, rowID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var snapshots []Snapshot
	for rows.Next() {
		var snapJSON string
		var ver int
		var ts time.Time
		if err := rows.Scan(&snapJSON, &ver, &ts); err != nil {
			return nil, err
		}
		var data map[string]interface{}
		_ = json.Unmarshal([]byte(snapJSON), &data)
		snapshots = append(snapshots, Snapshot{
			Table:     vc.cfg.HistoryTable,
			RowID:     rowID,
			Data:      data,
			Version:   ver,
			UpdatedAt: ts,
		})
	}
	return snapshots, nil
}

// ============== ctx keys ==============

type vcSnapshotKey struct{}
type vcRowIDKey struct{}