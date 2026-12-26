package employee

// EmployeeResponse = ข้อมูลพนักงาน 1 คน (ช่องเลือกพนักงาน และหน้าจัดการพนักงาน)
type EmployeeResponse struct {
	ID       string      `json:"id"`
	Name     string      `json:"name"`
	Role     string      `json:"role"`
	BranchID string      `json:"branch_id"`
	Branch   *BranchInfo `json:"branch"` // ชื่อสาขา รวมสาขาที่ปิดใช้งานแล้ว (หน้าเว็บไม่ต้องไปหาจาก GET /branches)
	IsActive bool        `json:"is_active"`
}

// BranchInfo สาขาของพนักงาน
type BranchInfo struct {
	ID       string `json:"id"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	IsActive bool   `json:"is_active"`
}

// ListEmployeesQuery query ของ GET /api/employees
// ทั้ง 2 ช่องใช้ได้เฉพาะ admin บัญชีสาขาถูกบังคับเป็น "พนักงาน active ของสาขาตัวเอง" เสมอ
type ListEmployeesQuery struct {
	BranchID string // ?branch_id= ว่าง = ทุกสาขา
	Active   string // ?active= true | false | all · ว่าง = true (ค่าเดิมก่อนมีช่องนี้)
}

// CreateEmployeeRequest body ของ POST /api/employees (admin) · ทุกช่องบังคับ · พนักงานใหม่ active เสมอ
type CreateEmployeeRequest struct {
	Name     string `json:"name"`
	Role     string `json:"role"`      // consult | manager | TP
	BranchID string `json:"branch_id"` // สาขาที่เปิดใช้งาน
}

// UpdateEmployeeRequest body ของ PATCH /api/employees/:id (admin)
// ไม่ส่ง (หรือส่ง null) = ไม่แก้ช่องนั้น · ปิด/เปิดใช้งาน = { "is_active": false | true } (ไม่ลบจริง)
type UpdateEmployeeRequest struct {
	Name     *string `json:"name"`
	Role     *string `json:"role"`
	BranchID *string `json:"branch_id"`
	IsActive *bool   `json:"is_active"`
}
