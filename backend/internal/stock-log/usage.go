package stocklog

import (
	"errors"
	"fmt"
	"strings"

	"backend/internal/models"
	_package "backend/package"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const logTypeUse = "use"

// UsageDeduction = การใช้คอร์ส 1 ครั้งที่ต้องตัดสต็อก
type UsageDeduction struct {
	UsageID    string // service_usages.id ต้องบันทึกแถวนี้ใน tx เดียวกันก่อนเรียก (stock_logs.usage_id มี FK)
	CourseID   string // คอร์สที่ใช้จริง: ปกติ = order_items.course_id · VIP = service_usages.course_id
	BranchID   string // สาขาที่ใช้บริการ ตัดสต็อกจากสาขานี้
	EmployeeID string // พนักงานคนแรกที่ถูกเลือก ผู้เรียกต้องตรวจแล้วว่า active และอยู่สาขานี้
}

// ContainerWarning = ของแบบกระปุก (uses_per_unit > 1) ที่คอร์สใช้ แต่สาขานี้ไม่มีใบที่เปิดอยู่
// ไม่ใช่ error การใช้คอร์สสำเร็จแล้ว หน้าเว็บควรเตือนให้พนักงานเปิดกระปุก
type ContainerWarning struct {
	StockID   string `json:"stock_id"`
	StockName string `json:"stock_name"`
}

// UsageDeductor ตัดสต็อกตามสูตรของคอร์ส (course_items) เมื่อมีการใช้คอร์ส
// เป็น interface เพื่อให้ฝั่งใช้คอร์สใส่ตัวปลอมตอนทดสอบได้
//
// ลำดับที่ผู้เรียกต้องทำใน tx เดียวกัน ห้ามสลับ (ล็อกกลับลำดับกันอาจ deadlock):
//  1. ล็อก order_items ของลูกค้า (FOR UPDATE)
//  2. บันทึก service_usages
//  3. เรียก DeductForUsage ซึ่งล็อกแถวสินค้าเรียงตาม stock_id
type UsageDeductor interface {
	// DeductForUsage ทำงานใน tx ของผู้เรียก ไม่ commit หรือ rollback เอง
	// ได้ error = ผู้เรียกต้อง rollback ทั้ง tx
	//   - ของชิ้นเดียว (uses_per_unit = 1): ลง stock_logs ชนิด use จำนวน -use_qty
	//   - ของแบบกระปุก (uses_per_unit > 1): ไม่ตัด คืน ContainerWarning ถ้าสาขาไม่มีใบที่เปิดอยู่
	//   - คอร์สไม่ได้ผูกของไว้: สำเร็จ ไม่มีอะไรต้องตัด
	//   - สินค้าที่ถูกลบหรือปิดใช้งานแล้ว: ตัดตามปกติถ้ายอดพอ เพราะลูกค้าซื้อคอร์สไปแล้ว
	//   - ไม่มีคอร์สนี้ในระบบ: error
	//   - ของไม่พอ: ไม่ตัดเลยสักชิ้น คืน AppError (CodeValidation) ที่ Detail บอกครบทุกชิ้นที่ขาด เช่น
	//     "insufficient stock: แผ่นมาส์ก available 0, requested 1; สำลี available 1, requested 2"
	DeductForUsage(tx *gorm.DB, in UsageDeduction) ([]ContainerWarning, error)
}

type usageDeductor struct{}

// NewUsageDeductor ไม่รับ db เพราะทำงานใน tx ของผู้เรียกเท่านั้น
func NewUsageDeductor() UsageDeductor {
	return usageDeductor{}
}

func (usageDeductor) DeductForUsage(tx *gorm.DB, in UsageDeduction) ([]ContainerWarning, error) {
	// รหัสคอร์สผิดจะดูเหมือน "คอร์สที่ไม่ใช้ของ" แล้วผ่านไปเงียบๆ จึงต้องเช็คก่อน
	// Unscoped: คอร์สที่ถูกลบไปแล้ว ลูกค้าที่ซื้อไว้ยังใช้ได้
	var course models.Course
	if err := tx.Unscoped().Select("id").First(&course, "id = ?", in.CourseID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, invalid("course not found")
		}
		return nil, err
	}

	var items []models.CourseItem
	if err := tx.Where("course_id = ?", in.CourseID).Find(&items).Error; err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return []ContainerWarning{}, nil
	}
	useQty := make(map[string]int, len(items)) // stock_id → จำนวนที่ใช้ต่อครั้ง
	stockIDs := make([]string, 0, len(items))
	for _, it := range items {
		useQty[it.StockID] = it.UseQty
		stockIDs = append(stockIDs, it.StockID)
	}

	singles, err := lockSingleUseStocks(tx, stockIDs)
	if err != nil {
		return nil, err
	}
	if err := deductSingleUseStocks(tx, in, singles, useQty); err != nil {
		return nil, err
	}

	for _, s := range singles {
		delete(useQty, s.ID)
	}
	containerIDs := make([]string, 0, len(useQty)) // ที่เหลือคือของแบบกระปุก
	for id := range useQty {
		containerIDs = append(containerIDs, id)
	}
	return findUnopenedContainers(tx, in.BranchID, containerIDs)
}

