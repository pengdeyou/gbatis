package datatypes_test

import (
	"log"
	"os"
	"path/filepath"

	"gitee.com/gbatis/gbatis"
	"gitee.com/gbatis/gbatis/driver/mysql"
	"gitee.com/gbatis/gbatis/driver/postgres"
	"gitee.com/gbatis/gbatis/driver/sqlite"
	"gitee.com/gbatis/gbatis/driver/sqlserver"
	"gitee.com/gbatis/gbatis/logger"
)

var DB *gbatis.DB

func init() {
	var err error
	if DB, err = OpenTestConnection(); err != nil {
		log.Printf("failed to connect database, got error %v\n", err)
		os.Exit(1)
	}
}

func OpenTestConnection() (db *gbatis.DB, err error) {
	dbDSN := os.Getenv("GOBATIS_DSN")
	dialect := os.Getenv("GOBATIS_DIALECT")
	switch dialect {
	case "mysql":
		log.Println("testing mysql...")
		if dbDSN == "" {
			dbDSN = "gbatis:gbatis@tcp(localhost:9910)/gbatis?charset=utf8&parseTime=True&loc=UTC"
		}
		db, err = gbatis.Open(mysql.Open(dbDSN), &gbatis.Config{})
	case "postgres", "postgres_simple":
		log.Printf("testing %v...", dialect)
		if dbDSN == "" {
			dbDSN = "user=gbatis password=gbatis dbname=gbatis port=9920 sslmode=disable TimeZone=Asia/Shanghai"
		}
		if dialect == "postgres" {
			db, err = gbatis.Open(postgres.Open(dbDSN), &gbatis.Config{})
		} else {
			db, err = gbatis.Open(postgres.New(postgres.Config{DSN: dbDSN, PreferSimpleProtocol: true}), &gbatis.Config{})
		}
	case "sqlserver":
		// CREATE LOGIN gbatis WITH PASSWORD = 'LoremIpsum86';
		// CREATE DATABASE gbatis;
		// USE gbatis;
		// CREATE USER gbatis FROM LOGIN gbatis;
		// sp_changedbowner 'gbatis';
		log.Println("testing sqlserver...")
		if dbDSN == "" {
			dbDSN = "sqlserver://gbatis:LoremIpsum86@localhost:9930?database=gbatis"
		}
		db, err = gbatis.Open(sqlserver.Open(dbDSN), &gbatis.Config{})
	default:
		log.Println("testing sqlite3...")
		db, err = gbatis.Open(sqlite.Open(filepath.Join(os.TempDir(), "gbatis.db")), &gbatis.Config{})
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
