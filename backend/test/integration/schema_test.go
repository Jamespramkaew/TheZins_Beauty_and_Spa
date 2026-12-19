//go:build integration

package integration

import (
	"testing"

	"backend/internal/models"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// struct ใน internal/models ต้องตรงกับตารางที่ไฟล์ migration สร้าง
// เพิ่ม field ใน struct แต่ลืมเขียนไฟล์ migration → เทสต์นี้พัง และบอกชื่อ ตาราง.คอลัมน์ ที่ขาด
func TestSchemaMatchesModels(t *testing.T) {
	for _, model := range models.All() {
		stmt := &gorm.Statement{DB: db}
		require.NoError(t, stmt.Parse(model))
		table := stmt.Schema.Table

		if !db.Migrator().HasTable(model) {
			t.Errorf("ไม่มีตาราง %s ใน DB: ลืมสร้างไฟล์ migration?", table)
			continue
		}
		for _, f := range stmt.Schema.Fields {
			if f.DBName == "" || f.IgnoreMigration {
				continue // ข้าม field ที่เป็น relation หรือ gorm:"-"
			}
			if !db.Migrator().HasColumn(model, f.DBName) {
				t.Errorf("%s.%s มีใน struct แต่ไม่มีใน DB: ลืมสร้างไฟล์ migration?", table, f.DBName)
			}
		}
	}
}
