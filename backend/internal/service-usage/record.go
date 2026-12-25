package serviceusage

import (
	"context"
	"errors"
	"fmt"
	"time"

	"backend/internal/credit"
	"backend/internal/currentuser"
	"backend/internal/models"
	_package "backend/package"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrBranchOnly       = _package.NewAppError("Not allowed", _package.CodeForbidden, "only branch users can record course usage") // 403
	errOrderItemMissing = _package.NewAppError("Course not found", _package.CodeNotFound, "order item not found or not a course")  // 404
	errRequestConflict  = _package.NewAppError("Request conflict", _package.CodeConflict, "request_id was already used for another order item")
)

func badRequest(format string, args ...any) error {
	return _package.NewAppError("Invalid request", _package.CodeValidation, fmt.Sprintf(format, args...))
}

// RecordUsage POST /api/course-usages: เช็กสิทธิ์ + รูปแบบ (ไม่แตะ DB) แล้วให้ repository ทำทั้งหมดใน tx เดียว
func (s *service) RecordUsage(ctx context.Context, user *currentuser.CurrentUser, req RecordUsageRequest) (UsageResult, error) {
	if user == nil || user.Role != "branch" || user.BranchID == nil {
		return UsageResult{}, ErrBranchOnly
	}
	if err := validateRecord(req); err != nil {
		return UsageResult{}, err
	}
	return s.repo.RecordUsage(ctx, *user.BranchID, req)
}

func validateRecord(req RecordUsageRequest) error {
	if !uuidPattern.MatchString(req.OrderItemID) {
		return badRequest("order_item_id must be a UUID")
	}
	if !uuidPattern.MatchString(req.RequestID) {
		return badRequest("request_id must be a UUID")
	}
	if req.CourseID != nil && !uuidPattern.MatchString(*req.CourseID) {
		return badRequest("course_id must be a UUID")
	}
	switch req.CommissionMode {
	case ModeEach, ModeSplit, ModeCustom:
	default:
		return badRequest("commission_mode must be one of each, split, custom")
	}
	if len(req.Staff) < 1 || len(req.Staff) > maxStaff {
		return badRequest("staff must have 1-%d people", maxStaff)
	}
	seen := map[string]bool{}
	for i, st := range req.Staff {
		if !uuidPattern.MatchString(st.EmployeeID) {
			return badRequest("staff[%d]: employee_id must be a UUID", i)
		}
		if seen[st.EmployeeID] {
			return badRequest("staff[%d]: duplicate employee_id", i)
		}
		seen[st.EmployeeID] = true

		if req.CommissionMode != ModeCustom {
			if st.Commission != nil {
				return badRequest("staff[%d]: commission is only allowed with commission_mode custom", i)
			}
			continue
		}
		if st.Commission == nil {
			return badRequest("staff[%d]: commission is required with commission_mode custom", i)
		}
		if st.Commission.IsNegative() {
			return badRequest("staff[%d]: commission must be >= 0", i)
		}
		if !st.Commission.Equal(st.Commission.Truncate(2)) {
			return badRequest("staff[%d]: commission must have at most 2 decimal places", i)
		}
	}
	return nil
}

// computeCommissions คิดค่ามือจาก service_comm (c) ของคอร์ส
func computeCommissions(mode string, staff []RecordStaffInput, c decimal.Decimal) ([]decimal.Decimal, error) {
	n := len(staff)
	out := make([]decimal.Decimal, n)
	switch mode {
	case ModeEach:
		for i := range out {
			out[i] = c
		}
	case ModeSplit:
		// ปัดลง 2 ตำแหน่ง เศษที่เหลือไปคนแรก ผลรวมจึงเท่ากับ c พอดี
		share := c.Div(decimal.NewFromInt(int64(n))).Truncate(2)
		for i := range out {
			out[i] = share
		}
		out[0] = c.Sub(share.Mul(decimal.NewFromInt(int64(n - 1))))
	case ModeCustom:
		sum := decimal.Zero
		for i, st := range staff {
			out[i] = *st.Commission
			sum = sum.Add(*st.Commission)
		}
		if !sum.Equal(c) {
			return nil, badRequest("commission total %s must equal course service_comm %s", sum.StringFixed(2), c.StringFixed(2))
		}
	}
	return out, nil
}

