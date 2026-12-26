package database

import (
	"fmt"
	"time"

	"backend/internal/models"

	"gorm.io/gorm"
)

// seedCustomer = ลูกค้าตัวอย่าง 1 คน · hn_no ขึ้นต้น DEMO- กันชนกับเลข HN จริงของร้าน
type seedCustomer struct {
	hn, fname, lname, nickname, tel string
}

var seedCustomers = []seedCustomer{
	{"DEMO-001", "กมลา", "ศรีสุข", "มล", "0810000001"},
	{"DEMO-002", "ปิยะดา", "วงศ์ใหญ่", "ปิ่น", "0810000002"},
	{"DEMO-003", "ธนพร", "มีสุข", "แพร", "0810000003"},
	{"DEMO-004", "ศิริพร", "แก้วใส", "ศิริ", "0810000004"},
	{"DEMO-005", "อนันต์", "ทองดี", "นันท์", "0810000005"},
	{"DEMO-006", "ชลธิชา", "บุญมา", "ชล", "0810000006"},
}

// SeedCustomers สร้างลูกค้าตัวอย่าง รันซ้ำได้ (มี hn_no นี้อยู่แล้วจะข้าม)
func SeedCustomers(db *gorm.DB) error {
	for _, c := range seedCustomers {
		row := models.Customer{HnNo: c.hn, Fname: c.fname, Lname: c.lname, Nickname: c.nickname, Tel: c.tel, Tier: "general"}
		if err := db.Where(models.Customer{HnNo: c.hn}).FirstOrCreate(&row).Error; err != nil {
			return err
		}
	}
	return nil
}

// seedAppointment = คิวตัวอย่าง 1 คิว · เวลานับจากเที่ยงคืนเวลาไทยของ "วันนี้" (วันที่รัน seed)
type seedAppointment struct {
	branch, room string        // รหัสสาขา + ชื่อห้อง (ต้องมีใน seedRooms)
	customer     string        // hn_no (ต้องมีใน seedCustomers)
	day          int           // 0 = วันนี้ · 1 = พรุ่งนี้
	start, dur   time.Duration // เวลาเริ่ม (นับจากเที่ยงคืน) และความยาวคิว
	status       string
	staff        []string // ชื่อพนักงานของสาขานั้น (ต้องมีใน seedEmployees)
	note         string
}

const seedHour, seedMin = time.Hour, time.Minute

// คิวของวันนี้ครบทุกสถานะ ไว้ดูตารางคิวรายวัน · ทุกคิวอยู่ในเวลาทำการของร้าน 10:00–20:00 (ทุกวัน)
// S1 ห้อง 1 คิวต่อกันพอดี 10:00–11:00 / 11:00–12:30 · ห้อง 2 คิวเวลาซ้อนกับห้อง 1 แต่คนละห้อง (ได้)
// ห้อง 2 13:00 ยกเลิกแล้ว (ห้องว่าง จองช่วงนั้นได้) · ห้อง 3 10:00 มาแล้ว / 15:00 ไม่มา
// สาขาอื่นมีคิวด้วย ไว้ดูว่าบัญชีสาขาเห็นแค่ของตัวเอง · พรุ่งนี้มี 1 คิว ไว้ลองเปลี่ยนวัน
var seedAppointments = []seedAppointment{
	{"S1", "ห้อง 1", "DEMO-001", 0, 10 * seedHour, 1 * seedHour, "booked", []string{"วิภา สุขสันต์"}, ""},
	{"S1", "ห้อง 1", "DEMO-002", 0, 11 * seedHour, 90 * seedMin, "booked", []string{"วิภา สุขสันต์", "นภา รักงาน"}, "ลูกค้าแพ้น้ำหอม"},
	{"S1", "ห้อง 2", "DEMO-003", 0, 10*seedHour + 30*seedMin, 1 * seedHour, "booked", []string{"สมศรี ใจดี"}, ""},
	{"S1", "ห้อง 2", "DEMO-004", 0, 13 * seedHour, 1 * seedHour, "cancelled", []string{"นภา รักงาน"}, "ลูกค้าโทรมายกเลิก"},
	{"S1", "ห้อง 3", "DEMO-005", 0, 10 * seedHour, 1 * seedHour, "done", []string{"วิภา สุขสันต์"}, ""},
	{"S1", "ห้อง 3", "DEMO-006", 0, 15 * seedHour, 1 * seedHour, "no-show", nil, ""},
	{"S1", "ห้อง 1", "DEMO-003", 1, 14 * seedHour, 1 * seedHour, "booked", []string{"วิภา สุขสันต์"}, ""},
	{"S2", "ห้อง 1", "DEMO-004", 0, 13 * seedHour, 1 * seedHour, "booked", []string{"จินตนา แสนสุข"}, ""},
	{"S3", "ห้อง 1", "DEMO-005", 0, 16 * seedHour, 1 * seedHour, "booked", []string{"มาลี งามตา"}, ""},
}

