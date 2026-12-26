package serviceusage

import (
	"time"

	"github.com/shopspring/decimal"
)

// เหตุผลที่คอร์สใช้ไม่ได้ (เช็กตามลำดับนี้ เจออันแรกก็หยุด)
const (
	ReasonExpired = "expired"
	ReasonUsedUp  = "used_up"
	ReasonUnpaid  = "unpaid"
	// บิลถูกอัพเป็นวงเงินแล้ว (#61) → หยุดใช้ ดูบิลใหม่ที่ upgraded_to_order_id · เช็กก่อนข้ออื่น
	ReasonUpgraded = "upgraded"
)

// CustomerCourse = คอร์ส 1 บรรทัดในบิลของลูกค้า พร้อมสถานะที่คำนวณสด
type CustomerCourse struct {
	OrderItemID       string          `json:"order_item_id"`
	OrderID           string          `json:"order_id"`
	OrderNo           string          `json:"order_no"`
	OrderBranchID     string          `json:"order_branch_id"`
	OrderDate         time.Time       `json:"order_date"`
	CourseID          *string         `json:"course_id"`
	CourseName        string          `json:"course_name"`
	TotalSession      int             `json:"total_session"`
	Used              int             `json:"used"`
	Remaining         int             `json:"remaining"`
	ExpiresAt         *time.Time      `json:"expires_at"` // null = ไม่มีวันหมดอายุ
	Expired           bool            `json:"expired"`
	Outstanding       decimal.Decimal `json:"outstanding"`          // ยอดค้างของทั้งบิล
	UpgradedToOrderID *string         `json:"upgraded_to_order_id"` // บิลวงเงินที่อัพไป (null = ยังไม่อัพ)
	Usable            bool            `json:"usable"`
	Reason            string          `json:"reason"` // "" เมื่อ usable
}

// UsageStaff = พนักงานที่ทำบริการครั้งนั้น
type UsageStaff struct {
	EmployeeID string          `json:"employee_id"`
	Name       string          `json:"name"`
	Commission decimal.Decimal `json:"commission"`
}

// CourseUsage = ประวัติการใช้บริการ 1 ครั้ง
type CourseUsage struct {
	UsageID     string       `json:"usage_id"`
	UsedAt      time.Time    `json:"used_at"`
	OrderItemID string       `json:"order_item_id"`
	CourseName  string       `json:"course_name"`
	BranchID    string       `json:"branch_id"`
	BranchName  string       `json:"branch_name"`
	Staff       []UsageStaff `json:"staff"`
	Note        string       `json:"note"`
}

// ListUsagesQuery = query string ของ GET /customers/:id/course-usages
type ListUsagesQuery struct {
	Page     string // ว่าง = 1
	PageSize string // ว่าง = 20 สูงสุด 100
}

// วิธีคิดค่ามือ
const (
	ModeEach   = "each"   // ทุกคนได้ service_comm เต็ม
	ModeSplit  = "split"  // หาร service_comm เท่ากัน เศษไปคนแรก
	ModeCustom = "custom" // กรอกเองทุกคน ผลรวมต้อง = service_comm
)

const maxStaff = 5

// RecordUsageRequest = body ของ POST /api/course-usages (branch_id มาจาก session เท่านั้น)
type RecordUsageRequest struct {
	OrderItemID    string             `json:"order_item_id"`
	CourseID       *string            `json:"course_id"`  // ใช้เฉพาะรายการวงเงิน (credit): ใช้วงเงินกับคอร์สไหน
	RequestID      string             `json:"request_id"` // client สร้างครั้งเดียวต่อการกดบันทึก กันส่งซ้ำ
	CommissionMode string             `json:"commission_mode"`
	Staff          []RecordStaffInput `json:"staff"`
	Note           string             `json:"note"`
}

type RecordStaffInput struct {
	EmployeeID string           `json:"employee_id"`
	Commission *decimal.Decimal `json:"commission"` // ใช้เฉพาะ custom
}

// StaffCommission = ค่ามือที่บันทึกจริงของพนักงาน 1 คน
type StaffCommission struct {
	EmployeeID string          `json:"employee_id"`
	Commission decimal.Decimal `json:"commission"`
}

// UsageResult = ผลการบันทึก (ส่งซ้ำรหัสเดิมได้หน้าตาเดียวกัน replayed = true)
type UsageResult struct {
	UsageID         string             `json:"usage_id"`
	OrderItemID     string             `json:"order_item_id"`
	Remaining       int                `json:"remaining"`
	CreditAvailable *decimal.Decimal   `json:"credit_available,omitempty"` // วงเงิน: ใช้ได้อีกหลังบันทึก
	Staff           []StaffCommission  `json:"staff"`
	Warnings        []ContainerWarning `json:"warnings"`
	Replayed        bool               `json:"replayed"`
}
