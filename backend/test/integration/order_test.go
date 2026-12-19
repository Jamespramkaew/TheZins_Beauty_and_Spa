//go:build integration

package integration

import (
	"testing"
	"time"

	"backend/internal/currentuser"
	"backend/internal/models"
	"backend/internal/order"
	_package "backend/package"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// mkPaidOrder สร้างบิลราคา 100 บาท 1 ใบ (รายการสินค้า 1 บรรทัด) จ่ายแล้วตาม paid (0 = ยังไม่จ่าย)
func mkPaidOrder(t *testing.T, tx *gorm.DB, branchID, customerID, stockID string, date time.Time, paid int64) models.Order {
	t.Helper()
	o := models.Order{OrderNo: "T" + tag(), CustomerID: customerID, BranchID: branchID, OrderDate: date}
	require.NoError(t, tx.Create(&o).Error)
	item := models.OrderItem{OrderID: o.ID, LineNo: 1, ItemType: "stock", StockID: &stockID, Qty: 1, UnitPrice: decimal.NewFromInt(100)}
	require.NoError(t, tx.Create(&item).Error)
	if paid > 0 {
		p := models.Payment{OrderID: o.ID, Amount: decimal.NewFromInt(paid), Method: "cash"}
		require.NoError(t, tx.Create(&p).Error)
	}
	return o
}

// บิล 5 ใบวันเดียวกันของสาขาเดียว: เดินทีละหน้า (หน้าละ 2) ต้องได้ครบ ไม่ซ้ำ ไม่หาย
// และ total ต้องนับด้วยเงื่อนไขเดียวกับรายการ (รวมถึง status ที่คำนวณจากยอดจ่าย)
func TestOrderRepo_List_PagesAndCountsWithFilters(t *testing.T) {
	tx := newTx(t)
	repo := order.NewRepository(tx)
	branch := mkBranch(t, tx)
	customer := models.Customer{Fname: "itest", Tier: "general", HnNo: "T" + tag()}
	require.NoError(t, tx.Create(&customer).Error)
	stock := mkStock(t, tx, uniqueName("itest-order-stock"))
	sameDay := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)

	want := map[string]bool{}
	for _, paid := range []int64{100, 100, 40, 0, 0} { // paid 2 · partial 1 · unpaid 2
		o := mkPaidOrder(t, tx, branch.ID, customer.ID, stock.ID, sameDay, paid)
		want[o.ID] = true
	}

	seen := map[string]bool{}
	for page := 1; page <= 3; page++ {
		rows, total, err := repo.List(ctx, order.ListFilter{BranchID: &branch.ID, Page: page, PageSize: 2})
		require.NoError(t, err)
		assert.EqualValues(t, 5, total, "total ต้องนับทุกบิลของสาขานี้ ไม่ใช่แค่หน้านี้")
		for _, r := range rows {
			assert.False(t, seen[r.ID], "บิล %s โผล่ซ้ำข้ามหน้า", r.ID)
			seen[r.ID] = true
		}
	}
	assert.Equal(t, want, seen, "ต้องเห็นครบทุกบิล")

	for status, wantTotal := range map[string]int64{"paid": 2, "partial": 1, "unpaid": 2} {
		s := status
		rows, total, err := repo.List(ctx, order.ListFilter{BranchID: &branch.ID, Status: &s, Page: 1, PageSize: 20})
		require.NoError(t, err)
		assert.EqualValues(t, wantTotal, total, "total ของ status=%s", status)
		assert.Len(t, rows, int(wantTotal), "จำนวนแถวของ status=%s", status)
	}
}

// ---------- ขายสินค้าแล้วต้องหักสต็อก (issue #51) ----------

// mkCustomer สร้างลูกค้า 1 คนสำหรับเปิดบิล
func mkCustomer(t *testing.T, tx *gorm.DB) models.Customer {
	t.Helper()
	c := models.Customer{Fname: "itest", Tier: "general", HnNo: "T" + tag()}
	require.NoError(t, tx.Create(&c).Error)
	return c
}

// stockLine รายการขายสินค้า 1 บรรทัด (ยังไม่ผูกบิล repo.Create จะเติม order_id / line_no ให้)
func stockLine(stockID string, qty int) models.OrderItem {
	return models.OrderItem{ItemType: "stock", StockID: &stockID, Qty: qty, UnitPrice: decimal.NewFromInt(100)}
}