// RecordUsage ทำด่านทั้งหมดใน tx เดียว ตามลำดับ (ห้ามสลับ)
func (r *repository) RecordUsage(ctx context.Context, branchID string, req RecordUsageRequest) (UsageResult, error) {
	var result UsageResult
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 1. ล็อกรายการคอร์ส/วงเงิน: คำขอของรายการเดียวกันต้องรอคิว (กันเปิด 2 แท็บแล้วใช้เกิน)
		var item models.OrderItem
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND item_type IN ?", req.OrderItemID, []string{"course", "credit"}).
			Take(&item).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errOrderItemMissing
		}
		if err != nil {
			return fmt.Errorf("lock order item: %w", err)
		}

		// 2. หลังล็อก: รหัสคำขอเดิมที่ commit แล้ว → คืนผลเดิม (เช็กก่อนล็อกไม่ได้ ดู comment ใน spec)
		var prev models.ServiceUsage
		err = tx.Where("request_id = ?", req.RequestID).Take(&prev).Error
		if err == nil {
			if prev.OrderItemID != item.ID {
				return errRequestConflict
			}
			result, err = r.replay(tx, item, prev.ID)
			return err
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("find request_id: %w", err)
		}

		// 3. หมดอายุ: expires_at เป็น DATE วันนั้นเองยังใช้ได้ · NULL = ไม่หมดอายุ
		today := time.Now().In(bangkok).Format(time.DateOnly)
		if item.ExpiresAt != nil && item.ExpiresAt.Format(time.DateOnly) < today {
			if item.ItemType == "credit" {
				return badRequest("credit expired")
			}
			return badRequest("course expired")
		}

		// 4–5. ตามชนิดรายการ: คอร์ส = ครั้งคงเหลือ + จ่ายครบ · วงเงิน = คอร์สที่ตกลง + ยอดพอ
		var check usageCheck
		if item.ItemType == "credit" {
			check, err = checkCredit(tx, item, branchID, req.CourseID)
		} else {
			check, err = checkCourse(tx, item, req.CourseID)
		}
		if err != nil {
			return err
		}

		// 6. พนักงาน: โหลดทีเดียว ต้องมีจริง active และอยู่สาขาผู้ใช้
		ids := make([]string, len(req.Staff))
		for i, st := range req.Staff {
			ids[i] = st.EmployeeID
		}
		var emps []models.Employee
		if err := tx.Where("id IN ?", ids).Find(&emps).Error; err != nil {
			return fmt.Errorf("load employees: %w", err)
		}
		byID := map[string]models.Employee{}
		for _, e := range emps {
			byID[e.ID] = e
		}
		for i, id := range ids {
			e, ok := byID[id]
			switch {
			case !ok:
				return badRequest("staff[%d]: employee not found", i)
			case !e.IsActive:
				return badRequest("staff[%d]: employee is not active", i)
			case e.BranchID != branchID:
				return badRequest("staff[%d]: employee is not in your branch", i)
			}
		}

		// 7. ค่ามือจาก courses.service_comm (คอร์สที่ถูกลบภายหลังยังใช้ต่อได้)
		var course models.Course
		if err := tx.Unscoped().Select("id", "service_comm").Take(&course, "id = ?", check.courseID).Error; err != nil {
			return fmt.Errorf("load course: %w", err)
		}
		commissions, err := computeCommissions(req.CommissionMode, req.Staff, course.ServiceComm)
		if err != nil {
			return err
		}

		// 8. บันทึกการใช้ (คอร์ส: course_id / price_charged = NULL · วงเงิน: คอร์สที่ใช้ + ราคาที่หัก)
		requestID := req.RequestID
		usage := models.ServiceUsage{
			OrderItemID:  item.ID,
			CourseID:     check.usageCourseID,
			PriceCharged: check.priceCharged,
			BranchID:     branchID,
			RequestID:    &requestID,
			Note:         req.Note,
			UsedAt:       time.Now(),
		}
		if err := tx.Omit(clause.Associations).Create(&usage).Error; err != nil {
			if errors.Is(err, gorm.ErrDuplicatedKey) {
				// รหัสเดิมคนละรายการที่มาพร้อมกัน: tx นี้ใช้ต่อไม่ได้แล้ว คืน 409 ทันที (Transaction จะ rollback)
				return errRequestConflict
			}
			return fmt.Errorf("insert service usage: %w", err)
		}

		// 9. ค่ามือรายคน
		staff := make([]models.UsageStaff, len(ids))
		result.Staff = make([]StaffCommission, len(ids))
		for i, id := range ids {
			staff[i] = models.UsageStaff{UsageID: usage.ID, EmployeeID: id, Commission: commissions[i]}
			result.Staff[i] = StaffCommission{EmployeeID: id, Commission: commissions[i]}
		}
		if err := tx.Omit(clause.Associations).Create(&staff).Error; err != nil {
			return fmt.Errorf("insert usage staff: %w", err)
		}

		// 10. ตัดสต็อก ล้ม = rollback ทั้งหมด
		warnings, err := r.deductor.DeductForUsage(tx, UsageDeduction{
			UsageID: usage.ID, CourseID: check.courseID, BranchID: branchID, EmployeeID: ids[0],
		})
		if err != nil {
			return fmt.Errorf("deduct stock: %w", err)
		}
		if warnings == nil {
			warnings = []ContainerWarning{}
		}

		result.UsageID = usage.ID
		result.OrderItemID = item.ID
		result.Remaining = check.remaining
		if check.available != nil {
			left := check.available.Sub(check.priceCharged.Decimal)
			result.CreditAvailable = &left
		}
		result.Warnings = warnings
		return nil
	})
	if err != nil {
		return UsageResult{}, err
	}
	return result, nil
}

