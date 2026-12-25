package order

import (
	"context"
	"fmt"
	"strings"
	"time"

	"backend/internal/credit"
	"backend/internal/currentuser"
	"backend/internal/models"

	"github.com/shopspring/decimal"
)

// ---------- วงเงินเครดิต VIP + อัพคอร์ส (#61) ----------
// วงเงิน 1 ก้อน = บิล 1 ใบที่มีบรรทัด item_type = credit บรรทัดเดียว (ดู migration 00005)
// สูตรตัวเลขอยู่ใน package credit · ไฟล์นี้ตรวจข้อมูลและสิทธิ์ แล้วส่งให้ repository ทำใน tx

// CreateCredit = body ของ POST /api/orders/credit
// from_order_id ว่าง = ขายวงเงินตรง ๆ (ยกมา 0) · มีค่า = อัพจากบิลคอร์สเดิม (ลูกค้า = ลูกค้าของบิลเดิม)
type CreateCredit struct {
	CustomerID   string          `json:"customer_id"`   // บังคับเมื่อไม่ได้อัพ · ถ้าอัพแล้วส่งมา ต้องตรงกับบิลเดิม
	EmployeeID   string          `json:"employee_id"`   // พนักงานเปิดบิล (active สาขาเดียวกับบิล)
	FromOrderID  *string         `json:"from_order_id"` // บิลคอร์สเดิมที่จะอัพ
	DepositMin   decimal.Decimal `json:"deposit_min"`   // มัดจำขั้นต่ำ (ยอดจ่ายรวม · หน้าเว็บตั้งค่าเริ่มต้น 20,000)
	PackagePrice decimal.Decimal `json:"package_price"` // ยอดตั้งต้น
	CreditAmount decimal.Decimal `json:"credit_amount"` // วงเงินเมื่อจ่ายครบ
	ExpiresAt    *string         `json:"expires_at"`    // YYYY-MM-DD ไม่ส่ง = ไม่หมดอายุ
	CourseIDs    []string        `json:"course_ids"`    // คอร์สที่ใช้วงเงินได้ อย่างน้อย 1
	SellerIDs    []string        `json:"seller_ids"`    // คนขาย 1-2 คน
	Payments     []CreatePayment `json:"payments"`      // จ่ายพร้อมเปิดบิล (ไม่ส่งก็ได้)
}

// UpdateCreditTerms = body ของ PATCH /api/orders/:id/credit (ส่งครบ 3 ช่อง)
type UpdateCreditTerms struct {
	DepositMin   decimal.Decimal `json:"deposit_min"`
	PackagePrice decimal.Decimal `json:"package_price"`
	CreditAmount decimal.Decimal `json:"credit_amount"`
}

// OrderRef = ลิงก์ไปบิลอื่น
type OrderRef struct {
	ID      string `json:"id"`
	OrderNo string `json:"order_no"`
}

// CourseRef = คอร์สที่วงเงินใช้ได้
type CourseRef struct {
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Price decimal.Decimal `json:"price"`
}

// CreditInfo = ก้อนวงเงินในรายละเอียดบิล
type CreditInfo struct {
	OrderItemID string `json:"order_item_id"`
	credit.Summary
	ExpiresAt      *time.Time                `json:"expires_at"`
	Expired        bool                      `json:"expired"`
	UpgradedFrom   *OrderRef                 `json:"upgraded_from"`
	AllowedCourses []CourseRef               `json:"allowed_courses"`
	TermChanges    []models.CreditTermChange `json:"term_changes"`
}

// creditPlan = ข้อมูลที่ตรวจแล้ว ส่งให้ repository.CreateCredit
type creditPlan struct {
	order     models.Order
	item      models.OrderItem
	fromOrder *string
	courseIDs []string
	sellerIDs []string
	payments  []models.Payment
}

