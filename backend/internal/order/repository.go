package order

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"backend/internal/credit"
	"backend/internal/models"
	"backend/package"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Repository interface {
	CustomerExists(ctx context.Context, id string) (bool, error)
	FindCourses(ctx context.Context, ids []string) (map[string]models.Course, error)
	FindStocks(ctx context.Context, ids []string) (map[string]models.Stock, error)
	FindEmployee(ctx context.Context, id string) (*models.Employee, error)
	FindEmployees(ctx context.Context, ids []string) (map[string]models.Employee, error)
	Create(ctx context.Context, yymm, employeeID string, order *models.Order, items []models.OrderItem, sellerIDs [][]string, payments []models.Payment) error
	List(ctx context.Context, f ListFilter) ([]OrderRow, int64, error)
	GetByID(ctx context.Context, id string) (*models.Order, []models.OrderItem, []models.Payment, error)
	AddPayment(ctx context.Context, orderID string, payment *models.Payment) error

	// วงเงิน (#61 · credit_repository.go)
	CreateCredit(ctx context.Context, yymm string, p *creditPlan) error
	UpdateCreditTerms(ctx context.Context, branchID, orderID string, t credit.Terms) error
	DeleteCredit(ctx context.Context, branchID, orderID string) error
	CreditExtras(ctx context.Context, orderID string, items []models.OrderItem, payments decimal.Decimal) (*OrderRef, *CreditInfo, error)
}

type repository struct {
	db *gorm.DB
}

// ListFilter เงื่อนไขค้นหาบิล ช่องที่เป็น nil = ไม่กรองข้อนั้น
type ListFilter struct {
	BranchID   *string    // nil = ทุกสาขา (admin)
	CustomerID *string    // บิลของลูกค้าคนนี้
	From       *time.Time // order_date ตั้งแต่วันนี้ (รวมวันนั้น)
	To         *time.Time // order_date ถึงวันนี้ (รวมวันนั้น)
	Status     *string    // paid / partial / unpaid
	Page       int        // เริ่มที่ 1
	PageSize   int
}

// OrderRow 1 แถวในรายการบิล: ข้อมูลบิล + รหัสสาขา + ลูกค้า + ยอดรวม/ยอดจ่ายที่รวมมาจาก SQL
type OrderRow struct {
	models.Order `gorm:"embedded"`
	BranchCode   string          `json:"branch_code"`
	CustomerHnNo string          `json:"customer_hn_no"`
	CustomerName string          `json:"customer_name"`
	Total        decimal.Decimal `json:"total"`
	Paid         decimal.Decimal `json:"paid"`
	Outstanding  decimal.Decimal `gorm:"-" json:"outstanding"` // service เติมให้
	Status       string          `gorm:"-" json:"status"`      // service เติมให้
}

func NewRepository(db *gorm.DB) Repository {
	return &repository{db: db}
}

func (r *repository) CustomerExists(ctx context.Context, id string) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&models.Customer{}).Where("id = ?", id).Count(&count).Error
	return count > 0, err
}

// FindCourses ดึงคอร์สตาม id คืนเป็น map[id]คอร์ส (คอร์สที่ถูกลบแบบ soft delete จะไม่มีใน map)
func (r *repository) FindCourses(ctx context.Context, ids []string) (map[string]models.Course, error) {
	result := map[string]models.Course{}
	if len(ids) == 0 {
		return result, nil
	}
	var courses []models.Course
	if err := r.db.WithContext(ctx).Where("id IN ?", ids).Find(&courses).Error; err != nil {
		return nil, err
	}
	for _, c := range courses {
		result[c.ID] = c
	}
	return result, nil
}

// FindStocks ดึงสินค้าตาม id คืนเป็น map[id]สินค้า
func (r *repository) FindStocks(ctx context.Context, ids []string) (map[string]models.Stock, error) {
	result := map[string]models.Stock{}
	if len(ids) == 0 {
		return result, nil
	}
	var stocks []models.Stock
	if err := r.db.WithContext(ctx).Where("id IN ?", ids).Find(&stocks).Error; err != nil {
		return nil, err
	}
	for _, s := range stocks {
		result[s.ID] = s
	}
	return result, nil
}

// FindEmployees ดึงพนักงานหลายคนในคำสั่งเดียว คืนเป็น map[id]พนักงาน (ไม่เจอ = ไม่มีใน map)
func (r *repository) FindEmployees(ctx context.Context, ids []string) (map[string]models.Employee, error) {
	result := map[string]models.Employee{}
	if len(ids) == 0 {
		return result, nil
	}
	var employees []models.Employee
	if err := r.db.WithContext(ctx).Where("id IN ?", ids).Find(&employees).Error; err != nil {
		return nil, err
	}
	for _, e := range employees {
		result[e.ID] = e
	}
	return result, nil
}

