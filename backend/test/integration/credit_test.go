//go:build integration

package integration

import (
	"strings"
	"sync"
	"testing"

	"backend/internal/credit"
	"backend/internal/currentuser"
	"backend/internal/models"
	"backend/internal/order"
	serviceusage "backend/internal/service-usage"
	_package "backend/package"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// ---------- #61 วงเงินเครดิต VIP + อัพคอร์ส ----------
// ตัวเลขตามเรื่องคุณแนนที่ตกลงกับร้าน: คอร์ส 10,000 / 10 ครั้ง จ่ายครบ ใช้ไป 3 → ยกมา 7,000
// แพ็กเกจ มัดจำ 20,000 · ยอดตั้งต้น 50,000 · วงเงิน 100,000

func money(v int64) decimal.Decimal { return decimal.NewFromInt(v) }

type creditEnv struct {
	tx       *gorm.DB
	branch   models.Branch
	user     *currentuser.CurrentUser
	emp      models.Employee
	customer models.Customer
	course   models.Course // ราคา 2,500 ค่ามือ 0
	orders   order.Service
	usages   serviceusage.Service
}

func newCreditEnv(t *testing.T, tx *gorm.DB) creditEnv {
	t.Helper()
	e := creditEnv{tx: tx, branch: mkBranch(t, tx), customer: mkCustomer(t, tx)}
	e.user = &currentuser.CurrentUser{ID: "u-" + tag(), Role: "branch", BranchID: &e.branch.ID}
	e.emp = mkEmployee(t, tx, e.branch.ID, "TP")
	e.course = mkCourse(t, tx, uniqueName("itest-credit-course"))
	require.NoError(t, tx.Model(&e.course).Update("price", 2500).Error)
	e.course.Price = money(2500)
	e.orders = order.NewService(order.NewRepository(tx))
	e.usages = serviceusage.NewService(serviceusage.NewRepository(tx, serviceusage.NoopDeductor{}))
	return e
}

// oldBill บิลคอร์สเดิม: ราคา price / sessions ครั้ง จ่าย paid ใช้ไป used ครั้ง (+ สินค้า stockPrice ถ้า > 0)
func (e creditEnv) oldBill(t *testing.T, price int64, sessions int, paid int64, used int, stockPrice int64) models.OrderItem {
	t.Helper()
	o := models.Order{OrderNo: "T" + tag(), CustomerID: e.customer.ID, BranchID: e.branch.ID, OrderDate: bangkokDay(-10)}
	require.NoError(t, e.tx.Create(&o).Error)
	item := models.OrderItem{OrderID: o.ID, LineNo: 1, ItemType: "course", CourseID: &e.course.ID, Qty: 1,
		UnitPrice: money(price), TotalSession: &sessions}
	require.NoError(t, e.tx.Create(&item).Error)
	if stockPrice > 0 {
		st := mkStock(t, e.tx, uniqueName("itest-credit-stock"))
		require.NoError(t, e.tx.Create(&models.OrderItem{OrderID: o.ID, LineNo: 2, ItemType: "stock", StockID: &st.ID,
			Qty: 1, UnitPrice: money(stockPrice)}).Error)
	}
	if paid > 0 {
		require.NoError(t, e.tx.Create(&models.Payment{OrderID: o.ID, Amount: money(paid), Method: "cash"}).Error)
	}
	for i := 0; i < used; i++ {
		mkUsage(t, e.tx, item.ID, e.branch.ID, bangkokDay(-1), "")
	}
	return item
}

func (e creditEnv) upgradeReq(fromOrderID string) order.CreateCredit {
	from := fromOrderID
	req := e.directReq()
	req.CustomerID = ""
	req.FromOrderID = &from
	return req
}

func (e creditEnv) directReq() order.CreateCredit {
	return order.CreateCredit{
		CustomerID: e.customer.ID, EmployeeID: e.emp.ID,
		DepositMin: money(20000), PackagePrice: money(50000), CreditAmount: money(100000),
		CourseIDs: []string{e.course.ID}, SellerIDs: []string{e.emp.ID},
	}
}

func (e creditEnv) pay(t *testing.T, orderID string, amount int64) *order.OrderDetail {
	t.Helper()
	d, err := e.orders.AddPayment(ctx, e.user, orderID, order.CreatePayment{Method: "cash", Amount: money(amount)})
	require.NoError(t, err)
	return d
}

func (e creditEnv) use(itemID string, courseID *string) (serviceusage.UsageResult, error) {
	return e.usages.RecordUsage(ctx, e.user, serviceusage.RecordUsageRequest{
		OrderItemID: itemID, CourseID: courseID, RequestID: uuid.NewString(),
		CommissionMode: serviceusage.ModeEach, Staff: []serviceusage.RecordStaffInput{{EmployeeID: e.emp.ID}},
	})
}

func assertMoney(t *testing.T, want int64, got decimal.Decimal, msg string) {
	t.Helper()
	assert.True(t, got.Equal(money(want)), "%s: want %d got %s", msg, want, got.StringFixed(2))
}

// เรื่องคุณแนนครบทุกขั้น: อัพ → บิลเดิมหยุด → จ่ายถึงมัดจำ → ใช้วงเงิน → ผ่อนครบ
func TestCredit_UpgradeStory(t *testing.T) {
	tx := newTx(t)
	e := newCreditEnv(t, tx)
	old := e.oldBill(t, 10000, 10, 10000, 3, 0)

	// ขั้น 1–3: อัพ · ยกมา 7,000 · ยังไม่ถึงมัดจำ ต้องจ่ายอีก 13,000
	d, err := e.orders.CreateCredit(ctx, e.user, e.upgradeReq(old.OrderID))
	require.NoError(t, err)
	require.NotNil(t, d.Credit)
	assert.Equal(t, e.customer.ID, d.CustomerID, "ลูกค้ามาจากบิลเดิม")
	assertMoney(t, 7000, d.Credit.CarryOver, "carry_over")
	assert.Equal(t, credit.StatusBelowDeposit, d.Credit.Status)
	assertMoney(t, 13000, d.Credit.ToDeposit, "to_deposit")
	assertMoney(t, 43000, d.Outstanding, "ยอดบิล = 50,000 − ยกมา 7,000")
	require.NotNil(t, d.Credit.UpgradedFrom)
	assert.Equal(t, old.OrderID, d.Credit.UpgradedFrom.ID)
	require.Len(t, d.Credit.AllowedCourses, 1)
	itemID := d.Credit.OrderItemID

	// บิลเดิมหยุดทุกอย่าง: ใช้คอร์สไม่ได้ · จ่ายเพิ่มไม่ได้ · มีลิงก์ไปบิลใหม่ · หน้าลูกค้าบอกเหตุผล upgraded
	_, err = e.use(old.ID, nil)
	requireDetail(t, err, _package.CodeValidation, "order was upgraded")
	_, err = e.orders.AddPayment(ctx, e.user, old.OrderID, order.CreatePayment{Method: "cash", Amount: money(1)})
	requireDetail(t, err, _package.CodeValidation, "order was upgraded")
	oldDetail, err := e.orders.GetByID(ctx, e.user, old.OrderID)
	require.NoError(t, err)
	require.NotNil(t, oldDetail.UpgradedTo)
	assert.Equal(t, d.ID, oldDetail.UpgradedTo.ID)
	_, by := coursesByItem(t, e.usages, e.customer.ID)
	assert.Equal(t, serviceusage.ReasonUpgraded, by[old.ID].Reason)
	assert.False(t, by[old.ID].Usable)

	// อัพซ้ำไม่ได้
	_, err = e.orders.CreateCredit(ctx, e.user, e.upgradeReq(old.OrderID))
	requireDetail(t, err, _package.CodeValidation, "already upgraded")

	// ยังไม่ถึงมัดจำ → ใช้ไม่ได้
	_, err = e.use(itemID, &e.course.ID)
	requireDetail(t, err, _package.CodeValidation, "credit deposit not reached: pay 13000.00 more")

	// ขั้น 4: จ่าย 13,000 → ② ใช้ได้ 20,000 · ใช้คอร์ส 2,500 → เหลือ 17,500
	d = e.pay(t, d.ID, 13000)
	assert.Equal(t, credit.StatusPartial, d.Credit.Status)
	assertMoney(t, 20000, d.Credit.Available, "available")
	res, err := e.use(itemID, &e.course.ID)
	require.NoError(t, err)
	require.NotNil(t, res.CreditAvailable)
	assertMoney(t, 17500, *res.CreditAvailable, "credit_available หลังใช้")
	var u models.ServiceUsage
	require.NoError(t, tx.First(&u, "id = ?", res.UsageID).Error)
	assert.Equal(t, e.course.ID, *u.CourseID)
	assertMoney(t, 2500, u.PriceCharged.Decimal, "price_charged = ราคาคอร์ส")

	// ขั้น 5: ผ่อนครบ 30,000 → ③ วงเงินเต็ม 100,000 − 2,500
	d = e.pay(t, d.ID, 30000)
	assert.Equal(t, credit.StatusFull, d.Credit.Status)
	assertMoney(t, 97500, d.Credit.Available, "available เมื่อครบ")
	assert.Equal(t, "paid", d.Status)

	// จ่ายเกินยอดบิลไม่ได้
	_, err = e.orders.AddPayment(ctx, e.user, d.ID, order.CreatePayment{Method: "cash", Amount: money(1)})
	requireDetail(t, err, _package.CodeValidation, "exceeds outstanding")
}

// ยกมา: ยังไม่จ่าย = 0 · จ่ายแล้วไม่ใช้ = เต็ม · สินค้าในบิลต้องจ่ายก่อน และหักออกจากยกมา
func TestCredit_CarryOverRules(t *testing.T) {
	cases := []struct {
		name        string
		paid        int64
		used        int
		stock       int64
		carry       int64
		errContains string
	}{
		{"เปิดบิลยังไม่จ่าย", 0, 0, 0, 0, ""},
		{"จ่าย 10,000 ยังไม่ใช้", 10000, 0, 0, 10000, ""},
		{"จ่ายครบ ใช้ 3 ครั้ง", 10000, 3, 0, 7000, ""},
		{"มีสินค้า 1,500 จ่ายครบ ใช้ 3", 11500, 3, 1500, 7000, ""},
		{"มีสินค้า 1,500 ยังไม่จ่าย", 1000, 0, 1500, 0, "pay for the products in this order first: 500.00 left"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tx := newTx(t)
			e := newCreditEnv(t, tx)
			old := e.oldBill(t, 10000, 10, c.paid, c.used, c.stock)
			d, err := e.orders.CreateCredit(ctx, e.user, e.upgradeReq(old.OrderID))
			if c.errContains != "" {
				requireDetail(t, err, _package.CodeValidation, c.errContains)
				return
			}
			require.NoError(t, err)
			assertMoney(t, c.carry, d.Credit.CarryOver, "carry_over")
			assertMoney(t, 20000-c.carry, d.Credit.ToDeposit, "to_deposit")
		})
	}
}

