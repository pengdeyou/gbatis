package clickhouse_test

import (
	"log"
	"math/rand"
	"os"
	"time"

	"gitee.com/gbatis/gbatis"
	"gitee.com/gbatis/gbatis/driver/clickhouse"
)

var DB *gbatis.DB

const dbDSN = "clickhouse://gbatis:gbatis@127.0.0.1:9942/gbatis?dial_timeout=10s&read_timeout=20s"

func init() {
	var (
		err error
	)

	if DB, err = gbatis.Open(clickhouse.Open(dbDSN), &gbatis.Config{}); err != nil {
		log.Printf("failed to connect database, got error %v", err)
		os.Exit(1)
	}

	RunMigrations()

	if os.Getenv("DEBUG") == "true" {
		DB = DB.Debug()
	}
}

func RunMigrations() {
	allModels := []interface{}{&User{}}
	rand.Seed(time.Now().UnixNano())
	rand.Shuffle(len(allModels), func(i, j int) { allModels[i], allModels[j] = allModels[j], allModels[i] })

	if err := DB.Migrator().DropTable(allModels...); err != nil {
		log.Printf("Failed to drop table, got error %v\n", err)
		os.Exit(1)
	}

	if err := DB.AutoMigrate(allModels...); err != nil {
		log.Printf("Failed to auto migrate, but got error %v\n", err)
		os.Exit(1)
	}

	for _, m := range allModels {
		if !DB.Migrator().HasTable(m) {
			log.Printf("Failed to create table for %#v\n", m)
			os.Exit(1)
		}
	}
}