// stockBalance ยอดคงเหลือของสินค้าในสาขา = SUM(stock_logs.qty_change)
func stockBalance(t *testing.T, tx *gorm.DB, stockID, branchID string) int {
	t.Helper()
	var n int
	require.NoError(t, tx.Model(&models.StockLog{}).
		Where("stock_id = ? AND branch_id = ?", stockID, branchID).
		Select("COALESCE(SUM(qty_change), 0)").Scan(&n).Error)
	return n
}

// saleLogs แถว stock_logs ชนิด sale ทั้งหมดของบิลนี้
func saleLogs(t *testing.T, tx *gorm.DB, orderID string) []models.StockLog {
	t.Helper()
	logs := []models.StockLog{}
	require.NoError(t, tx.Model(&models.StockLog{}).
		Joins("JOIN order_items oi ON oi.id = stock_logs.order_item_id").
		Where("oi.order_id = ? AND stock_logs.log_type = ?", orderID, "sale").
		Find(&logs).Error)
	return logs
}

// รับเข้า 10 ขาย 2 → ยอดเหลือ 8 และมีแถว sale -2 ผูกบรรทัดสินค้า สาขา และพนักงานที่ขาย
func TestOrderCreate_DeductsStock(t *testing.T) {
	tx := newTx(t)
	repo := order.NewRepository(tx)
	branch := mkBranch(t, tx)
	customer := mkCustomer(t, tx)
	emp := mkEmployee(t, tx, branch.ID, "manager")
	stock := mkStock(t, tx, uniqueName("itest-sale-stock"))
	mkStockLogBy(t, tx, stock.ID, branch.ID, emp.ID, "receive", 10)

	o := models.Order{CustomerID: customer.ID, BranchID: branch.ID, OrderDate: time.Now()}
	items := []models.OrderItem{stockLine(stock.ID, 2)}
	require.NoError(t, repo.Create(ctx, "2612", emp.ID, &o, items, [][]string{{emp.ID}}, nil))

	assert.Equal(t, 8, stockBalance(t, tx, stock.ID, branch.ID), "รับเข้า 10 ขาย 2 ต้องเหลือ 8")

	logs := saleLogs(t, tx, o.ID)
	require.Len(t, logs, 1, "สินค้า 1 บรรทัด = stock_logs 1 แถว")
	l := logs[0]
	assert.Equal(t, -2, l.QtyChange)
	assert.Equal(t, stock.ID, l.StockID)
	assert.Equal(t, branch.ID, l.BranchID, "branch_id ต้องเป็นสาขาของบิล")
	assert.Equal(t, emp.ID, l.EmployeeID)
	require.NotNil(t, l.OrderItemID)
	assert.Equal(t, items[0].ID, *l.OrderItemID, "order_item_id ต้องชี้บรรทัดที่ขาย")
}

// มี 1 ขาย 2 → error insufficient stock และ rollback ทั้งบิล (orders, order_items, payments, stock_logs)
func TestOrderCreate_InsufficientStock(t *testing.T) {
	tx := newTx(t)
	repo := order.NewRepository(tx)
	branch := mkBranch(t, tx)
	customer := mkCustomer(t, tx)
	emp := mkEmployee(t, tx, branch.ID, "manager")
	stock := mkStock(t, tx, uniqueName("itest-sale-stock"))
	mkStockLogBy(t, tx, stock.ID, branch.ID, emp.ID, "receive", 1)

	o := models.Order{CustomerID: customer.ID, BranchID: branch.ID, OrderDate: time.Now()}
	items := []models.OrderItem{stockLine(stock.ID, 2)}
	payments := []models.Payment{{Amount: decimal.NewFromInt(200), Method: "cash"}}
	err := repo.Create(ctx, "2612", emp.ID, &o, items, [][]string{{emp.ID}}, payments)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "insufficient stock")

	var orders, orderItems, pays, logs int64
	require.NoError(t, tx.Model(&models.Order{}).Where("branch_id = ?", branch.ID).Count(&orders).Error)
	require.NoError(t, tx.Model(&models.OrderItem{}).Where("stock_id = ?", stock.ID).Count(&orderItems).Error)
	require.NoError(t, tx.Model(&models.Payment{}).
		Joins("JOIN orders o ON o.id = payments.order_id").Where("o.branch_id = ?", branch.ID).Count(&pays).Error)
	require.NoError(t, tx.Model(&models.StockLog{}).Where("stock_id = ? AND log_type = ?", stock.ID, "sale").Count(&logs).Error)
	assert.Zero(t, orders, "ต้องไม่มีบิลเหลือใน orders")
	assert.Zero(t, orderItems, "ต้องไม่มี order_items เหลือ")
	assert.Zero(t, pays, "ต้องไม่มี payments เหลือ")
	assert.Zero(t, logs, "ต้องไม่มี stock_logs sale เหลือ")
	assert.Equal(t, 1, stockBalance(t, tx, stock.ID, branch.ID), "ยอดต้องเท่าเดิม")
}