func (s *service) CreateCredit(ctx context.Context, user *currentuser.CurrentUser, req CreateCredit) (*OrderDetail, error) {
	if user.Role != "branch" || user.BranchID == nil {
		return nil, ErrBranchOnly
	}
	now := time.Now().In(bangkok)
	today := dateOnly(now)

	// ลูกค้า: อัพ → ตรวจใน repository จากบิลเดิม · ขายตรง → ต้องมีจริง
	var from *string
	if req.FromOrderID != nil && strings.TrimSpace(*req.FromOrderID) != "" {
		id := strings.TrimSpace(*req.FromOrderID)
		if !uuidPattern.MatchString(id) {
			return nil, invalid("from_order_id must be a UUID")
		}
		from = &id
		if req.CustomerID != "" && !uuidPattern.MatchString(req.CustomerID) {
			return nil, invalid("customer_id must be a UUID")
		}
	} else {
		if !uuidPattern.MatchString(req.CustomerID) {
			return nil, invalid("customer_id is required")
		}
		exists, err := s.repository.CustomerExists(ctx, req.CustomerID)
		if err != nil {
			return nil, err
		}
		if !exists {
			return nil, invalid("customer not found")
		}
	}

	// พนักงานเปิดบิล + คนขาย: active และอยู่สาขาเดียวกับบิล
	if !uuidPattern.MatchString(req.EmployeeID) {
		return nil, invalid("employee_id is required")
	}
	if len(req.SellerIDs) < 1 || len(req.SellerIDs) > 2 {
		return nil, invalid("seller_ids must have 1-2 sellers")
	}
	ids := []string{req.EmployeeID}
	for i, id := range req.SellerIDs {
		if !uuidPattern.MatchString(id) {
			return nil, invalid("seller_ids must be UUIDs")
		}
		if i > 0 && req.SellerIDs[0] == id {
			return nil, invalid("duplicate seller")
		}
		ids = append(ids, id)
	}
	emps, err := s.repository.FindEmployees(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i, id := range ids {
		e, ok := emps[id]
		if !ok || !e.IsActive || e.BranchID != *user.BranchID {
			if i == 0 {
				return nil, invalid("employee must be an active employee of this branch")
			}
			return nil, invalid("seller must be an active employee of this branch")
		}
	}

	// คอร์สที่ใช้วงเงินได้: อย่างน้อย 1 · ไม่ซ้ำ · มีจริงและเปิดขาย
	if len(req.CourseIDs) == 0 {
		return nil, invalid("course_ids must have at least 1 course")
	}
	seen := map[string]bool{}
	for _, id := range req.CourseIDs {
		if !uuidPattern.MatchString(id) {
			return nil, invalid("course_ids must be UUIDs")
		}
		if seen[id] {
			return nil, invalid("duplicate course in course_ids")
		}
		seen[id] = true
	}
	courses, err := s.repository.FindCourses(ctx, req.CourseIDs)
	if err != nil {
		return nil, err
	}
	for _, id := range req.CourseIDs {
		c, ok := courses[id]
		if !ok {
			return nil, invalid("course %s not found", id)
		}
		if !c.IsActive {
			return nil, invalid("course %s is not active", c.Name)
		}
	}

	// วันหมดอายุ: ไม่ส่ง = ไม่หมดอายุ · ห้ามเป็นอดีต
	var expires *time.Time
	if req.ExpiresAt != nil && strings.TrimSpace(*req.ExpiresAt) != "" {
		d, err := time.Parse(time.DateOnly, strings.TrimSpace(*req.ExpiresAt))
		if err != nil {
			return nil, invalid("expires_at must be YYYY-MM-DD")
		}
		if d.Before(today) {
			return nil, invalid("expires_at cannot be in the past")
		}
		expires = &d
	}

	// เงื่อนไข: ตรวจรูปแบบตอนนี้ (ยกมา = 0) แล้วตรวจซ้ำใน repository หลังรู้ยอดยกมาจริง
	if msg := credit.ValidateTerms(termsOf(req.DepositMin, req.PackagePrice, req.CreditAmount), decimal.Zero); msg != "" {
		return nil, invalid("%s", msg)
	}

	payments := make([]models.Payment, 0, len(req.Payments))
	for i, p := range req.Payments {
		payment, err := newPayment(fmt.Sprintf("payments[%d]", i), p)
		if err != nil {
			return nil, err
		}
		payments = append(payments, payment)
	}

	creditType := "course"
	plan := creditPlan{
		order: models.Order{
			CustomerID: req.CustomerID,
			BranchID:   *user.BranchID,
			EmployeeID: &req.EmployeeID,
			OrderDate:  today,
		},
		item: models.OrderItem{
			ItemType:     "credit",
			Qty:          1,
			UnitPrice:    req.PackagePrice,
			CreditType:   &creditType,
			CreditAmount: decimal.NewNullDecimal(req.CreditAmount),
			DepositMin:   decimal.NewNullDecimal(req.DepositMin),
			ExpiresAt:    expires,
		},
		fromOrder: from,
		courseIDs: req.CourseIDs,
		sellerIDs: req.SellerIDs,
		payments:  payments,
	}
	if err := s.repository.CreateCredit(ctx, now.Format("0601"), &plan); err != nil {
		return nil, err
	}
	return s.GetByID(ctx, user, plan.order.ID)
}

// UpdateCreditTerms แก้มัดจำ / ยอดตั้งต้น / วงเงิน · ตัวเลขคิดใหม่จากยอดจ่ายจริงเอง · บันทึกประวัติ (สาขา)
func (s *service) UpdateCreditTerms(ctx context.Context, user *currentuser.CurrentUser, orderID string, req UpdateCreditTerms) (*OrderDetail, error) {
	if user.Role != "branch" || user.BranchID == nil {
		return nil, ErrBranchOnly
	}
	if !uuidPattern.MatchString(orderID) {
		return nil, ErrNotFound
	}
	if err := s.repository.UpdateCreditTerms(ctx, *user.BranchID, orderID, termsOf(req.DepositMin, req.PackagePrice, req.CreditAmount)); err != nil {
		return nil, err
	}
	return s.GetByID(ctx, user, orderID)
}

// DeleteCredit ลบบิลวงเงิน (ยกเลิกอัพ) ได้เฉพาะตอนยังไม่มีการจ่ายและยังไม่มีการใช้ ครบทั้ง 2 ข้อ
// บิลคอร์สเดิม (ถ้าอัพมา) กลับมาใช้ได้เอง เพราะไม่มีบิลชี้ไปแล้ว
func (s *service) DeleteCredit(ctx context.Context, user *currentuser.CurrentUser, orderID string) error {
	if user.Role != "branch" || user.BranchID == nil {
		return ErrBranchOnly
	}
	if !uuidPattern.MatchString(orderID) {
		return ErrNotFound
	}
	return s.repository.DeleteCredit(ctx, *user.BranchID, orderID)
}

func termsOf(dep, pkg, cr decimal.Decimal) credit.Terms {
	return credit.Terms{DepositMin: dep, PackagePrice: pkg, CreditAmount: cr}
}
