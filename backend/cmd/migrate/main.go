// cmd/migrate สั่ง goose: up | down | status | create <ชื่อ>
// ใช้ผ่าน make migrate-up / migrate-down / migrate-status / migrate-new name=...
package main

import (
	"fmt"
	"log"
	"os"

	"backend/config"
	"backend/database"

	"github.com/pressly/goose/v3"
)

const usage = "usage: go run ./cmd/migrate up | down | status | create <name>"

func main() {
	log.SetPrefix("[migrate] ")
	log.SetFlags(log.Ldate | log.Ltime)

	if len(os.Args) < 2 {
		log.Fatal(usage)
	}

	// create ไม่ต้องต่อฐานข้อมูล แค่สร้างไฟล์ใหม่เลขถัดไป (00002_xxx.sql) ใน database/migrations
	if os.Args[1] == "create" {
		if len(os.Args) != 3 {
			log.Fatal("usage: go run ./cmd/migrate create <name>")
		}
		goose.SetSequential(true)
		if err := goose.Create(nil, database.MigrationsDir, os.Args[2], "sql"); err != nil {
			log.Fatalf("create failed: %v", err)
		}
		return
	}

	cfg, err := config.LoadConfig()
	if err != nil {
		log.Fatalf("Failed to load config: %v", err)
	}
	db, err := database.Connect(cfg.GetDatabaseDSN())
	if err != nil {
		log.Fatalf("Failed to connect database: %v", err)
	}
	defer database.Close(db)

	switch os.Args[1] {
	case "up":
		err = database.MigrateUp(db)
	case "down":
		err = database.MigrateDown(db)
	case "status":
		err = database.MigrateStatus(db)
	default:
		err = fmt.Errorf("unknown command %q\n%s", os.Args[1], usage)
	}
	if err != nil {
		log.Fatalf("%s failed: %v", os.Args[1], err)
	}
}