func countUsed(tx *gorm.DB, itemID string) (int, error) {
	var used int64
	if err := tx.Model(&models.ServiceUsage{}).Where("order_item_id = ?", itemID).Count(&used).Error; err != nil {
		return 0, fmt.Errorf("count usages: %w", err)
	}
	return int(used), nil
}

// replay สร้างผลของคำขอเดิมจาก DB (warnings ไม่ได้เก็บไว้ จึงเป็น [])
func (r *repository) replay(tx *gorm.DB, item models.OrderItem, usageID string) (UsageResult, error) {
	used, err := countUsed(tx, item.ID)
	if err != nil {
		return UsageResult{}, err
	}
	var available *decimal.Decimal
	if item.ItemType == "credit" {
		sum, err := creditSummary(tx, item)
		if err != nil {
			return UsageResult{}, err
		}
		available, used = &sum.Available, 0
	}
	var rows []models.UsageStaff
	if err := tx.Where("usage_id = ?", usageID).Order("commission DESC, employee_id").Find(&rows).Error; err != nil {
		return UsageResult{}, fmt.Errorf("load usage staff: %w", err)
	}
	staff := make([]StaffCommission, len(rows))
	for i, s := range rows {
		staff[i] = StaffCommission{EmployeeID: s.EmployeeID, Commission: s.Commission}
	}
	total := 0
	if item.TotalSession != nil {
		total = *item.TotalSession
	}
	return UsageResult{
		UsageID:         usageID,
		OrderItemID:     item.ID,
		Remaining:       total - used,
		CreditAvailable: available,
		Staff:           staff,
		Warnings:        []ContainerWarning{},
		Replayed:        true,
	}, nil
}

// usageCheck = ผลด่านที่ 4–5: คอร์สที่ใช้จริง + ค่าที่ต้องบันทึก
type usageCheck struct {
	courseID      string              // คอร์สที่ทำบริการ (ค่ามือ + ตัดสต็อก)
	usageCourseID *string             // service_usages.course_id (วงเงินเท่านั้น)
	priceCharged  decimal.NullDecimal // service_usages.price_charged (วงเงินเท่านั้น)
	remaining     int                 // คอร์ส: ครั้งที่เหลือหลังบันทึก · วงเงิน: 0
	available     *decimal.Decimal    // วงเงิน: ใช้ได้ก่อนบันทึก
}