func TestCredit_UpgradeRejections(t *testing.T) {
	t.Run("บิลสาขาอื่น 404", func(t *testing.T) {
		tx := newTx(t)
		e := newCreditEnv(t, tx)
		other := newCreditEnv(t, tx)
		old := other.oldBill(t, 10000, 10, 10000, 0, 0)
		_, err := e.orders.CreateCredit(ctx, e.user, e.upgradeReq(old.OrderID))
		requireAppCode(t, err, _package.CodeNotFound)
	})
	t.Run("admin ทำไม่ได้ 403", func(t *testing.T) {
		tx := newTx(t)
		e := newCreditEnv(t, tx)
		_, err := e.orders.CreateCredit(ctx, &currentuser.CurrentUser{ID: "a", Role: "admin"}, e.directReq())
		requireAppCode(t, err, _package.CodeForbidden)
	})
	t.Run("บิลวงเงินอัพไม่ได้", func(t *testing.T) {
		tx := newTx(t)
		e := newCreditEnv(t, tx)
		d, err := e.orders.CreateCredit(ctx, e.user, e.directReq())
		require.NoError(t, err)
		_, err = e.orders.CreateCredit(ctx, e.user, e.upgradeReq(d.ID))
		requireDetail(t, err, _package.CodeValidation, "credit orders cannot be upgraded")
	})
	t.Run("ยอดตั้งต้นต่ำกว่ายกมา", func(t *testing.T) {
		tx := newTx(t)
		e := newCreditEnv(t, tx)
		old := e.oldBill(t, 10000, 10, 10000, 0, 0)
		req := e.upgradeReq(old.OrderID)
		req.DepositMin, req.PackagePrice = money(5000), money(8000)
		_, err := e.orders.CreateCredit(ctx, e.user, req)
		requireDetail(t, err, _package.CodeValidation, "carry_over")
	})
	t.Run("ลูกค้าไม่ตรงบิลเดิม", func(t *testing.T) {
		tx := newTx(t)
		e := newCreditEnv(t, tx)
		old := e.oldBill(t, 10000, 10, 10000, 0, 0)
		req := e.upgradeReq(old.OrderID)
		req.CustomerID = mkCustomer(t, tx).ID
		_, err := e.orders.CreateCredit(ctx, e.user, req)
		requireDetail(t, err, _package.CodeValidation, "customer_id does not match")
	})
}