// FindEmployee ดึงพนักงานตาม id (ไม่เจอ = nil, nil)
func (r *repository) FindEmployee(ctx context.Context, id string) (*models.Employee, error) {
	var e models.Employee
	err := r.db.WithContext(ctx).First(&e, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &e, nil
}

// Create บันทึกบิล + รายการ + การจ่าย ใน transaction เดียว และออกเลขบิลให้
// รายการสินค้าทุกบรรทัดถูกหักสต็อก (stock_logs ชนิด sale) โดยพนักงาน employeeID
// เลขบิล = รหัสสาขา-YYMM-เลขรัน 4 หลักของสาขานั้นในเดือนนั้น เช่น S1-2610-0001
// อะไรผิดกลางทาง ทุกอย่างถูกยกเลิก (rollback) ไม่มีบิลครึ่งๆ กลางๆ ค้างในฐานข้อมูล
// sellerIDs[i] = คนขายของ items[i] (service ตรวจแล้ว) บันทึกลง order_item_sellers ในขั้น 4.6
func (r *repository) Create(ctx context.Context, yymm, employeeID string, order *models.Order, items []models.OrderItem, sellerIDs [][]string, payments []models.Payment) error {
	if len(sellerIDs) != len(items) {
		return fmt.Errorf("order create: got %d seller lists for %d items", len(sellerIDs), len(items))
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 1–2) ล็อกสาขาแล้วออกเลขบิล (ดู nextOrderNo)
		no, err := nextOrderNo(tx, order.BranchID, yymm)
		if err != nil {
			return err
		}
		order.OrderNo = no

		// 3) บันทึกบิล (ได้ order.ID กลับมา)
		if err := tx.Create(order).Error; err != nil {
			return err
		}

		// 4) บันทึกรายการ: ผูกกับบิล และให้เลขบรรทัด 1..n ตามลำดับที่ส่งมา
		for i := range items {
			items[i].OrderID = order.ID
			items[i].LineNo = i + 1
		}
		if err := tx.Create(&items).Error; err != nil {
			return err
		}

		// 4.5) หักสต็อกสินค้าที่ขาย (ต้องได้ order_items.id จากขั้น 4 ก่อน)
		if err := deductSoldStock(tx, order.BranchID, employeeID, items); err != nil {
			return err
		}

		// 4.6) บันทึกคนขายของแต่ละรายการ (ต้องได้ order_items.id จากขั้น 4 ก่อน)
		// ใส่แยกเองแทนช่อง items[i].Sellers เพื่อคุมให้บันทึกครั้งเดียวใน tx นี้
		// ยังไม่คิดค่าคอม: commission = 0, share_percent = null (หารเท่ากัน) งาน 12 จะคำนวณภายหลัง
		var sellers []models.OrderItemSeller
		for i, ids := range sellerIDs {
			for _, employeeID := range ids {
				sellers = append(sellers, models.OrderItemSeller{
					OrderItemID: items[i].ID,
					EmployeeID:  employeeID,
					Commission:  decimal.Zero,
				})
			}
		}
		if len(sellers) > 0 {
			if err := tx.Create(&sellers).Error; err != nil {
				return err
			}
		}

		// 5) บันทึกการจ่าย (ถ้ามี)
		if len(payments) > 0 {
			for i := range payments {
				payments[i].OrderID = order.ID
			}
			if err := tx.Create(&payments).Error; err != nil {
				return err
			}
		}

		return nil // return nil = commit
	})
}

// nextOrderNo ล็อกแถวสาขา (SELECT ... FOR NO KEY UPDATE) แล้วคืนเลขบิลถัดไปของสาขาในเดือนนี้
// คนอื่นที่ออกบิลสาขาเดียวกันพร้อมกันต้องรอจนเรา commit เลขจึงไม่ซ้ำ
// ห้ามใช้ FOR UPDATE: จะกันคนที่ลง stock_logs ของสาขานี้ด้วย (ติดตอนเช็ก foreign key)
// ถ้าคนนั้นถือล็อกสินค้าที่บิลนี้รออยู่ ก็จะรอกันเองจน deadlock
func nextOrderNo(tx *gorm.DB, branchID, yymm string) (string, error) {
	var branch models.Branch
	if err := tx.Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).First(&branch, "id = ?", branchID).Error; err != nil {
		return "", err
	}
	prefix := fmt.Sprintf("%s-%s-", branch.Code, yymm)
	var last models.Order
	err := tx.Where("order_no LIKE ?", prefix+"%").Order("order_no DESC").First(&last).Error
	next := 1
	if err == nil {
		n, convErr := strconv.Atoi(strings.TrimPrefix(last.OrderNo, prefix))
		if convErr != nil {
			return "", convErr
		}
		next = n + 1
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return "", err
	}
	return fmt.Sprintf("%s%04d", prefix, next), nil
}