// checkCourse คอร์สปกติ: บิลยังไม่ถูกอัพ · มีครั้งเหลือ · บิลจ่ายครบ
func checkCourse(tx *gorm.DB, item models.OrderItem, courseID *string) (usageCheck, error) {
	if courseID != nil {
		return usageCheck{}, badRequest("course_id is only for credit items")
	}
	if item.CourseID == nil {
		return usageCheck{}, fmt.Errorf("order item %s has no course_id", item.ID)
	}
	// บิลที่อัพเป็นวงเงินแล้วหยุดใช้ (ครั้งที่เหลือแปลงเป็นยอดยกมาไปแล้ว)
	// การอัพล็อกบรรทัดนี้ก่อนคิดยอด · เราถือล็อกอยู่ จึงเห็นผลการอัพที่ commit แล้วเสมอ
	var upgraded int64
	if err := tx.Model(&models.OrderItem{}).Where("upgraded_from_order_id = ?", item.OrderID).Count(&upgraded).Error; err != nil {
		return usageCheck{}, fmt.Errorf("check upgraded: %w", err)
	}
	if upgraded > 0 {
		return usageCheck{}, badRequest("order was upgraded to credit")
	}

	used, err := countUsed(tx, item.ID)
	if err != nil {
		return usageCheck{}, err
	}
	total := 0
	if item.TotalSession != nil {
		total = *item.TotalSession
	}
	if used >= total {
		return usageCheck{}, badRequest("no sessions left")
	}

	var outstanding decimal.Decimal
	err = tx.Raw(`SELECT
		(SELECT COALESCE(SUM(qty * unit_price - discount - carry_over), 0) FROM order_items WHERE order_id = @o) -
		(SELECT COALESCE(SUM(amount), 0) FROM payments WHERE order_id = @o)`,
		map[string]any{"o": item.OrderID}).Scan(&outstanding).Error
	if err != nil {
		return usageCheck{}, fmt.Errorf("outstanding: %w", err)
	}
	if outstanding.IsPositive() {
		return usageCheck{}, badRequest("order not fully paid: outstanding %s", outstanding.StringFixed(2))
	}
	return usageCheck{courseID: *item.CourseID, remaining: total - used - 1}, nil
}

// checkCredit วงเงิน: สาขาที่ขายเท่านั้น · คอร์สอยู่ในรายการที่ตกลง · ถึงมัดจำ · ราคาคอร์ส ≤ ใช้ได้อีก
// ราคาที่หัก = ราคาคอร์สปัจจุบัน (server กำหนด ไม่รับจาก client)
func checkCredit(tx *gorm.DB, item models.OrderItem, branchID string, courseID *string) (usageCheck, error) {
	if courseID == nil {
		return usageCheck{}, badRequest("course_id is required for credit items")
	}
	var order models.Order
	if err := tx.Select("id", "branch_id").Take(&order, "id = ?", item.OrderID).Error; err != nil {
		return usageCheck{}, fmt.Errorf("load order: %w", err)
	}
	if order.BranchID != branchID {
		return usageCheck{}, badRequest("credit can be used only at the branch that sold it")
	}
	var allowed int64
	if err := tx.Model(&models.CreditAllowedCourse{}).
		Where("order_item_id = ? AND course_id = ?", item.ID, *courseID).Count(&allowed).Error; err != nil {
		return usageCheck{}, fmt.Errorf("check allowed course: %w", err)
	}
	if allowed == 0 {
		return usageCheck{}, badRequest("this course is not allowed for this credit")
	}
	var course models.Course
	if err := tx.Unscoped().Select("id", "price").Take(&course, "id = ?", *courseID).Error; err != nil {
		return usageCheck{}, fmt.Errorf("load course: %w", err)
	}

	sum, err := creditSummary(tx, item)
	if err != nil {
		return usageCheck{}, err
	}
	if sum.Status == credit.StatusBelowDeposit {
		return usageCheck{}, badRequest("credit deposit not reached: pay %s more", sum.ToDeposit.StringFixed(2))
	}
	if course.Price.GreaterThan(sum.Available) {
		return usageCheck{}, badRequest("credit not enough: available %s, course price %s", sum.Available.StringFixed(2), course.Price.StringFixed(2))
	}
	id := *courseID
	return usageCheck{
		courseID: id, usageCourseID: &id,
		priceCharged: decimal.NewNullDecimal(course.Price),
		available:    &sum.Available,
	}, nil
}

// creditSummary ตัวเลขวงเงินจากประวัติ (สูตรใน package credit · ต้องถือล็อกบรรทัดอยู่จึงจะเชื่อได้)
func creditSummary(tx *gorm.DB, item models.OrderItem) (credit.Summary, error) {
	var payments, used decimal.Decimal
	if err := tx.Model(&models.Payment{}).Where("order_id = ?", item.OrderID).
		Select("COALESCE(SUM(amount), 0)").Scan(&payments).Error; err != nil {
		return credit.Summary{}, fmt.Errorf("credit payments: %w", err)
	}
	if err := tx.Model(&models.ServiceUsage{}).Where("order_item_id = ?", item.ID).
		Select("COALESCE(SUM(price_charged), 0)").Scan(&used).Error; err != nil {
		return credit.Summary{}, fmt.Errorf("credit used: %w", err)
	}
	t := credit.Terms{DepositMin: item.DepositMin.Decimal, PackagePrice: item.UnitPrice, CreditAmount: item.CreditAmount.Decimal}
	return credit.Compute(t, item.CarryOver, payments, used), nil
}