// ใช้วงเงิน: คอร์สนอกรายการ · สาขาอื่น · หมดอายุ · ยอดไม่พอ · ไม่ส่ง course_id
func TestCredit_UsageRules(t *testing.T) {
	setup := func(t *testing.T, paid int64) (creditEnv, string) {
		tx := newTx(t)
		e := newCreditEnv(t, tx)
		req := e.directReq()
		if paid > 0 {
			req.Payments = []order.CreatePayment{{Method: "cash", Amount: money(paid)}}
		}
		d, err := e.orders.CreateCredit(ctx, e.user, req)
		require.NoError(t, err)
		return e, d.Credit.OrderItemID
	}

	t.Run("คอร์สนอกรายการ", func(t *testing.T) {
		e, item := setup(t, 20000)
		other := mkCourse(t, e.tx, uniqueName("itest-other"))
		_, err := e.use(item, &other.ID)
		requireDetail(t, err, _package.CodeValidation, "not allowed for this credit")
	})
	t.Run("ไม่ส่ง course_id", func(t *testing.T) {
		e, item := setup(t, 20000)
		_, err := e.use(item, nil)
		requireDetail(t, err, _package.CodeValidation, "course_id is required")
	})
	t.Run("สาขาอื่นใช้ไม่ได้", func(t *testing.T) {
		e, item := setup(t, 20000)
		b := mkBranch(t, e.tx)
		e.user = &currentuser.CurrentUser{ID: "u2", Role: "branch", BranchID: &b.ID}
		e.emp = mkEmployee(t, e.tx, b.ID, "TP")
		_, err := e.use(item, &e.course.ID)
		requireDetail(t, err, _package.CodeValidation, "only at the branch that sold it")
	})
	t.Run("หมดอายุ", func(t *testing.T) {
		e, item := setup(t, 20000)
		require.NoError(t, e.tx.Model(&models.OrderItem{}).Where("id = ?", item).Update("expires_at", bangkokDay(-1)).Error)
		_, err := e.use(item, &e.course.ID)
		requireDetail(t, err, _package.CodeValidation, "credit expired")
	})
	t.Run("ยอดไม่พอ (ใช้ได้ไม่เกินยอดที่จ่าย)", func(t *testing.T) {
		e, item := setup(t, 20000)
		require.NoError(t, e.tx.Model(&models.Course{}).Where("id = ?", e.course.ID).Update("price", 20001).Error)
		_, err := e.use(item, &e.course.ID)
		requireDetail(t, err, _package.CodeValidation, "credit not enough: available 20000.00")
	})
	t.Run("คอร์สปกติห้ามส่ง course_id", func(t *testing.T) {
		tx := newTx(t)
		e := newCreditEnv(t, tx)
		old := e.oldBill(t, 10000, 10, 10000, 0, 0)
		_, err := e.use(old.ID, &e.course.ID)
		requireDetail(t, err, _package.CodeValidation, "course_id is only for credit items")
	})
}