// ครีม A + ครีม B ในบิลเดียว → stock_logs 2 แถว แต่ละแถวผูกบรรทัดของตัวเอง
func TestOrderCreate_TwoProducts(t *testing.T) {
	tx := newTx(t)
	repo := order.NewRepository(tx)
	branch := mkBranch(t, tx)
	customer := mkCustomer(t, tx)
	emp := mkEmployee(t, tx, branch.ID, "manager")
	creamA := mkStock(t, tx, uniqueName("itest-cream-a"))
	creamB := mkStock(t, tx, uniqueName("itest-cream-b"))
	mkStockLogBy(t, tx, creamA.ID, branch.ID, emp.ID, "receive", 5)
	mkStockLogBy(t, tx, creamB.ID, branch.ID, emp.ID, "receive", 5)

	o := models.Order{CustomerID: customer.ID, BranchID: branch.ID, OrderDate: time.Now()}
	items := []models.OrderItem{stockLine(creamA.ID, 1), stockLine(creamB.ID, 3)}
	require.NoError(t, repo.Create(ctx, "2612", emp.ID, &o, items, [][]string{{emp.ID}, {emp.ID}}, nil))

	logs := saleLogs(t, tx, o.ID)
	require.Len(t, logs, 2, "สินค้า 2 บรรทัด = stock_logs 2 แถว")

	byItem := map[string]models.StockLog{}
	for _, l := range logs {
		require.NotNil(t, l.OrderItemID)
		byItem[*l.OrderItemID] = l
	}
	assert.Equal(t, creamA.ID, byItem[items[0].ID].StockID)
	assert.Equal(t, -1, byItem[items[0].ID].QtyChange)
	assert.Equal(t, creamB.ID, byItem[items[1].ID].StockID)
	assert.Equal(t, -3, byItem[items[1].ID].QtyChange)

	assert.Equal(t, 4, stockBalance(t, tx, creamA.ID, branch.ID))
	assert.Equal(t, 2, stockBalance(t, tx, creamB.ID, branch.ID))
}

// พนักงานสาขาอื่น → service ต้องตอบ 400 (VALIDATION_ERROR) ก่อนถึง repository จึงไม่มีอะไรถูกบันทึก
// ทดสอบผ่าน service เพราะ spec ให้ service เป็นคนตรวจพนักงาน repository ทำแค่บันทึก
func TestOrderCreate_WrongBranchEmployee(t *testing.T) {
	tx := newTx(t)
	svc := order.NewService(order.NewRepository(tx))
	branch := mkBranch(t, tx)
	other := mkBranch(t, tx)
	customer := mkCustomer(t, tx)
	emp := mkEmployee(t, tx, branch.ID, "manager")
	outsider := mkEmployee(t, tx, other.ID, "manager")
	stock := mkStock(t, tx, uniqueName("itest-sale-stock"))
	mkStockLogBy(t, tx, stock.ID, branch.ID, emp.ID, "receive", 10)

	user := &currentuser.CurrentUser{ID: "itest", Username: "itest", Role: "branch", BranchID: &branch.ID}
	req := order.CreateOrder{
		CustomerID: customer.ID,
		EmployeeID: outsider.ID,
		Items:      []order.CreateItem{{ItemType: "stock", StockID: &stock.ID, SellerIDs: []string{emp.ID}}},
	}
	_, err := svc.Create(ctx, user, req)
	require.Error(t, err)
	var appErr *_package.AppError
	require.ErrorAs(t, err, &appErr)
	assert.Equal(t, _package.CodeValidation, appErr.Code, "พนักงานสาขาอื่นต้องเป็น error 400")

	var orders int64
	require.NoError(t, tx.Model(&models.Order{}).Where("branch_id = ?", branch.ID).Count(&orders).Error)
	assert.Zero(t, orders, "ต้องไม่มีบิลเหลือใน orders")
	assert.Equal(t, 10, stockBalance(t, tx, stock.ID, branch.ID), "ยอดต้องเท่าเดิม")
}

