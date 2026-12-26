package order

import (
	"context"
	"errors"
	"time"

	"backend/internal/credit"
	"backend/internal/models"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ลำดับล็อก (กัน deadlock): บิล (orders) ก่อน แล้วค่อยบรรทัดในบิล (order_items) เรียงตาม id
// การใช้คอร์ส/วงเงิน (service-usage) ล็อกแค่บรรทัด · การจ่าย (AddPayment) ล็อกแค่บิล → ไม่มีวงล็อกสลับกัน

// CreateCredit สร้างบิลวงเงิน 1 ใบ (ถ้าอัพ: ล็อกบิลเดิม คิดยอดยกมา แล้วผูกลิงก์) ใน tx เดียว
func (r *repository) CreateCredit(ctx context.Context, yymm string, p *creditPlan) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if p.fromOrder != nil {
			carry, customerID, err := carryOverFrom(tx, *p.fromOrder, p.order.BranchID)
			if err != nil {
				return err
			}
			if p.order.CustomerID != "" && p.order.CustomerID != customerID {
				return invalid("customer_id does not match the order being upgraded")
			}
			p.order.CustomerID = customerID
			p.item.CarryOver = carry
			p.item.UpgradedFromOrderID = p.fromOrder
		}

		// ตรวจเงื่อนไขซ้ำเมื่อรู้ยอดยกมาจริง + การจ่ายห้ามเกินยอดบิล (ยอดตั้งต้น − ยกมา)
		terms := termsOf(p.item.DepositMin.Decimal, p.item.UnitPrice, p.item.CreditAmount.Decimal)
		if msg := credit.ValidateTerms(terms, p.item.CarryOver); msg != "" {
			return invalid("%s", msg)
		}
		total := lineTotal(p.item)
		paid := decimal.Zero
		for _, pm := range p.payments {
			paid = paid.Add(pm.Amount)
		}
		if paid.GreaterThan(total) {
			return invalid("total payments %s exceed order total %s", paid.StringFixed(2), total.StringFixed(2))
		}

		no, err := nextOrderNo(tx, p.order.BranchID, yymm)
		if err != nil {
			return err
		}
		p.order.OrderNo = no
		if err := tx.Create(&p.order).Error; err != nil {
			return err
		}

		p.item.OrderID, p.item.LineNo = p.order.ID, 1
		if err := tx.Omit(clause.Associations).Create(&p.item).Error; err != nil {
			if errors.Is(err, gorm.ErrDuplicatedKey) {
				return invalid("order was already upgraded") // อัพบิลเดิมพร้อมกัน 2 คำขอ (unique)
			}
			return err
		}

		allowed := make([]models.CreditAllowedCourse, len(p.courseIDs))
		for i, id := range p.courseIDs {
			allowed[i] = models.CreditAllowedCourse{OrderItemID: p.item.ID, CourseID: id}
		}
		if err := tx.Omit(clause.Associations).Create(&allowed).Error; err != nil {
			return err
		}

		sellers := make([]models.OrderItemSeller, len(p.sellerIDs))
		for i, id := range p.sellerIDs {
			sellers[i] = models.OrderItemSeller{OrderItemID: p.item.ID, EmployeeID: id, Commission: decimal.Zero}
		}
		if err := tx.Omit(clause.Associations).Create(&sellers).Error; err != nil {
			return err
		}

		if len(p.payments) > 0 {
			for i := range p.payments {
				p.payments[i].OrderID = p.order.ID
			}
			if err := tx.Create(&p.payments).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// carryOverFrom ล็อกบิลคอร์สเดิม แล้วคิดยอดยกมา
//
//	ยกมา = จ่ายจริงทั้งบิล − ค่าสินค้าในบิล − มูลค่าคอร์สที่ใช้ไป
//	มูลค่าที่ใช้ไปของคอร์ส 1 บรรทัด = ยอดบรรทัด × ครั้งที่ใช้ ÷ ครั้งทั้งหมด (ปัด 2 ตำแหน่ง)
//
// กติกา: บิลสาขาตัวเอง · ยังไม่เคยอัพ · ไม่ใช่บิลวงเงิน · มีคอร์ส · ค่าสินค้าต้องจ่ายครบก่อน
func carryOverFrom(tx *gorm.DB, orderID, branchID string) (decimal.Decimal, string, error) {
	var order models.Order
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, "id = ?", orderID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && order.BranchID != branchID) {
		return decimal.Zero, "", ErrNotFound
	}
	if err != nil {
		return decimal.Zero, "", err
	}
	if up, err := upgradedTo(tx, orderID); err != nil {
		return decimal.Zero, "", err
	} else if up != nil {
		return decimal.Zero, "", invalid("order was already upgraded")
	}

	// ล็อกทุกบรรทัด (ล็อกเดียวกับที่การใช้คอร์สใช้) → ระหว่างคิดยอด ไม่มีใครใช้คอร์สของบิลนี้แทรกได้
	var items []models.OrderItem
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("order_id = ?", orderID).Order("id").Find(&items).Error; err != nil {
		return decimal.Zero, "", err
	}

	stockValue, usedValue := decimal.Zero, decimal.Zero
	hasCourse := false
	for _, it := range items {
		switch it.ItemType {
		case "credit":
			return decimal.Zero, "", invalid("credit orders cannot be upgraded")
		case "stock":
			stockValue = stockValue.Add(lineTotal(it))
		case "course":
			hasCourse = true
			var used int64
			if err := tx.Model(&models.ServiceUsage{}).Where("order_item_id = ?", it.ID).Count(&used).Error; err != nil {
				return decimal.Zero, "", err
			}
			line := lineTotal(it)
			sessions := 0
			if it.TotalSession != nil {
				sessions = *it.TotalSession
			}
			if sessions <= 0 || int(used) >= sessions {
				usedValue = usedValue.Add(line)
			} else {
				usedValue = usedValue.Add(line.Mul(decimal.NewFromInt(used)).Div(decimal.NewFromInt(int64(sessions))).Round(2))
			}
		}
	}
	if !hasCourse {
		return decimal.Zero, "", invalid("order has no course to upgrade")
	}

	var paid decimal.Decimal
	if err := tx.Model(&models.Payment{}).Where("order_id = ?", orderID).
		Select("COALESCE(SUM(amount), 0)").Scan(&paid).Error; err != nil {
		return decimal.Zero, "", err
	}
	if paid.LessThan(stockValue) {
		return decimal.Zero, "", invalid("pay for the products in this order first: %s left", stockValue.Sub(paid).StringFixed(2))
	}
	carry := paid.Sub(stockValue).Sub(usedValue)
	if carry.IsNegative() {
		// กฎร้าน: ใช้บริการเกินยอดที่จ่ายไม่ได้ (ใช้คอร์สต้องจ่ายครบก่อน) จึงไม่ควรเกิด
		return decimal.Zero, "", invalid("usage exceeds payments in this order")
	}
	return carry, order.CustomerID, nil
}

// lockCredit ล็อกบิลแล้วล็อกบรรทัดวงเงินของบิลนั้น · บิลสาขาอื่น/ไม่มีบิล → 404 · ไม่ใช่บิลวงเงิน → 400
func lockCredit(tx *gorm.DB, branchID, orderID string) (models.OrderItem, error) {
	var order models.Order
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, "id = ?", orderID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && order.BranchID != branchID) {
		return models.OrderItem{}, ErrNotFound
	}
	if err != nil {
		return models.OrderItem{}, err
	}
	var item models.OrderItem
	err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("order_id = ? AND item_type = ?", orderID, "credit").Take(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return models.OrderItem{}, invalid("not a credit order")
	}
	return item, err
}

