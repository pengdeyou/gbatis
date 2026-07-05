// ==========================================
// gbatis GaussDB 驱动 (v1.0.30+)
// ==========================================
// GaussDB (openGauss / 华为 GaussDB) 兼容 PostgreSQL 协议
// 所以本驱动复用 gbatis postgres driver
//
// 用法:
//   db, _ := gbatis.Open(gaussdb.Open("host=127.0.0.1 port=5432 user=test password=*** dbname=test sslmode=disable"), &gbatis.Config{})
//
// 与 postgres 驱动的差异:
//   - 默认端口: 5432 (GaussDB 集中式) / 40000 (分布式)
//   - 支持 psql 客户端
//   - 部分 PostgreSQL 扩展函数未实现
//   - SERIAL 序列语法略不同 (用 BIGSERIAL/INT GENERATED ALWAYS AS IDENTITY)

package gaussdb

import (
	"database/sql"
	"fmt"

	"github.com/jackc/pgx/v5/stdlib"

	"gitee.com/gbatis/gbatis"
	gpostgres "gitee.com/gbatis/gbatis/driver/postgres"
)

const (
	// DriverName GaussDB 驱动名
	DriverName = "gaussdb"
	// AliasDriverName 兼容名
	AliasDriverName = "postgres"
)

// Config GaussDB 专用配置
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
//	dsn 例: "host=127.0.0.1 port=5432 user=root password=*** dbname=postgres sslmode=disable"
func Open(dsn string) gbatis.Dialector {
	return New(Config{DriverName: DriverName, DSN: dsn})
}

// New 高级配置
func New(config Config) gbatis.Dialector {
	if config.DriverName == "" {
		config.DriverName = DriverName
	}

	// 注册 pgx driver (用 GaussDB 名)
	registerDriver(DriverName)
	registerDriver(AliasDriverName)

	// 复用 gbatis postgres 包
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
//
// pgx stdlib 包提供 GetDefaultDriver 返回 pgx 默认 driver 实例。
// 用 sql.Register 注册为不同名 (gaussdb / kingbase) 即可兼容不同国产数据库。
//
// 注意: pgx 默认在 init() 中已经注册 "pgx" 名,
// 这里额外注册是为了让用户 DSN 可以写 "gaussdb" 而不写 "pgx"。
func registerDriver(name string) {
	defer func() { _ = recover() }()
	sql.Register(name, stdlib.GetDefaultDriver())
}

// SanityCheck 启动时验证 DSN 格式
func SanityCheck(dsn string) error {
	if dsn == "" {
		return fmt.Errorf("gaussdb: DSN empty")
	}
	if !contains(dsn, "host=") {
		return fmt.Errorf("gaussdb: DSN 缺 host=: %q", dsn)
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