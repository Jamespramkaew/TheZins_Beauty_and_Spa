package serviceusage

import (
	stocklog "backend/internal/stock-log"

	"gorm.io/gorm"
)

// StockDeductor ตัดสต็อกของที่ใช้ในบริการ ทำใน tx เดียวกับการบันทึก (error = rollback ทั้งหมด)
// ตัวจริงคือ NewStockLogDeductor (stock-log #56) · NoopDeductor ใช้ในเทสต์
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

// stockLogDeductor ต่อ StockDeductor เข้ากับตัวตัดสต็อกจริงของ stock-log (#56)
type stockLogDeductor struct{ inner stocklog.UsageDeductor }

func NewStockLogDeductor() StockDeductor {
	return stockLogDeductor{inner: stocklog.NewUsageDeductor()}
}

func (d stockLogDeductor) DeductForUsage(tx *gorm.DB, u UsageDeduction) ([]ContainerWarning, error) {
	got, err := d.inner.DeductForUsage(tx, stocklog.UsageDeduction(u))
	if err != nil {
		return nil, err // ส่งต่อตรงๆ ให้ AppError (เช่น insufficient stock = 400) ไปถึง SendError
	}
	warnings := make([]ContainerWarning, len(got))
	for i, w := range got {
		warnings[i] = ContainerWarning(w)
	}
	return warnings, nil
}