// deductSoldStock ลง stock_logs ชนิด sale 1 แถวต่อรายการสินค้า 1 บรรทัด
// ล็อกแถวสินค้า (stocks) ก่อนเช็กยอด เพราะงานอื่นที่หักสต็อก (โอน ของเสีย ใช้ในบริการ) ล็อกแถวสินค้าเหมือนกัน
// ล็อกเรียงตาม stock_id เสมอ บิลสองใบที่ขายสินค้าชุดเดียวกันพร้อมกันจึงไม่ล็อกสลับลำดับจน deadlock
// ใช้ FOR NO KEY UPDATE เพราะตอนบันทึก order_items แต่ละบิลจับแถวสินค้าไว้แล้ว (foreign key)
// ถ้าใช้ FOR UPDATE สองสาขาที่ขายสินค้าตัวเดียวกันพร้อมกันจะรอกันเอง
// สินค้าตัวเดียวกันหลายบรรทัด รวมจำนวนก่อนเช็กยอด
func deductSoldStock(tx *gorm.DB, branchID, employeeID string, items []models.OrderItem) error {
	need := map[string]int{}
	for _, it := range items {
		if it.ItemType == "stock" && it.StockID != nil {
			need[*it.StockID] += it.Qty
		}
	}
	if len(need) == 0 {
		return nil
	}

	stockIDs := make([]string, 0, len(need))
	for id := range need {
		stockIDs = append(stockIDs, id)
	}
	sort.Strings(stockIDs)

	for _, id := range stockIDs {
		var stock models.Stock
		if err := tx.Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).Select("id", "name").First(&stock, "id = ?", id).Error; err != nil {
			return err
		}
		var available int
		if err := tx.Model(&models.StockLog{}).
			Where("stock_id = ? AND branch_id = ?", id, branchID).
			Select("COALESCE(SUM(qty_change), 0)").Scan(&available).Error; err != nil {
			return err
		}
		if available < need[id] {
			return _package.NewAppError("insufficient stock", _package.CodeValidation,
				fmt.Sprintf("insufficient stock: %s available %d, requested %d", stock.Name, available, need[id]))
		}
	}

	logs := make([]models.StockLog, 0, len(items))
	for i := range items {
		it := &items[i]
		if it.ItemType != "stock" || it.StockID == nil {
			continue
		}
		logs = append(logs, models.StockLog{
			StockID:     *it.StockID,
			BranchID:    branchID,
			EmployeeID:  employeeID,
			QtyChange:   -it.Qty,
			LogType:     "sale",
			OrderItemID: &it.ID,
		})
	}
	return tx.Create(&logs).Error
}