// SeedAppointments สร้างคิวตัวอย่างของวันนี้และพรุ่งนี้ (เวลาไทย) ต้องรันหลัง SeedRooms, SeedEmployees, SeedCustomers
// รันซ้ำได้: ข้ามคิวที่ห้องนั้นมีคิวเริ่มเวลาเดียวกันอยู่แล้ว
// และข้ามถ้าห้องนั้นมีคิวจองไว้/มาแล้วเวลาทับอยู่ (เช่นคิวที่ลองจองเอง) ไม่ให้ชนกฎกันจองทับจน seed ล้ม
// รันวันอื่น = ได้คิวชุดใหม่ของวันนั้นเพิ่ม (ชุดเดิมยังอยู่)
func SeedAppointments(db *gorm.DB) error {
	branchByCode, err := loadBranchesByCode(db)
	if err != nil {
		return err
	}
	bangkok := time.FixedZone("Asia/Bangkok", 7*60*60)
	y, mo, d := time.Now().In(bangkok).Date()
	today := time.Date(y, mo, d, 0, 0, 0, 0, bangkok)

	return db.Transaction(func(tx *gorm.DB) error {
		for _, s := range seedAppointments {
			branch, ok := branchByCode[s.branch]
			if !ok {
				return fmt.Errorf("seed appointment: branch %q not found", s.branch)
			}
			var room models.Room
			if err := tx.Where("branch_id = ? AND room_name = ?", branch.ID, s.room).First(&room).Error; err != nil {
				return fmt.Errorf("seed appointment: room %s %q: %w", s.branch, s.room, err)
			}
			var customer models.Customer
			if err := tx.Where("hn_no = ?", s.customer).First(&customer).Error; err != nil {
				return fmt.Errorf("seed appointment: customer %q: %w", s.customer, err)
			}

			start := today.AddDate(0, 0, s.day).Add(s.start)
			end := start.Add(s.dur)

			var clash int64
			q := tx.Model(&models.Appointment{}).Where("room_id = ? AND start_at = ?", room.ID, start)
			if s.status == "booked" || s.status == "done" {
				q = tx.Model(&models.Appointment{}).Where(
					"room_id = ? AND (start_at = ? OR (status IN ('booked','done') AND start_at < ? AND end_at > ?))",
					room.ID, start, end, start)
			}
			if err := q.Count(&clash).Error; err != nil {
				return err
			}
			if clash > 0 {
				continue
			}

			a := models.Appointment{RoomID: room.ID, CustomerID: customer.ID, StartAt: start, EndAt: end, Status: s.status, Note: s.note}
			if err := tx.Create(&a).Error; err != nil {
				return err
			}
			for _, name := range s.staff {
				var emp models.Employee
				if err := tx.Where("branch_id = ? AND name = ?", branch.ID, name).First(&emp).Error; err != nil {
					return fmt.Errorf("seed appointment: employee %s %q: %w", s.branch, name, err)
				}
				if err := tx.Create(&models.AppointmentStaff{AppointmentID: a.ID, EmployeeID: emp.ID}).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}