// UpdateCreditTerms แก้เงื่อนไขใต้ล็อก แล้วบันทึกประวัติ (ค่าเก่า → ใหม่ · สาขา) · ไม่เปลี่ยน = ไม่บันทึก
func (r *repository) UpdateCreditTerms(ctx context.Context, branchID, orderID string, t credit.Terms) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		item, err := lockCredit(tx, branchID, orderID)
		if err != nil {
			return err
		}
		if msg := credit.ValidateTerms(t, item.CarryOver); msg != "" {
			return invalid("%s", msg)
		}
		old := termsOf(item.DepositMin.Decimal, item.UnitPrice, item.CreditAmount.Decimal)
		if old.DepositMin.Equal(t.DepositMin) && old.PackagePrice.Equal(t.PackagePrice) && old.CreditAmount.Equal(t.CreditAmount) {
			return nil
		}
		if err := tx.Model(&models.OrderItem{}).Where("id = ?", item.ID).Updates(map[string]any{
			"deposit_min": t.DepositMin, "unit_price": t.PackagePrice, "credit_amount": t.CreditAmount,
		}).Error; err != nil {
			return err
		}
		return tx.Create(&models.CreditTermChange{
			OrderItemID: item.ID, BranchID: branchID,
			OldDepositMin: old.DepositMin, NewDepositMin: t.DepositMin,
			OldPackagePrice: old.PackagePrice, NewPackagePrice: t.PackagePrice,
			OldCreditAmount: old.CreditAmount, NewCreditAmount: t.CreditAmount,
		}).Error
	})
}

