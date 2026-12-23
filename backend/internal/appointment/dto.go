package appointment

import "time"

// ListAppointmentsQuery query ของ GET /api/appointments
type ListAppointmentsQuery struct {
	Date     string // ?date=YYYY-MM-DD วันตามเวลาไทย · ว่าง = วันนี้
	BranchID string // ?branch_id= admin เท่านั้น · ว่าง = ทุกสาขา · บัญชีสาขาถูกบังคับเป็นสาขาตัวเอง
}

// DayAppointments ผลของ GET /api/appointments: คิวของวันเดียว
type DayAppointments struct {
	Date         string                `json:"date"` // YYYY-MM-DD วันที่ใช้ค้นจริง (กรณีไม่ส่ง date = วันนี้)
	Appointments []AppointmentResponse `json:"appointments"`
}

// AppointmentResponse คิว 1 คิว · เวลาเป็นเวลาไทย (+07:00)
// คืนทุกสถานะ (booked / done / cancelled / no-show) หน้าเว็บเลือกเองว่าจะแสดงอะไร
type AppointmentResponse struct {
	ID        string       `json:"id"`
	StartAt   time.Time    `json:"start_at"`
	EndAt     time.Time    `json:"end_at"`
	Status    string       `json:"status"`
	Note      string       `json:"note"`
	Room      RoomInfo     `json:"room"`
	Customer  CustomerInfo `json:"customer"`
	Staff     []StaffInfo  `json:"staff"` // เรียงตามชื่อ · ไม่มีพนักงาน = []
	CreatedAt time.Time    `json:"created_at"`
}

// RoomInfo ห้องของคิว พร้อมสาขา (admin ดูทุกสาขาพร้อมกันได้ จึงต้องรู้ว่าคิวอยู่สาขาไหน)
type RoomInfo struct {
	ID       string     `json:"id"`
	RoomName string     `json:"room_name"`
	IsActive bool       `json:"is_active"`
	Branch   BranchInfo `json:"branch"`
}

type BranchInfo struct {
	ID   string `json:"id"`
	Code string `json:"code"`
	Name string `json:"name"`
}

type CustomerInfo struct {
	ID       string `json:"id"`
	HnNo     string `json:"hn_no"`
	Fname    string `json:"fname"`
	Lname    string `json:"lname"`
	Nickname string `json:"nickname"`
	Tel      string `json:"tel"`
}

type StaffInfo struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Role     string `json:"role"`
	IsActive bool   `json:"is_active"`
}

// CreateAppointmentRequest body ของ POST /api/appointments (บัญชีสาขาเท่านั้น · สาขามาจากผู้ใช้ ไม่ได้มาจาก body)
// เวลาเป็นข้อความ RFC 3339 ที่มีโซนเวลา เช่น "2026-12-24T10:00:00+07:00" (ตรวจเองใน service ให้ error อ่านง่าย)
// คิวใหม่เป็น booked เสมอ
type CreateAppointmentRequest struct {
	CustomerID string   `json:"customer_id"`
	RoomID     string   `json:"room_id"`
	StartAt    string   `json:"start_at"`
	EndAt      string   `json:"end_at"`
	StaffIDs   []string `json:"staff_ids"` // ไม่บังคับ · ไม่ซ้ำ · พนักงานที่ทำงานอยู่ของสาขานี้
	Note       string   `json:"note"`      // ไม่บังคับ
}

// UpdateAppointmentRequest body ของ PATCH /api/appointments/:id (บัญชีสาขา · เฉพาะคิวที่ยัง booked)
// ไม่ส่ง (หรือส่ง null) = ไม่แก้ช่องนั้น · รูปแบบของแต่ละช่องเหมือนตอนจอง
type UpdateAppointmentRequest struct {
	CustomerID *string   `json:"customer_id"`
	RoomID     *string   `json:"room_id"`
	StartAt    *string   `json:"start_at"` // ส่งคู่กับ end_at เสมอ
	EndAt      *string   `json:"end_at"`
	StaffIDs   *[]string `json:"staff_ids"` // รายชื่อใหม่ทั้งชุด · [] = เอาพนักงานออกหมด
	Note       *string   `json:"note"`      // "" = ลบหมายเหตุ
}

// UpdateStatusRequest body ของ PATCH /api/appointments/:id/status
type UpdateStatusRequest struct {
	Status string `json:"status"` // done | cancelled | no-show
}