// ---------- คนขายต่อรายการ (order_item_sellers) ----------

// sellerEnv บิลพร้อมขาย: สาขา ลูกค้า สินค้า 2 ตัว (สต็อกตัวละ 10) และพนักงาน active 3 คนของสาขานี้
type sellerEnv struct {
	tx       *gorm.DB
	svc      order.Service
	user     *currentuser.CurrentUser
	branch   models.Branch
	customer models.Customer
	stockA   models.Stock
	stockB   models.Stock
	empA     models.Employee
	empB     models.Employee
	empC     models.Employee
}

func newSellerEnv(t *testing.T) sellerEnv {
	t.Helper()
	tx := newTx(t)
	e := sellerEnv{tx: tx, svc: order.NewService(order.NewRepository(tx))}
	e.branch = mkBranch(t, tx)
	e.customer = mkCustomer(t, tx)
	e.empA = mkEmployee(t, tx, e.branch.ID, "manager")
	e.empB = mkEmployee(t, tx, e.branch.ID, "consult")
	e.empC = mkEmployee(t, tx, e.branch.ID, "TP")
	e.stockA = mkStock(t, tx, uniqueName("itest-seller-a"))
	e.stockB = mkStock(t, tx, uniqueName("itest-seller-b"))
	mkStockLogBy(t, tx, e.stockA.ID, e.branch.ID, e.empA.ID, "receive", 10)
	mkStockLogBy(t, tx, e.stockB.ID, e.branch.ID, e.empA.ID, "receive", 10)
	e.user = &currentuser.CurrentUser{ID: "itest", Username: "itest", Role: "branch", BranchID: &e.branch.ID}
	return e
}

// request บิล 2 รายการ: สินค้า A ขายโดย sellersA · สินค้า B ขายโดย sellersB (พนักงานระดับบิล = empA)
func (e sellerEnv) request(sellersA, sellersB []string) order.CreateOrder {
	return order.CreateOrder{
		CustomerID: e.customer.ID,
		EmployeeID: e.empA.ID,
		Items: []order.CreateItem{
			{ItemType: "stock", StockID: &e.stockA.ID, SellerIDs: sellersA},
			{ItemType: "stock", StockID: &e.stockB.ID, SellerIDs: sellersB},
		},
	}
}

// รายการ 1 คนขาย 1 คน · รายการ 2 คนขาย 2 คน → order_item_sellers 3 แถว
// แต่ละแถวผูกรายการของตัวเอง commission = 0 และ share_percent = null (ยังไม่คิดค่าคอม งาน 12)
func TestOrderCreate_SavesSellersPerItem(t *testing.T) {
	e := newSellerEnv(t)

	req := e.request([]string{e.empA.ID}, []string{e.empB.ID, e.empC.ID})
	detail, err := e.svc.Create(ctx, e.user, req)
	require.NoError(t, err)
	require.Len(t, detail.Items, 2)

	// พนักงานเปิดบิลต้องถูกเก็บใน orders.employee_id
	var saved models.Order
	require.NoError(t, e.tx.First(&saved, "id = ?", detail.ID).Error)
	require.NotNil(t, saved.EmployeeID, "orders.employee_id ต้องมีค่า")
	assert.Equal(t, req.EmployeeID, *saved.EmployeeID, "orders.employee_id ต้องเป็นพนักงานเปิดบิล")

	var rows []models.OrderItemSeller
	require.NoError(t, e.tx.Where("order_item_id IN ?", []string{detail.Items[0].ID, detail.Items[1].ID}).Find(&rows).Error)
	require.Len(t, rows, 3, "1 คน + 2 คน = 3 แถว")

	got := map[string][]string{} // order_item_id → employee_id ที่บันทึก
	for _, r := range rows {
		got[r.OrderItemID] = append(got[r.OrderItemID], r.EmployeeID)
		assert.True(t, r.Commission.IsZero(), "commission ต้องเป็น 0 (ยังไม่คิดค่าคอม)")
		assert.False(t, r.SharePercent.Valid, "share_percent ต้องเป็น null (หารเท่ากัน)")
		assert.Nil(t, r.PayoutID, "ยังไม่จ่ายค่าคอม")
	}
	assert.ElementsMatch(t, []string{e.empA.ID}, got[detail.Items[0].ID], "รายการ 1")
	assert.ElementsMatch(t, []string{e.empB.ID, e.empC.ID}, got[detail.Items[1].ID], "รายการ 2")
}

