package branchaccount

// BranchAccount 1 แถวใน GET /api/branch-accounts
// แยกจาก models.User เพื่อให้แน่ใจว่าไม่มี password (hash) หลุดออกไปใน response
type BranchAccount struct {
	ID       string     `json:"id"`
	Username string     `json:"username"`
	Branch   BranchInfo `json:"branch"`
}

// BranchInfo สาขาของบัญชี (รวมสาขาที่ปิดใช้งาน is_active = false)
type BranchInfo struct {
	ID       string `json:"id"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	IsActive bool   `json:"is_active"`
}

// ResetPasswordRequest body ของ POST /api/branch-accounts/:id/reset-password
type ResetPasswordRequest struct {
	NewPassword string `json:"new_password"`
}