// List รายการบิลตามเงื่อนไขทีละหน้า เรียงจากวันขายล่าสุด
// ยอดรวมและยอดจ่ายรวมด้วย SQL (SUM) จึงกรองตามสถานะได้ในคำสั่งเดียว
// คืนจำนวนบิลที่ตรงเงื่อนไขทั้งหมด (total) ไว้ทำ meta
func (r *repository) List(ctx context.Context, f ListFilter) ([]OrderRow, int64, error) {
	itemTotals := r.db.Model(&models.OrderItem{}).
		Select("order_id, SUM(qty * unit_price - discount - carry_over) AS total").Group("order_id")
	paidTotals := r.db.Model(&models.Payment{}).
		Select("order_id, SUM(amount) AS paid").Group("order_id")

	q := r.db.WithContext(ctx).Table("orders AS o").
		Joins("JOIN branches AS b ON b.id = o.branch_id").
		Joins("JOIN customers AS c ON c.id = o.customer_id").
		Joins("JOIN (?) AS t ON t.order_id = o.id", itemTotals).
		Joins("LEFT JOIN (?) AS p ON p.order_id = o.id", paidTotals)

	if f.BranchID != nil {
		q = q.Where("o.branch_id = ?", *f.BranchID)
	}
	if f.CustomerID != nil {
		q = q.Where("o.customer_id = ?", *f.CustomerID)
	}
	if f.From != nil {
		q = q.Where("o.order_date >= ?", *f.From)
	}
	if f.To != nil {
		q = q.Where("o.order_date <= ?", *f.To)
	}
	if f.Status != nil {
		// เงื่อนไขต้องตรงกับ statusOf ใน service
		switch *f.Status {
		case "paid":
			q = q.Where("COALESCE(p.paid, 0) >= t.total")
		case "partial":
			q = q.Where("COALESCE(p.paid, 0) > 0 AND COALESCE(p.paid, 0) < t.total")
		case "unpaid":
			q = q.Where("COALESCE(p.paid, 0) = 0 AND t.total > 0")
		}
	}

	// Session ทำให้ใช้ query เดียวกันซ้ำได้ทั้งตอน Count และ Scan
	q = q.Session(&gorm.Session{})

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	// order_no ไม่ซ้ำกัน จึงเป็นตัวตัดสินเมื่อ order_date เท่ากัน (ข้ามหน้าแล้วแถวไม่ซ้ำ ไม่หาย)
	rows := []OrderRow{}
	err := q.
		Select("o.*, b.code AS branch_code, c.hn_no AS customer_hn_no, " +
			"TRIM(CONCAT(c.fname, ' ', c.lname)) AS customer_name, t.total, COALESCE(p.paid, 0) AS paid").
		Order("o.order_date DESC, o.order_no DESC").
		Limit(f.PageSize).
		Offset((f.Page - 1) * f.PageSize).
		Scan(&rows).Error
	if err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// GetByID บิล 1 ใบ พร้อมลูกค้า สาขา รายการ (เรียงตาม line_no พร้อมชื่อคอร์ส/สินค้า) และการจ่าย (เรียงตามเวลา)
func (r *repository) GetByID(ctx context.Context, id string) (*models.Order, []models.OrderItem, []models.Payment, error) {
	db := r.db.WithContext(ctx)

	var order models.Order
	if err := db.Preload("Customer").Preload("Branch").Preload("Employee").First(&order, "id = ?", id).Error; err != nil {
		return nil, nil, nil, err
	}

	// Unscoped = ดึงคอร์ส/สินค้าที่ถูกลบแบบ soft delete ไปแล้วด้วย บิลเก่าจะได้ยังเห็นชื่อ
	unscoped := func(tx *gorm.DB) *gorm.DB { return tx.Unscoped() }
	items := []models.OrderItem{}
	// คนขายพร้อมชื่อพนักงาน (บิลเก่าก่อนมีระบบคนขายจะได้ sellers ว่าง)
	if err := db.Preload("Course", unscoped).Preload("Stock", unscoped).Preload("Sellers.Employee").
		Where("order_id = ?", id).Order("line_no").Find(&items).Error; err != nil {
		return nil, nil, nil, err
	}

	payments := []models.Payment{}
	if err := db.Where("order_id = ?", id).Order("paid_at").Find(&payments).Error; err != nil {
		return nil, nil, nil, err
	}

	return &order, items, payments, nil
}

// AddPayment บันทึกการจ่ายเพิ่ม 1 รายการ โดยยอดจ่ายรวมต้องไม่เกินยอดบิล
// ล็อกแถวบิลก่อน (SELECT ... FOR UPDATE) ถ้ามีคนบันทึกการจ่ายบิลเดียวกันพร้อมกัน
// อีกคนต้องรอ แล้วจะเห็นยอดที่จ่ายไปแล้วล่าสุด จึงจ่ายรวมเกินยอดบิลไม่ได้
func (r *repository) AddPayment(ctx context.Context, orderID string, payment *models.Payment) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var order models.Order
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, "id = ?", orderID).Error; err != nil {
			return err
		}

		// บิลที่อัพเป็นวงเงินแล้วหยุดทุกอย่าง (รวมการจ่าย) · เช็กใต้ล็อกบิล อัพพร้อมกันจึงแทรกไม่ได้
		if up, err := upgradedTo(tx, orderID); err != nil {
			return err
		} else if up != nil {
			return invalid("order was upgraded to %s", up.OrderNo)
		}

		var total, paid decimal.Decimal
		if err := tx.Model(&models.OrderItem{}).Where("order_id = ?", orderID).
			Select("COALESCE(SUM(qty * unit_price - discount - carry_over), 0)").Scan(&total).Error; err != nil {
			return err
		}
		if err := tx.Model(&models.Payment{}).Where("order_id = ?", orderID).
			Select("COALESCE(SUM(amount), 0)").Scan(&paid).Error; err != nil {
			return err
		}

		// เช็คตรงนี้ (ใต้การล็อก) ไม่ใช่ใน service เพราะต้องเป็นยอดล่าสุด ณ ตอนบันทึก
		outstanding := total.Sub(paid)
		if payment.Amount.GreaterThan(outstanding) {
			return invalid("amount %s exceeds outstanding %s", payment.Amount.StringFixed(2), outstanding.StringFixed(2))
		}

		payment.OrderID = orderID
		return tx.Create(payment).Error
	})
}
