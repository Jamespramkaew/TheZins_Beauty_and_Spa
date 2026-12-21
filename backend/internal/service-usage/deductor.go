package serviceusage

import "gorm.io/gorm"

// StockDeductor ตัดสต็อกของที่ใช้ในบริการ ทำใน tx เดียวกับการบันทึก (error = rollback ทั้งหมด)
// ตัวจริงอยู่ใน stock-log (#56) ตอนนี้ container.go ใส่ noop ไว้
type StockDeductor interface {
	DeductForUsage(tx *gorm.DB, d UsageDeduction) ([]ContainerWarning, error)
}

type UsageDeduction struct {
	UsageID    string
	CourseID   string
	BranchID   string
	EmployeeID string // คนที่ทำรายการ = staff[0]
}

// ContainerWarning = ของที่ต้องเปิดกระปุกใหม่ / ไม่มีกระปุกเปิดอยู่ (แจ้งเตือน ไม่ทำให้ล้ม)
type ContainerWarning struct {
	StockID   string `json:"stock_id"`
	StockName string `json:"stock_name"`
}

// NoopDeductor ไม่ตัดอะไร ใช้ระหว่างรอ #56
type NoopDeductor struct{}

func (NoopDeductor) DeductForUsage(*gorm.DB, UsageDeduction) ([]ContainerWarning, error) {
	return nil, nil
}