// แก้เงื่อนไข: คิดจากยอดจ่ายจริง · ใช้เกิน → ระงับ · ลดต่ำกว่าที่จ่าย → ส้ม · ประวัติเก็บสาขา
func TestCredit_UpdateTerms(t *testing.T) {
	tx := newTx(t)
	e := newCreditEnv(t, tx)
	req := e.directReq()
	req.Payments = []order.CreatePayment{{Method: "cash", Amount: money(50000)}}
	d, err := e.orders.CreateCredit(ctx, e.user, req)
	require.NoError(t, err)
	// ใช้ไป 70,000 (ใส่ตรง ๆ แทนการกด 28 ครั้ง)
	require.NoError(t, tx.Create(&models.ServiceUsage{OrderItemID: d.Credit.OrderItemID, BranchID: e.branch.ID,
		CourseID: &e.course.ID, PriceCharged: decimal.NewNullDecimal(money(70000))}).Error)

	// 60k / 120k → ② ใช้เกินอยู่ 20,000 → ระงับใช้
	d, err = e.orders.UpdateCreditTerms(ctx, e.user, d.ID, order.UpdateCreditTerms{DepositMin: money(20000), PackagePrice: money(60000), CreditAmount: money(120000)})
	require.NoError(t, err)
	assert.Equal(t, credit.StatusPartial, d.Credit.Status)
	assertMoney(t, 0, d.Credit.Available, "available")
	assertMoney(t, 20000, d.Credit.Over, "over")
	_, err = e.use(d.Credit.OrderItemID, &e.course.ID)
	requireDetail(t, err, _package.CodeValidation, "credit not enough")

	// จ่ายอีก 10,000 → ③ เหลือ 120,000 − 70,000 = 50,000
	d = e.pay(t, d.ID, 10000)
	assert.Equal(t, credit.StatusFull, d.Credit.Status)
	assertMoney(t, 50000, d.Credit.Available, "available")

	// ลดยอดตั้งต้นเป็น 55,000 (ต่ำกว่าที่จ่าย 60,000) → ส้ม +5,000
	d, err = e.orders.UpdateCreditTerms(ctx, e.user, d.ID, order.UpdateCreditTerms{DepositMin: money(20000), PackagePrice: money(55000), CreditAmount: money(120000)})
	require.NoError(t, err)
	assertMoney(t, 5000, d.Credit.Surplus, "surplus")

	// ประวัติ 2 ครั้ง ใหม่ก่อน · เก็บสาขา
	require.Len(t, d.Credit.TermChanges, 2)
	assert.Equal(t, e.branch.ID, d.Credit.TermChanges[0].BranchID)
	assertMoney(t, 60000, d.Credit.TermChanges[0].OldPackagePrice, "old package")
	assertMoney(t, 55000, d.Credit.TermChanges[0].NewPackagePrice, "new package")

	// ส่งค่าเดิม = ไม่บันทึกเพิ่ม · ค่าผิดกติกา = 400
	d, err = e.orders.UpdateCreditTerms(ctx, e.user, d.ID, order.UpdateCreditTerms{DepositMin: money(20000), PackagePrice: money(55000), CreditAmount: money(120000)})
	require.NoError(t, err)
	assert.Len(t, d.Credit.TermChanges, 2)
	_, err = e.orders.UpdateCreditTerms(ctx, e.user, d.ID, order.UpdateCreditTerms{DepositMin: money(60000), PackagePrice: money(55000), CreditAmount: money(120000)})
	requireDetail(t, err, _package.CodeValidation, "deposit_min must not exceed")
}