// lockSingleUseStocks ล็อกแถวสินค้าของชิ้นเดียว เรียงตาม id เสมอ
// ลำดับเดียวกับตอนขาย (order.deductSoldStock) การขายกับการใช้คอร์สพร้อมกันจึงไม่ deadlock
// FOR NO KEY UPDATE: บิลขายจับแถวสินค้าไว้ตั้งแต่บันทึก order_items (foreign key) โดยไม่ได้เรียงลำดับ
// ถ้าใช้ FOR UPDATE จะต้องรอบิลนั้น แล้วอาจรอกันเองจน deadlock
// Unscoped: สินค้าที่ถูกลบไปแล้วยังตัดได้ เพราะลูกค้าซื้อคอร์สไปแล้ว
func lockSingleUseStocks(tx *gorm.DB, stockIDs []string) ([]models.Stock, error) {
	var stocks []models.Stock
	err := tx.Unscoped().
		Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).
		Select("id", "name").
		Where("id IN ? AND uses_per_unit = 1", stockIDs).
		Order("id").
		Find(&stocks).Error
	return stocks, err
}

// deductSingleUseStocks เช็คยอดของสาขาให้ครบทุกชิ้นก่อน แล้วค่อยลง stock_logs ชนิด use ชิ้นละ 1 แถว
// ต้องเรียกหลังล็อกแถวสินค้าแล้ว ยอดที่อ่านได้จึงเป็นยอดล่าสุด
func deductSingleUseStocks(tx *gorm.DB, in UsageDeduction, stocks []models.Stock, useQty map[string]int) error {
	if len(stocks) == 0 {
		return nil
	}
	ids := make([]string, 0, len(stocks))
	for _, s := range stocks {
		ids = append(ids, s.ID)
	}

	var balances []struct {
		StockID   string
		Available int
	}
	if err := tx.Model(&models.StockLog{}).
		Select("stock_id, SUM(qty_change) AS available").
		Where("branch_id = ? AND stock_id IN ?", in.BranchID, ids).
		Group("stock_id").
		Scan(&balances).Error; err != nil {
		return err
	}
	available := make(map[string]int, len(balances)) // ไม่เคยมี log = 0
	for _, b := range balances {
		available[b.StockID] = b.Available
	}

	var short []string
	logs := make([]models.StockLog, 0, len(stocks))
	for _, s := range stocks {
		need := useQty[s.ID]
		if available[s.ID] < need {
			short = append(short, fmt.Sprintf("%s available %d, requested %d", s.Name, available[s.ID], need))
			continue
		}
		logs = append(logs, models.StockLog{
			StockID:    s.ID,
			BranchID:   in.BranchID,
			EmployeeID: in.EmployeeID,
			QtyChange:  -need,
			LogType:    logTypeUse,
			UsageID:    &in.UsageID,
		})
	}
	if len(short) > 0 {
		return _package.NewAppError("insufficient stock", _package.CodeValidation,
			"insufficient stock: "+strings.Join(short, "; "))
	}
	return tx.Create(&logs).Error
}

// findUnopenedContainers คืนของแบบกระปุกที่สาขานี้ไม่มีใบที่เปิดอยู่ ไม่มีเลย = [] (ไม่ใช่ null ตอนเป็น JSON)
func findUnopenedContainers(tx *gorm.DB, branchID string, stockIDs []string) ([]ContainerWarning, error) {
	warnings := []ContainerWarning{}
	if len(stockIDs) == 0 {
		return warnings, nil
	}
	err := tx.Unscoped().Model(&models.Stock{}).
		Select("stocks.id AS stock_id, stocks.name AS stock_name").
		Where("stocks.id IN ?", stockIDs).
		Where(`NOT EXISTS (
			SELECT 1 FROM stock_containers c
			WHERE c.stock_id = stocks.id AND c.branch_id = ? AND c.closed_at IS NULL)`, branchID).
		Order("stocks.name, stocks.id").
		Scan(&warnings).Error
	return warnings, err
}