// คนขายผิดกฎ → error 400 ชี้บรรทัดที่ผิด (items[1]) และไม่มีอะไรถูกบันทึกเลย
// รายการ 1 (items[0]) ถูกต้องเสมอ ผิดเฉพาะรายการ 2 เพื่อเช็กว่า error ชี้บรรทัดถูก
func TestOrderCreate_RejectsInvalidSellers(t *testing.T) {
	cases := []struct {
		name    string
		sellers func(t *testing.T, e sellerEnv) []string
	}{
		{"ไม่ส่ง seller_ids", func(t *testing.T, e sellerEnv) []string { return nil }},
		{"seller_ids ว่าง", func(t *testing.T, e sellerEnv) []string { return []string{} }},
		{"3 คน", func(t *testing.T, e sellerEnv) []string { return []string{e.empA.ID, e.empB.ID, e.empC.ID} }},
		{"คนซ้ำ [A, A]", func(t *testing.T, e sellerEnv) []string { return []string{e.empB.ID, e.empB.ID} }},
		{"uuid ผิดรูปแบบ", func(t *testing.T, e sellerEnv) []string { return []string{"not-a-uuid"} }},
		{"ไม่มีพนักงานคนนี้", func(t *testing.T, e sellerEnv) []string {
			return []string{"00000000-0000-0000-0000-000000000000"}
		}},
		{"พนักงานต่างสาขา", func(t *testing.T, e sellerEnv) []string {
			other := mkBranch(t, e.tx)
			return []string{mkEmployee(t, e.tx, other.ID, "manager").ID}
		}},
		{"พนักงาน is_active = false", func(t *testing.T, e sellerEnv) []string {
			inactive := mkEmployee(t, e.tx, e.branch.ID, "manager")
			require.NoError(t, e.tx.Model(&inactive).Update("is_active", false).Error)
			return []string{inactive.ID}
		}},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newSellerEnv(t)
			bad := c.sellers(t, e)

			_, err := e.svc.Create(ctx, e.user, e.request([]string{e.empA.ID}, bad))
			require.Error(t, err)
			var appErr *_package.AppError
			require.ErrorAs(t, err, &appErr, "ต้องเป็น AppError ไม่ใช่ error ดิบจาก DB (500)")
			assert.Equal(t, _package.CodeValidation, appErr.Code, "ต้องเป็น error 400")
			assert.Contains(t, appErr.Detail, "items[1]:", "ต้องชี้บรรทัดที่ผิด (หน้าเว็บใช้ [%d])")

			assertNothingSaved(t, e)
		})
	}
}

// บิลที่ error ต้องไม่ทิ้งอะไรไว้: orders / order_items / stock_logs (sale) / order_item_sellers
func assertNothingSaved(t *testing.T, e sellerEnv) {
	t.Helper()
	var orders, items, logs, sellers int64
	require.NoError(t, e.tx.Model(&models.Order{}).Where("branch_id = ?", e.branch.ID).Count(&orders).Error)
	require.NoError(t, e.tx.Model(&models.OrderItem{}).Where("stock_id IN ?", []string{e.stockA.ID, e.stockB.ID}).Count(&items).Error)
	require.NoError(t, e.tx.Model(&models.StockLog{}).
		Where("stock_id IN ? AND log_type = ?", []string{e.stockA.ID, e.stockB.ID}, "sale").Count(&logs).Error)
	require.NoError(t, e.tx.Model(&models.OrderItemSeller{}).
		Joins("JOIN order_items oi ON oi.id = order_item_sellers.order_item_id").
		Where("oi.stock_id IN ?", []string{e.stockA.ID, e.stockB.ID}).Count(&sellers).Error)
	assert.Zero(t, orders, "ต้องไม่มีบิลเหลือใน orders")
	assert.Zero(t, items, "ต้องไม่มี order_items เหลือ")
	assert.Zero(t, logs, "ต้องไม่มี stock_logs sale เหลือ")
	assert.Zero(t, sellers, "ต้องไม่มี order_item_sellers เหลือ")
	assert.Equal(t, 10, stockBalance(t, e.tx, e.stockA.ID, e.branch.ID), "ยอดสินค้า A ต้องเท่าเดิม")
	assert.Equal(t, 10, stockBalance(t, e.tx, e.stockB.ID, e.branch.ID), "ยอดสินค้า B ต้องเท่าเดิม")
}