// ลบบิลวงเงิน: ต้องไม่มีทั้งการจ่ายและการใช้ · ลบแล้วบิลเดิมกลับมาใช้ได้
func TestCredit_Delete(t *testing.T) {
	t.Run("ยังไม่จ่ายไม่ใช้ → ลบได้ บิลเดิมกลับมา", func(t *testing.T) {
		tx := newTx(t)
		e := newCreditEnv(t, tx)
		old := e.oldBill(t, 10000, 10, 10000, 3, 0)
		d, err := e.orders.CreateCredit(ctx, e.user, e.upgradeReq(old.OrderID))
		require.NoError(t, err)

		require.NoError(t, e.orders.DeleteCredit(ctx, e.user, d.ID))
		assert.Zero(t, countRows(t, tx, "orders", "id = ?", d.ID))
		assert.Zero(t, countRows(t, tx, "credit_allowed_courses", "order_item_id = ?", d.Credit.OrderItemID))

		res, err := e.use(old.ID, nil)
		require.NoError(t, err, "บิลเดิมใช้ได้อีก")
		assert.Equal(t, 6, res.Remaining)
	})
	t.Run("มีการจ่าย → ลบไม่ได้", func(t *testing.T) {
		tx := newTx(t)
		e := newCreditEnv(t, tx)
		d, err := e.orders.CreateCredit(ctx, e.user, e.directReq())
		require.NoError(t, err)
		e.pay(t, d.ID, 100)
		err = e.orders.DeleteCredit(ctx, e.user, d.ID)
		requireDetail(t, err, _package.CodeValidation, "no payments and no usages")
	})
	t.Run("มีการใช้ (ยกมาถึงมัดจำ ไม่มีจ่าย) → ลบไม่ได้", func(t *testing.T) {
		tx := newTx(t)
		e := newCreditEnv(t, tx)
		old := e.oldBill(t, 30000, 10, 30000, 0, 0)
		req := e.upgradeReq(old.OrderID)
		d, err := e.orders.CreateCredit(ctx, e.user, req)
		require.NoError(t, err)
		_, err = e.use(d.Credit.OrderItemID, &e.course.ID)
		require.NoError(t, err)
		err = e.orders.DeleteCredit(ctx, e.user, d.ID)
		requireDetail(t, err, _package.CodeValidation, "no payments and no usages")
	})
	t.Run("บิลคอร์สปกติลบไม่ได้", func(t *testing.T) {
		tx := newTx(t)
		e := newCreditEnv(t, tx)
		old := e.oldBill(t, 10000, 10, 0, 0, 0)
		err := e.orders.DeleteCredit(ctx, e.user, old.OrderID)
		requireDetail(t, err, _package.CodeValidation, "not a credit order")
	})
}

