package stockcontainer

import "backend/internal/models"

// OpenContainerRequest = request body ของ POST /api/stocks/:id/containers
type OpenContainerRequest struct {
	BranchID   string `json:"branch_id"`   // admin ต้องส่ง ส่วนบัญชีสาขาถูกบังคับเป็นสาขาใน session
	EmployeeID string `json:"employee_id"` // คนที่เปิดกระปุก ต้อง active และอยู่สาขาเดียวกับกระปุก
}

// OpenContainerResponse = กระปุกที่เพิ่งเปิด + จำนวนใบอื่นที่เปิดค้างอยู่
type OpenContainerResponse struct {
	Container models.StockContainer `json:"container"`
	// กระปุกของสินค้าเดียวกันในสาขาเดียวกันที่เปิดค้างอยู่ก่อนแล้ว (ไม่นับใบที่เพิ่งเปิด)
	// มากกว่า 0 = หน้าเว็บควรเตือน แต่ไม่ใช่ error เพราะเปิดซ้อนกันได้
	OtherOpenCount int64 `json:"other_open_count"`
}

// CloseContainerRequest = request body ของ POST /api/stock-containers/:id/close
type CloseContainerRequest struct {
	CloseReason string `json:"close_reason"` // finished | damaged | expired
}
