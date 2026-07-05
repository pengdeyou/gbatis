// ==========================================
// gbatis OceanBase 驱动 (v1.0.30+)
// ==========================================
// OceanBase 数据库兼容 MySQL 5.7/8.0 协议
// 所以本驱动复用 github.com/go-sql-driver/mysql
//
// 用法:
//   db, _ := gbatis.Open(oceanbase.Open("user:pass@tcp(host:2881)/db"), &gbatis.Config{})
//
// 与 mysql 驱动的差异:
//   - 默认端口: 2881 (MySQL 是 3306)
//   - 驱动名: "oceanbase" (同时注册 "mysql" 别名)
//   - 字符集: 默认 utf8mb4
//   - 不支持 MySQL 8 的 SKIP LOCKED (需 OB 3.2+)

package oceanbase

import (
	"database/sql"

	gomysql "github.com/go-sql-driver/mysql"

	"gitee.com/gbatis/gbatis"
	gmysql "gitee.com/gbatis/gbatis/driver/mysql"
)

const (
	// DriverName OB 驱动名
	DriverName = "oceanbase"
	// AliasDriverName 兼容名 (老代码可能写 "mysql")
	AliasDriverName = "mysql"
)

// Config OceanBase 专用配置
type Config struct {
	DriverName                string
	DSN                       string
	DSNConfig                 *gomysql.Config
	Conn                      gbatis.ConnPool
	ServerVersion             string
	SkipInitializeWithVersion bool
}

// Open 简化的 DSN 打开方式
//
//	dsn 例: "user:pass@tcp(127.0.0.1:2881)/test?charset=utf8mb4"
func Open(dsn string) gbatis.Dialector {
	dsnConf, err := gomysql.ParseDSN(dsn)
	if err != nil {
		dsnConf = &gomysql.Config{}
	}
	if dsnConf.Params == nil {
		dsnConf.Params = map[string]string{}
	}
	if _, ok := dsnConf.Params["charset"]; !ok {
		dsnConf.Params["charset"] = "utf8mb4"
	}
	return New(Config{
		DriverName: DriverName,
		DSN:        dsn,
		DSNConfig:  dsnConf,
	})
}

// New 高级配置方式
func New(config Config) gbatis.Dialector {
	if config.DriverName == "" {
		config.DriverName = DriverName
	}
	if config.DSN != "" && config.DSNConfig == nil {
		dsnConf, _ := gomysql.ParseDSN(config.DSN)
		config.DSNConfig = dsnConf
	}
	if config.DSNConfig != nil && config.DSN == "" {
		config.DSN = config.DSNConfig.FormatDSN()
	}

	// 注册 driver (用 go-sql-driver/mysql 作为底层, 同一个 driver 实例可以多次注册不同名)
	registerDriver(DriverName)
	registerDriver(AliasDriverName)

	// 复用 gbatis mysql 包, 把 DriverName 替换为 "oceanbase"
	mysqlCfg := gmysql.Config{
		DriverName:                config.DriverName,
		DSN:                       config.DSN,
		DSNConfig:                 config.DSNConfig,
		Conn:                      config.Conn,
		ServerVersion:             config.ServerVersion,
		SkipInitializeWithVersion: config.SkipInitializeWithVersion,
	}
	return gmysql.New(mysqlCfg)
}

// registerDriver 注册驱动 (防重复注册 panic)
func registerDriver(name string) {
	defer func() { _ = recover() }()
	sql.Register(name, &gomysql.MySQLDriver{})
}

// Name Dialector 自识别
func Name() string {
	return DriverName
}