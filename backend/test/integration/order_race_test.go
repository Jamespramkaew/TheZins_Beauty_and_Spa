//go:build integration

package integration

import (
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"backend/internal/models"
	"backend/internal/order"
	stocklog "backend/internal/stock-log"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// เทสต์ในไฟล์นี้ใช้หลาย connection พร้อมกัน ทุก connection ต้องเห็นข้อมูลเดียวกัน
// จึงต้อง commit จริงแล้วลบเองตอนจบ (ต่างจากเทสต์อื่นที่ rollback)
// ป้องกันข้อมูลจริง: ข้ามถ้าไม่ได้รันบน DB ที่ลงท้าย _test

// saleRace = 2 สาขาที่มีสินค้าตัวเดียวกันสาขาละ 10 ชิ้น
type saleRace struct {
	customer models.Customer
	stock    models.Stock
	branches [2]models.Branch
	emps     [2]models.Employee
	running  sync.WaitGroup // การขายที่ยังไม่จบ
}

func saleRaceSetup(t *testing.T) *saleRace {
	t.Helper()
	var dbName string
	require.NoError(t, db.Raw("SELECT current_database()").Scan(&dbName).Error)
	if !strings.HasSuffix(dbName, "_test") {
		t.Skipf("DB %q ไม่ใช่ DB ของ test (รัน make test-integration-isolated)", dbName)
	}

	r := &saleRace{}
	// ลงทะเบียนก่อนสร้าง: สร้างค้างครึ่งทางก็ยังลบได้ (id ว่าง = ไม่ตรงแถวไหน)
	// cleanup ทำย้อนลำดับ: tx ที่ test ถือไว้ถูก rollback ก่อน การขายที่รออยู่จึงจบได้ แล้วค่อยลบข้อมูล
	t.Cleanup(func() {
		r.running.Wait()
		for _, q := range []struct{ sql, id string }{
			{"DELETE FROM stock_logs WHERE stock_id::text = ?", r.stock.ID},
			{"DELETE FROM order_item_sellers WHERE order_item_id IN (SELECT id FROM order_items WHERE stock_id::text = ?)", r.stock.ID},
			{"DELETE FROM order_items WHERE stock_id::text = ?", r.stock.ID},
			{"DELETE FROM orders WHERE customer_id::text = ?", r.customer.ID},
			{"DELETE FROM customers WHERE id::text = ?", r.customer.ID},
			{"DELETE FROM stocks WHERE id::text = ?", r.stock.ID},
			{"DELETE FROM employees WHERE id::text = ?", r.emps[0].ID},
			{"DELETE FROM employees WHERE id::text = ?", r.emps[1].ID},
			{"DELETE FROM branches WHERE id::text = ?", r.branches[0].ID},
			{"DELETE FROM branches WHERE id::text = ?", r.branches[1].ID},
		} {
			assert.NoError(t, db.Exec(q.sql, q.id).Error, q.sql)
		}
	})

	r.customer = mkCustomer(t, db)
	r.stock = mkStock(t, db, uniqueName("itest-sale-race"))
	for i := range r.branches {
		r.branches[i] = mkBranch(t, db)
		r.emps[i] = mkEmployee(t, db, r.branches[i].ID, "manager")
		mkStockLogBy(t, db, r.stock.ID, r.branches[i].ID, r.emps[i].ID, "receive", 10)
	}
	return r
}

// sell ขายสินค้า 1 ชิ้นที่สาขา i คืนเลขบิล (เรียกจาก goroutine จึงคืน error แทน require)
func (r *saleRace) sell(i int) (string, error) {
	o := models.Order{CustomerID: r.customer.ID, BranchID: r.branches[i].ID, OrderDate: time.Now()}
	err := order.NewRepository(db).Create(ctx, "2612", r.emps[i].ID, &o,
		[]models.OrderItem{stockLine(r.stock.ID, 1)}, [][]string{{r.emps[i].ID}}, nil)
	return o.OrderNo, err
}

// goSell ขายที่อีก goroutine
func (r *saleRace) goSell(i int) <-chan error {
	done := make(chan error, 1)
	r.running.Go(func() {
		_, err := r.sell(i)
		done <- err
	})
	return done
}

// saleRaceTx เปิด tx ที่ test คุมเอง จบเทสต์แล้ว rollback (commit ไปแล้วจะไม่มีผล)
func saleRaceTx(t *testing.T) *gorm.DB {
	t.Helper()
	tx := db.Begin()
	require.NoError(t, tx.Error)
	t.Cleanup(func() { tx.Rollback() })
	return tx
}

// waitSalesBlocked รอจนมี connection ที่ติดล็อกอยู่ครบ n
func waitSalesBlocked(t *testing.T, n int) {
	t.Helper()
	require.Eventually(t, func() bool {
		var blocked int
		err := db.Raw(`SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND cardinality(pg_blocking_pids(pid)) > 0`).Scan(&blocked).Error
		return err == nil && blocked == n
	}, 5*time.Second, 10*time.Millisecond, "ต้องมีการขายที่รอล็อกอยู่ %d รายการ", n)
}

func waitSale(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("การขายค้างเกิน 10 วินาที")
		return nil
	}
}

