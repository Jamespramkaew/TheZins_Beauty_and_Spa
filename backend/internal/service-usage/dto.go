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
)

// CustomerCourse = คอร์ส 1 บรรทัดในบิลของลูกค้า พร้อมสถานะที่คำนวณสด
type CustomerCourse struct {
	OrderItemID   string          `json:"order_item_id"`
	OrderID       string          `json:"order_id"`
	OrderNo       string          `json:"order_no"`
	OrderBranchID string          `json:"order_branch_id"`
	OrderDate     time.Time       `json:"order_date"`
	CourseID      *string         `json:"course_id"`
	CourseName    string          `json:"course_name"`
	TotalSession  int             `json:"total_session"`
	Used          int             `json:"used"`
	Remaining     int             `json:"remaining"`
	ExpiresAt     *time.Time      `json:"expires_at"` // null = ไม่มีวันหมดอายุ
	Expired       bool            `json:"expired"`
	Outstanding   decimal.Decimal `json:"outstanding"` // ยอดค้างของทั้งบิล
	Usable        bool            `json:"usable"`
	Reason        string          `json:"reason"` // "" เมื่อ usable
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