// constraint: ช่องวงเงินใส่ในบรรทัดที่ไม่ใช่ credit ไม่ได้
func TestCredit_ColumnsOnlyOnCreditLines(t *testing.T) {
	tx := newTx(t)
	e := newCreditEnv(t, tx)
	old := e.oldBill(t, 10000, 10, 0, 0, 0)
	err := expectDBError(t, tx, func() error {
		return tx.Model(&models.OrderItem{}).Where("id = ?", old.ID).Update("carry_over", 1).Error
	})
	assert.Contains(t, err.Error(), "chk_order_items_credit_only")
}

// กดใช้วงเงินพร้อมกัน 2 คำขอ ที่รวมกันเกินยอด → ผ่านแค่ 1 (ล็อกบรรทัดวงเงิน)
func TestCredit_ConcurrentUsage(t *testing.T) {
	var dbName string
	require.NoError(t, db.Raw("SELECT current_database()").Scan(&dbName).Error)
	if !strings.HasSuffix(dbName, "_test") {
		t.Skipf("DB %q ไม่ใช่ DB ของ test", dbName)
	}
	e := newCreditEnv(t, db)
	t.Cleanup(func() {
		for _, q := range []string{
			"DELETE FROM usage_staff WHERE usage_id IN (SELECT su.id FROM service_usages su JOIN order_items oi ON oi.id = su.order_item_id JOIN orders o ON o.id = oi.order_id WHERE o.customer_id::text = ?)",
			"DELETE FROM service_usages WHERE order_item_id IN (SELECT oi.id FROM order_items oi JOIN orders o ON o.id = oi.order_id WHERE o.customer_id::text = ?)",
			"DELETE FROM payments WHERE order_id IN (SELECT id FROM orders WHERE customer_id::text = ?)",
			"DELETE FROM order_item_sellers WHERE order_item_id IN (SELECT oi.id FROM order_items oi JOIN orders o ON o.id = oi.order_id WHERE o.customer_id::text = ?)",
			"DELETE FROM order_items WHERE order_id IN (SELECT id FROM orders WHERE customer_id::text = ?)",
			"DELETE FROM orders WHERE customer_id::text = ?",
			"DELETE FROM customers WHERE id::text = ?",
		} {
			assert.NoError(t, db.Exec(q, e.customer.ID).Error, q)
		}
		assert.NoError(t, db.Exec("DELETE FROM courses WHERE id = ?", e.course.ID).Error)
		assert.NoError(t, db.Exec("DELETE FROM employees WHERE id = ?", e.emp.ID).Error)
		assert.NoError(t, db.Exec("DELETE FROM branches WHERE id = ?", e.branch.ID).Error)
	})

	// วงเงินจ่าย 20,000 · คอร์สละ 12,000 → ใช้ได้ครั้งเดียว
	require.NoError(t, db.Model(&models.Course{}).Where("id = ?", e.course.ID).Update("price", 12000).Error)
	req := e.directReq()
	req.Payments = []order.CreatePayment{{Method: "cash", Amount: money(20000)}}
	d, err := e.orders.CreateCredit(ctx, e.user, req)
	require.NoError(t, err)

	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = e.use(d.Credit.OrderItemID, &e.course.ID)
		}(i)
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		} else {
			requireDetail(t, err, _package.CodeValidation, "credit not enough")
		}
	}
	assert.Equal(t, 1, ok, "ผ่านแค่ 1 คำขอ")
	assert.EqualValues(t, 1, countRows(t, db, "service_usages", "order_item_id = ?", d.Credit.OrderItemID))
}
