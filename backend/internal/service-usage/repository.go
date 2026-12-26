package serviceusage

import (
	"context"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// courseRow = แถวดิบจาก query รวม (ยังไม่คิด expired / usable)
type courseRow struct {
	OrderItemID   string
	OrderID       string
	OrderNo       string
	OrderBranchID string
	OrderDate     time.Time
	CourseID      *string
	CourseName    string
	TotalSession  int
	Used          int
	ExpiresAt     *time.Time
	Outstanding   decimal.Decimal
	UpgradedTo    *string
}

type usageRow struct {
	UsageID     string
	UsedAt      time.Time
	OrderItemID string
	CourseName  string
	BranchID    string
	BranchName  string
	Note        string
}

type staffRow struct {
	UsageID    string
	EmployeeID string
	Name       string
	Commission decimal.Decimal
}

type Repository interface {
	CustomerExists(ctx context.Context, customerID string) (bool, error)
	ListCustomerCourses(ctx context.Context, customerID string) ([]courseRow, error)
	ListCustomerUsages(ctx context.Context, customerID string, page, pageSize int) ([]usageRow, int64, error)
	ListUsageStaff(ctx context.Context, usageIDs []string) ([]staffRow, error)
	RecordUsage(ctx context.Context, branchID string, req RecordUsageRequest) (UsageResult, error)
}

type repository struct {
	db       *gorm.DB
	deductor StockDeductor
}

// NewRepository รับตัวตัดสต็อกจากข้างนอก (เทสต์ใส่ตัวปลอมที่คืน error ได้)
func NewRepository(db *gorm.DB, deductor StockDeductor) Repository {
	return &repository{db: db, deductor: deductor}
}

func (r *repository) CustomerExists(ctx context.Context, customerID string) (bool, error) {
	var n int64
	err := r.db.WithContext(ctx).Table("customers").Where("id = ?", customerID).Count(&n).Error
	return n > 0, err
}

// ListCustomerCourses: query เดียว นับ used / ยอดบิล / ยอดจ่าย ด้วย subquery ที่ GROUP BY (ไม่วนทีละแถว)
// subquery กรองเฉพาะบิลของลูกค้าคนนี้ ไม่ต้องรวมทั้งตาราง
// courses ไม่กรอง deleted_at: คอร์สที่ถูกลบภายหลังลูกค้ายังต้องเห็นชื่อ
func (r *repository) ListCustomerCourses(ctx context.Context, customerID string) ([]courseRow, error) {
	const q = `
WITH cust_orders AS (
    SELECT id FROM orders WHERE customer_id = @customer
),
used AS (
    SELECT su.order_item_id, COUNT(*) AS used
    FROM service_usages su
    JOIN order_items oi ON oi.id = su.order_item_id
    WHERE oi.order_id IN (SELECT id FROM cust_orders) AND oi.item_type = 'course'
    GROUP BY su.order_item_id
),
totals AS (
    SELECT order_id, SUM(qty * unit_price - discount - carry_over) AS total
    FROM order_items
    WHERE order_id IN (SELECT id FROM cust_orders)
    GROUP BY order_id
),
paid AS (
    SELECT order_id, SUM(amount) AS paid
    FROM payments
    WHERE order_id IN (SELECT id FROM cust_orders)
    GROUP BY order_id
)
SELECT oi.id AS order_item_id,
       o.id AS order_id,
       o.order_no,
       o.branch_id AS order_branch_id,
       o.order_date,
       oi.course_id,
       COALESCE(c.name, '') AS course_name,
       COALESCE(oi.total_session, 0) AS total_session,
       COALESCE(u.used, 0) AS used,
       oi.expires_at,
       COALESCE(t.total, 0) - COALESCE(p.paid, 0) AS outstanding,
       (SELECT x.order_id FROM order_items x WHERE x.upgraded_from_order_id = o.id LIMIT 1) AS upgraded_to
FROM order_items oi
JOIN orders o ON o.id = oi.order_id
LEFT JOIN courses c ON c.id = oi.course_id
LEFT JOIN used u ON u.order_item_id = oi.id
LEFT JOIN totals t ON t.order_id = o.id
LEFT JOIN paid p ON p.order_id = o.id
WHERE o.customer_id = @customer AND oi.item_type = 'course'
ORDER BY o.order_date DESC, o.created_at DESC, oi.line_no`

	var rows []courseRow
	err := r.db.WithContext(ctx).Raw(q, map[string]any{"customer": customerID}).Scan(&rows).Error
	return rows, err
}

// ListCustomerUsages: การใช้บริการของลูกค้า (ผ่านบิลของลูกค้า) ใหม่ก่อน
// ชื่อคอร์ส: VIP ใช้ service_usages.course_id ถ้าไม่มีใช้คอร์สของรายการในบิล
func (r *repository) ListCustomerUsages(ctx context.Context, customerID string, page, pageSize int) ([]usageRow, int64, error) {
	base := r.db.WithContext(ctx).
		Table("service_usages su").
		Joins("JOIN order_items oi ON oi.id = su.order_item_id").
		Joins("JOIN orders o ON o.id = oi.order_id").
		Where("o.customer_id = ?", customerID)

	var total int64
	if err := base.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var rows []usageRow
	err := base.Session(&gorm.Session{}).
		Joins("LEFT JOIN courses c ON c.id = COALESCE(su.course_id, oi.course_id)").
		Joins("JOIN branches b ON b.id = su.branch_id").
		Select(`su.id AS usage_id, su.used_at, su.order_item_id,
			COALESCE(c.name, '') AS course_name, su.branch_id, b.name AS branch_name,
			COALESCE(su.note, '') AS note`).
		Order("su.used_at DESC, su.id").
		Limit(pageSize).
		Offset((page - 1) * pageSize).
		Scan(&rows).Error
	return rows, total, err
}

// ListUsageStaff: พนักงานของทุก usage ในหน้านี้ด้วย query เดียว
func (r *repository) ListUsageStaff(ctx context.Context, usageIDs []string) ([]staffRow, error) {
	if len(usageIDs) == 0 {
		return nil, nil
	}
	var rows []staffRow
	err := r.db.WithContext(ctx).
		Table("usage_staff us").
		Joins("JOIN employees e ON e.id = us.employee_id").
		Where("us.usage_id IN ?", usageIDs).
		Select("us.usage_id, us.employee_id, e.name, us.commission").
		Order("e.name, us.employee_id").
		Scan(&rows).Error
	return rows, err
}
