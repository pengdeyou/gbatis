// ==========================================
// gbatis Kingbase 驱动 (v1.0.30+)
// ==========================================
// 人大金仓数据库 (KingbaseES) 兼容 PostgreSQL 协议
// 所以本驱动复用 gbatis postgres driver
//
// 用法:
//   db, _ := gbatis.Open(kingbase.Open("host=127.0.0.1 port=54321 user=SYSTEM password=*** dbname=TEST sslmode=disable"), &gbatis.Config{})
//
// 与 postgres 驱动的差异:
//   - 默认端口: 54321
//   - 默认用户: SYSTEM (超级用户)
//   - 字符集: 默认 UTF-8
//   - 兼容 PL/pgSQL, 但有自研扩展

package kingbase

import (
	"database/sql"
	"fmt"

	"github.com/jackc/pgx/v5/stdlib"

	"gitee.com/gbatis/gbatis"
	gpostgres "gitee.com/gbatis/gbatis/driver/postgres"
)

const (
	// DriverName Kingbase 驱动名
	DriverName = "kingbase"
	// AliasDriverName 兼容名
	AliasDriverName = "postgres"
)

// Config Kingbase 专用配置
type Config struct {
	DriverName           string
	DSN                  string
	Conn                 gbatis.ConnPool
	PreferSimpleProtocol bool
	WithoutReturning     bool
	WithoutQuotingCheck  bool
}

// Open 简化 DSN 打开方式
//
//	dsn 例: "host=127.0.0.1 port=54321 user=SYSTEM password=*** dbname=TEST sslmode=disable"
func Open(dsn string) gbatis.Dialector {
	return New(Config{DriverName: DriverName, DSN: dsn})
}

// New 高级配置
func New(config Config) gbatis.Dialector {
	if config.DriverName == "" {
		config.DriverName = DriverName
	}

	registerDriver(DriverName)
	registerDriver(AliasDriverName)

	pgCfg := gpostgres.Config{
		DriverName:           config.DriverName,
		DSN:                  config.DSN,
		Conn:                 config.Conn,
		PreferSimpleProtocol: config.PreferSimpleProtocol,
		WithoutReturning:     config.WithoutReturning,
		WithoutQuotingCheck:  config.WithoutQuotingCheck,
	}
	return gpostgres.New(pgCfg)
}

// registerDriver 注册 pgx 驱动的 database/sql 适配
func registerDriver(name string) {
	defer func() { _ = recover() }()
	sql.Register(name, stdlib.GetDefaultDriver())
}

// SanityCheck 启动时验证 DSN 格式
func SanityCheck(dsn string) error {
	if dsn == "" {
		return fmt.Errorf("kingbase: DSN empty")
	}
	if !contains(dsn, "host=") {
		return fmt.Errorf("kingbase: DSN 缺 host=: %q", dsn)
	}
	return nil
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}