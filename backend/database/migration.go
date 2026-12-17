package database

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"log"

	"github.com/pressly/goose/v3"
	"gorm.io/gorm"
)

// ไฟล์ migration ทั้งหมดถูกฝังเข้าโปรแกรมตอน build (ไม่ต้องมีโฟลเดอร์นี้บนเครื่องที่รัน)
// goose จดว่ารันไฟล์ไหนไปแล้วในตาราง goose_db_version
//
//go:embed migrations/*.sql
var embedMigrations embed.FS

// MigrationsDir = โฟลเดอร์ไฟล์ migration ใน source (ใช้ตอนสร้างไฟล์ใหม่ด้วย cmd/migrate create)
const MigrationsDir = "database/migrations"

// newProvider สร้างตัวสั่ง goose จาก connection ของ gorm
func newProvider(db *gorm.DB) (*goose.Provider, error) {
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	fsys, err := fs.Sub(embedMigrations, "migrations")
	if err != nil {
		return nil, err
	}
	return goose.NewProvider(goose.DialectPostgres, sqlDB, fsys)
}

// MigrateUp รันทุกไฟล์ที่ยังไม่ได้รัน (รันแล้วข้าม รันซ้ำได้)
func MigrateUp(db *gorm.DB) error {
	p, err := newProvider(db)
	if err != nil {
		return err
	}
	results, err := p.Up(context.Background())
	if err != nil {
		return err
	}
	for _, r := range results {
		log.Printf("migrate up: %s (%s)", r.Source.Path, r.Duration)
	}
	version, err := p.GetDBVersion(context.Background())
	if err != nil {
		return err
	}
	log.Printf("migrate up: database at version %d", version)
	return nil
}

// MigrateDown ย้อนไฟล์ล่าสุดที่รันไปแล้ว 1 ไฟล์
func MigrateDown(db *gorm.DB) error {
	p, err := newProvider(db)
	if err != nil {
		return err
	}
	r, err := p.Down(context.Background())
	if err != nil {
		return err
	}
	log.Printf("migrate down: %s (%s)", r.Source.Path, r.Duration)
	return nil
}

// MigrateReset ย้อนทุกไฟล์จนเหลือ version 0 (ตารางหายหมด เหลือแค่ goose_db_version)
func MigrateReset(db *gorm.DB) error {
	p, err := newProvider(db)
	if err != nil {
		return err
	}
	results, err := p.DownTo(context.Background(), 0)
	if err != nil {
		return err
	}
	for _, r := range results {
		log.Printf("migrate reset: %s (%s)", r.Source.Path, r.Duration)
	}
	return nil
}

// MigrateStatus แสดงว่าไฟล์ไหนรันแล้ว/ยังไม่รัน
func MigrateStatus(db *gorm.DB) error {
	p, err := newProvider(db)
	if err != nil {
		return err
	}
	statuses, err := p.Status(context.Background())
	if err != nil {
		return err
	}
	for _, s := range statuses {
		state := "pending"
		if s.State == goose.StateApplied {
			state = "applied " + s.AppliedAt.Format("2006-01-02 15:04:05")
		}
		fmt.Printf("%-30s %s\n", s.Source.Path, state)
	}
	return nil
}

// ResetDatabase ล้างฐานข้อมูลแล้วสร้างใหม่ตามไฟล์ migration (ใช้กับ seed -reset)
// ใช้ goose ย้อนแทนการ DROP ตารางเอง goose_db_version จึงตรงกับตารางจริงเสมอ
func ResetDatabase(db *gorm.DB) error {
	if err := MigrateReset(db); err != nil {
		return err
	}
	return MigrateUp(db)
}