// DeleteCredit ลบบิลวงเงินทั้งใบ ได้เมื่อ ไม่มีการจ่าย และ ไม่มีการใช้ (ตรวจใต้ล็อก)
func (r *repository) DeleteCredit(ctx context.Context, branchID, orderID string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		item, err := lockCredit(tx, branchID, orderID)
		if err != nil {
			return err
		}
		var payments, usages int64
		if err := tx.Model(&models.Payment{}).Where("order_id = ?", orderID).Count(&payments).Error; err != nil {
			return err
		}
		if err := tx.Model(&models.ServiceUsage{}).Where("order_item_id = ?", item.ID).Count(&usages).Error; err != nil {
			return err
		}
		if payments > 0 || usages > 0 {
			return invalid("credit order can be deleted only when it has no payments and no usages")
		}
		// credit_allowed_courses / credit_term_changes ลบตามด้วย ON DELETE CASCADE
		if err := tx.Where("order_item_id = ?", item.ID).Delete(&models.OrderItemSeller{}).Error; err != nil {
			return err
		}
		if err := tx.Delete(&models.OrderItem{}, "id = ?", item.ID).Error; err != nil {
			return err
		}
		return tx.Delete(&models.Order{}, "id = ?", orderID).Error
	})
}

// upgradedTo บิลวงเงินที่อัพไปจากบิลนี้ (nil = ยังไม่อัพ)
func upgradedTo(db *gorm.DB, orderID string) (*OrderRef, error) {
	var refs []OrderRef
	err := db.Table("order_items oi").Joins("JOIN orders o ON o.id = oi.order_id").
		Where("oi.upgraded_from_order_id = ?", orderID).
		Select("o.id, o.order_no").Limit(1).Scan(&refs).Error
	if err != nil || len(refs) == 0 {
		return nil, err
	}
	return &refs[0], nil
}

// CreditExtras ข้อมูลเสริมของรายละเอียดบิล: ลิงก์ไปบิลที่อัพไปแล้ว + ก้อนวงเงิน (ถ้าเป็นบิลวงเงิน)
func (r *repository) CreditExtras(ctx context.Context, orderID string, items []models.OrderItem, payments decimal.Decimal) (*OrderRef, *CreditInfo, error) {
	db := r.db.WithContext(ctx)
	up, err := upgradedTo(db, orderID)
	if err != nil {
		return nil, nil, err
	}

	var item *models.OrderItem
	for i := range items {
		if items[i].ItemType == "credit" {
			item = &items[i]
		}
	}
	if item == nil {
		return up, nil, nil
	}

	var used decimal.Decimal
	if err := db.Model(&models.ServiceUsage{}).Where("order_item_id = ?", item.ID).
		Select("COALESCE(SUM(price_charged), 0)").Scan(&used).Error; err != nil {
		return nil, nil, err
	}
	info := &CreditInfo{
		OrderItemID:    item.ID,
		Summary:        credit.Compute(termsOf(item.DepositMin.Decimal, item.UnitPrice, item.CreditAmount.Decimal), item.CarryOver, payments, used),
		ExpiresAt:      item.ExpiresAt,
		AllowedCourses: []CourseRef{},
		TermChanges:    []models.CreditTermChange{},
	}
	if item.ExpiresAt != nil {
		info.Expired = item.ExpiresAt.Format(time.DateOnly) < time.Now().In(bangkok).Format(time.DateOnly)
	}
	if item.UpgradedFromOrderID != nil {
		var ref OrderRef
		if err := db.Table("orders").Select("id, order_no").Where("id = ?", *item.UpgradedFromOrderID).Scan(&ref).Error; err != nil {
			return nil, nil, err
		}
		info.UpgradedFrom = &ref
	}
	if err := db.Table("credit_allowed_courses a").Joins("JOIN courses c ON c.id = a.course_id").
		Where("a.order_item_id = ?", item.ID).Order("c.name").
		Select("c.id, c.name, c.price").Scan(&info.AllowedCourses).Error; err != nil {
		return nil, nil, err
	}
	if err := db.Where("order_item_id = ?", item.ID).Order("changed_at DESC").Find(&info.TermChanges).Error; err != nil {
		return nil, nil, err
	}
	return up, info, nil
}
