package room

// RoomResponse = ห้อง 1 ห้อง (ช่องเลือกห้องตอนจองคิว และหน้าจัดการห้อง)
type RoomResponse struct {
	ID       string      `json:"id"`
	RoomName string      `json:"room_name"`
	BranchID string      `json:"branch_id"`
	Branch   *BranchInfo `json:"branch"` // รวมสาขาที่ปิดใช้งานแล้ว (หน้าเว็บไม่ต้องไปหาจาก GET /branches)
	IsActive bool        `json:"is_active"`
}

// BranchInfo สาขาของห้อง
type BranchInfo struct {
	ID       string `json:"id"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	IsActive bool   `json:"is_active"`
}

// ListRoomsQuery query ของ GET /api/rooms
// ทั้ง 2 ช่องใช้ได้เฉพาะ admin บัญชีสาขาถูกบังคับเป็น "ห้องที่เปิดใช้ของสาขาตัวเอง" เสมอ
type ListRoomsQuery struct {
	BranchID string // ?branch_id= ว่าง = ทุกสาขา
	Active   string // ?active= true | false | all · ว่าง = true
}

// CreateRoomRequest body ของ POST /api/rooms (admin) · ทุกช่องบังคับ · ห้องใหม่เปิดใช้เสมอ
type CreateRoomRequest struct {
	BranchID string `json:"branch_id"` // สาขาที่เปิดใช้งาน
	RoomName string `json:"room_name"`
}

// UpdateRoomRequest body ของ PATCH /api/rooms/:id (admin)
// ไม่ส่ง (หรือส่ง null) = ไม่แก้ช่องนั้น · ปิด/เปิดใช้ = { "is_active": false | true } (ไม่ลบจริง)
// ย้ายสาขาไม่ได้ เพราะคิวเก่าของห้องจะย้ายสาขาตามไปด้วย
type UpdateRoomRequest struct {
	RoomName *string `json:"room_name"`
	IsActive *bool   `json:"is_active"`
}
