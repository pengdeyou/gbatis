package datatypes_test

import (
	"log"
	"os"
	"path/filepath"

	"gitee.com/gobatis/gobatis"
	"gitee.com/gobatis/gobatis/driver/mysql"
	"gitee.com/gobatis/gobatis/driver/postgres"
	"gitee.com/gobatis/gobatis/driver/sqlite"
	"gitee.com/gobatis/gobatis/driver/sqlserver"
	"gitee.com/gobatis/gobatis/logger"
)

var DB *gobatis.DB

func init() {
	var err error
	if DB, err = OpenTestConnection(); err != nil {
		log.Printf("failed to connect database, got error %v\n", err)
		os.Exit(1)
	}
}

func OpenTestConnection() (db *gobatis.DB, err error) {
	dbDSN := os.Getenv("GOBATIS_DSN")
	dialect := os.Getenv("GOBATIS_DIALECT")
	switch dialect {
	case "mysql":
		log.Println("testing mysql...")
		if dbDSN == "" {
			dbDSN = "gobatis:gobatis@tcp(localhost:9910)/gobatis?charset=utf8&parseTime=True&loc=UTC"
		}
		db, err = gobatis.Open(mysql.Open(dbDSN), &gobatis.Config{})
	case "postgres", "postgres_simple":
		log.Printf("testing %v...", dialect)
		if dbDSN == "" {
			dbDSN = "user=gobatis password=gobatis dbname=gobatis port=9920 sslmode=disable TimeZone=Asia/Shanghai"
		}
		if dialect == "postgres" {
			db, err = gobatis.Open(postgres.Open(dbDSN), &gobatis.Config{})
		} else {
			db, err = gobatis.Open(postgres.New(postgres.Config{DSN: dbDSN, PreferSimpleProtocol: true}), &gobatis.Config{})
		}
	case "sqlserver":
		// CREATE LOGIN gobatis WITH PASSWORD = 'LoremIpsum86';
		// CREATE DATABASE gobatis;
		// USE gobatis;
		// CREATE USER gobatis FROM LOGIN gobatis;
		// sp_changedbowner 'gobatis';
		log.Println("testing sqlserver...")
		if dbDSN == "" {
			dbDSN = "sqlserver://gobatis:LoremIpsum86@localhost:9930?database=gobatis"
		}
		db, err = gobatis.Open(sqlserver.Open(dbDSN), &gobatis.Config{})
	default:
		log.Println("testing sqlite3...")
		db, err = gobatis.Open(sqlite.Open(filepath.Join(os.TempDir(), "gobatis.db")), &gobatis.Config{})
	}

	if debug := os.Getenv("DEBUG"); debug == "true" {
		db.Logger = db.Logger.LogMode(logger.Info)
	} else if debug == "false" {
		db.Logger = db.Logger.LogMode(logger.Silent)
	}

	return
}

func SupportedDriver(dialectors ...string) bool {
	for _, dialect := range dialectors {
		if DB.Dialector.Name() == dialect {
			return true
		}
	}
	return false
}