// บันทึกของเสียถือล็อกสินค้าอยู่ แล้วมีการขายที่ล็อกสาขาไว้และรอสินค้า
// ตอนลง stock_logs ต้องอ้างถึงสาขา (FK) ได้โดยไม่ต้องรอการขาย ไม่งั้นรอกันเองทั้งคู่
func TestOrderRace_SaleAndStockMovementDoNotDeadlock(t *testing.T) {
	r := saleRaceSetup(t)
	branch, emp := r.branches[0], r.emps[0]

	movement := saleRaceTx(t)
	require.NoError(t, stocklog.LockStock(movement, r.stock.ID))
	sale := r.goSell(0)
	waitSalesBlocked(t, 1)

	assert.NoError(t, movement.Create(&models.StockLog{
		StockID: r.stock.ID, BranchID: branch.ID, EmployeeID: emp.ID, LogType: "damaged", QtyChange: -1,
	}).Error)
	assert.NoError(t, movement.Commit().Error)
	assert.NoError(t, waitSale(t, sale))
	assert.Equal(t, 8, stockBalance(t, db, r.stock.ID, branch.ID), "มี 10 เสีย 1 ขาย 1")
}

// สองสาขาขายสินค้าตัวเดียวกันพร้อมกัน ทั้งคู่ลง order_items (อ้างถึงสินค้า) แล้วค่อยล็อกสินค้า
func TestOrderRace_TwoBranchesSellingSameProductDoNotDeadlock(t *testing.T) {
	r := saleRaceSetup(t)

	// ถือล็อกที่ยอมให้อ้างถึงสินค้าได้ แต่ไม่ให้ล็อกสินค้า → ทั้งสองบิลหยุดรอที่จุดเดียวกัน
	gate := saleRaceTx(t)
	var s models.Stock
	require.NoError(t, gate.Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).Select("id").First(&s, "id = ?", r.stock.ID).Error)
	a, b := r.goSell(0), r.goSell(1)
	waitSalesBlocked(t, 2)
	require.NoError(t, gate.Commit().Error)

	assert.NoError(t, waitSale(t, a))
	assert.NoError(t, waitSale(t, b))
	for i := range r.branches {
		assert.Equal(t, 9, stockBalance(t, db, r.stock.ID, r.branches[i].ID))
	}
}

// ออกบิลพร้อมกันในสาขาเดียว ยังต้องต่อคิวกัน เลขบิลไม่ซ้ำและไม่ข้าม
func TestOrderRace_BillNumbersStayUnique(t *testing.T) {
	const bills = 8
	r := saleRaceSetup(t)

	numbers, errs := make([]string, bills), make([]error, bills)
	var wg sync.WaitGroup
	for i := range bills {
		wg.Go(func() { numbers[i], errs[i] = r.sell(0) })
	}
	wg.Wait()

	want := make([]string, bills)
	for i := range bills {
		require.NoError(t, errs[i])
		want[i] = r.branches[0].Code + "-2612-000" + string(rune('1'+i))
	}
	sort.Strings(numbers)
	assert.Equal(t, want, numbers)
	assert.Equal(t, 2, stockBalance(t, db, r.stock.ID, r.branches[0].ID))
}
