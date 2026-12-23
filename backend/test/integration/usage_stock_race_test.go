//go:build integration

package integration

import (
	"strings"
	"sync"
	"testing"
	"time"

	"backend/internal/models"
	stocklog "backend/internal/stock-log"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// เทสต์ในไฟล์นี้ใช้หลาย connection พร้อมกัน ทุก connection ต้องเห็นข้อมูลเดียวกัน
// จึงต้อง commit จริงแล้วลบเองตอนจบ (ต่างจากเทสต์อื่นที่ rollback)
// ป้องกันข้อมูลจริง: ข้ามถ้าไม่ได้รันบน DB ที่ลงท้าย _test

// raceFixture = คอร์สที่ใช้ของชิ้นเดียว 2 ชนิด ชนิดละ 1 ต่อครั้ง และบิลที่ขายคอร์สนี้
type raceFixture struct {
	branch models.Branch
	emp    models.Employee
	course models.Course
	item   models.OrderItem
	low    models.Stock // stock_id น้อยกว่า ต้องถูกล็อกก่อน
	high   models.Stock

	running *sync.WaitGroup // การใช้คอร์สที่ยังไม่จบ
}

func raceSetup(t *testing.T, balance int) raceFixture {
	t.Helper()
	var dbName string
	require.NoError(t, db.Raw("SELECT current_database()").Scan(&dbName).Error)
	if !strings.HasSuffix(dbName, "_test") {
		t.Skipf("DB %q ไม่ใช่ DB ของ test (รัน make test-integration-isolated)", dbName)
	}

	f := raceFixture{running: &sync.WaitGroup{}}
	var customer models.Customer
	var order models.Order
	// ลงทะเบียนก่อนสร้าง: สร้างค้างครึ่งทางก็ยังลบได้ (id ว่าง = ไม่ตรงแถวไหน)
	// cleanup ทำย้อนลำดับ: tx ที่ test ถือไว้ถูก rollback ก่อน คนที่รออยู่จึงจบได้ แล้วค่อยลบข้อมูล
	t.Cleanup(func() {
		f.running.Wait()
		for _, q := range []struct{ sql, id string }{
			{"DELETE FROM stock_logs WHERE branch_id::text = ?", f.branch.ID},
			{"DELETE FROM service_usages WHERE branch_id::text = ?", f.branch.ID},
			{"DELETE FROM order_items WHERE order_id::text = ?", order.ID},
			{"DELETE FROM orders WHERE id::text = ?", order.ID},
			{"DELETE FROM customers WHERE id::text = ?", customer.ID},
			{"DELETE FROM course_items WHERE course_id::text = ?", f.course.ID},
			{"DELETE FROM courses WHERE id::text = ?", f.course.ID},
			{"DELETE FROM stocks WHERE id::text = ?", f.low.ID},
			{"DELETE FROM stocks WHERE id::text = ?", f.high.ID},
			{"DELETE FROM employees WHERE id::text = ?", f.emp.ID},
			{"DELETE FROM branches WHERE id::text = ?", f.branch.ID},
		} {
			assert.NoError(t, db.Exec(q.sql, q.id).Error, q.sql)
		}
	})

	f.branch = mkBranch(t, db)
	f.emp = mkEmployee(t, db, f.branch.ID, "TP")
	customer = mkCustomer(t, db)
	f.course = models.Course{Name: uniqueName("itest-race"), Price: decimal.NewFromInt(1000), MaxSession: 10, IsActive: true}
	require.NoError(t, db.Create(&f.course).Error)

	// สร้างตัวที่ id มากกว่าก่อน: ถ้าโค้ดลืมเรียง DB จะคืนตามลำดับที่สร้าง ซึ่งผิดลำดับ
	var ids []string
	require.NoError(t, db.Raw("SELECT id::text FROM (VALUES (gen_random_uuid()), (gen_random_uuid())) v(id) ORDER BY v.id DESC").Scan(&ids).Error)
	for i, s := range []*models.Stock{&f.high, &f.low} {
		*s = models.Stock{ID: ids[i], Name: uniqueName("itest-race-stock"), Category: "normal", UsesPerUnit: 1, IsActive: true}
		require.NoError(t, db.Create(s).Error)
		require.NoError(t, db.Create(&models.CourseItem{CourseID: f.course.ID, StockID: s.ID, UseQty: 1}).Error)
		mkStockLogBy(t, db, s.ID, f.branch.ID, f.emp.ID, "receive", balance)
	}

	order = models.Order{OrderNo: "T" + tag(), CustomerID: customer.ID, BranchID: f.branch.ID, OrderDate: time.Now()}
	require.NoError(t, db.Create(&order).Error)
	f.item = models.OrderItem{OrderID: order.ID, LineNo: 1, ItemType: "course", CourseID: &f.course.ID, Qty: 1, UnitPrice: decimal.NewFromInt(1000)}
	require.NoError(t, db.Create(&f.item).Error)
	return f
}

// use = งานของผู้เรียก: บันทึกการใช้คอร์สแล้วตัดสต็อกใน tx เดียวกัน (เรียกจาก goroutine จึงคืน error แทน require)
func (f raceFixture) use(tx *gorm.DB) error {
	usage := models.ServiceUsage{OrderItemID: f.item.ID, BranchID: f.branch.ID}
	if err := tx.Create(&usage).Error; err != nil {
		return err
	}
	_, err := stocklog.NewUsageDeductor().DeductForUsage(tx, stocklog.UsageDeduction{
		UsageID: usage.ID, CourseID: f.course.ID, BranchID: f.branch.ID, EmployeeID: f.emp.ID,
	})
	return err
}

// goUse ใช้คอร์ส 1 ครั้งใน tx ของตัวเองที่อีก goroutine
func (f raceFixture) goUse() <-chan error {
	done := make(chan error, 1)
	f.running.Go(func() { done <- db.Transaction(f.use) })
	return done
}

// holdTx เปิด tx ที่ test คุมเอง คืน pid ไว้เช็คว่าใครรอ tx นี้อยู่
func holdTx(t *testing.T) (*gorm.DB, int) {
	t.Helper()
	tx := db.Begin()
	require.NoError(t, tx.Error)
	t.Cleanup(func() { tx.Rollback() }) // commit ไปแล้วจะไม่มีผล
	var pid int
	require.NoError(t, tx.Raw("SELECT pg_backend_pid()").Scan(&pid).Error)
	return tx, pid
}

// waitBlockedBy รอจนมี connection อื่นติดล็อกของ pid · ถ้างานจบโดยไม่ต้องรอเลย = ไม่ได้ล็อก
func waitBlockedBy(t *testing.T, pid int, done <-chan error) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-done:
			t.Fatalf("ต้องรอคิว แต่ทำงานจบเลย (err = %v)", err)
		default:
		}
		var n int
		require.NoError(t, db.Raw("SELECT count(*) FROM pg_stat_activity WHERE ? = ANY(pg_blocking_pids(pid))", pid).Scan(&n).Error)
		if n > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("ไม่มีใครรอล็อกภายใน 5 วินาที")
}

func waitDone(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("ค้างเกิน 10 วินาที")
		return nil
	}
}

// เหลือชิ้นสุดท้าย คนที่สองกดระหว่างที่คนแรกยังไม่ commit → ต้องรอ แล้วเห็นว่าของหมด
func TestUsageStockRace_SecondUserWaitsThenSeesOutOfStock(t *testing.T) {
	f := raceSetup(t, 1)

	first, pid := holdTx(t)
	require.NoError(t, f.use(first))
	second := f.goUse()
	waitBlockedBy(t, pid, second)
	require.NoError(t, first.Commit().Error)

	detail := usDetail(t, waitDone(t, second))
	assert.Contains(t, detail, f.low.Name+" available 0, requested 1")
	assert.Equal(t, 0, stockBalance(t, db, f.low.ID, f.branch.ID))
	assert.Equal(t, 0, stockBalance(t, db, f.high.ID, f.branch.ID))
}

// คนแรกยกเลิก → คนที่รออยู่ต้องได้ของชิ้นนั้น
func TestUsageStockRace_SecondUserGetsItWhenFirstRollsBack(t *testing.T) {
	f := raceSetup(t, 1)

	first, pid := holdTx(t)
	require.NoError(t, f.use(first))
	second := f.goUse()
	waitBlockedBy(t, pid, second)
	require.NoError(t, first.Rollback().Error)

	require.NoError(t, waitDone(t, second))
	assert.Equal(t, 0, stockBalance(t, db, f.low.ID, f.branch.ID))
}

// ต้องล็อกสินค้าเรียงตาม stock_id เหมือนตอนขาย ไม่งั้นการขายกับการใช้คอร์สที่ใช้ของชุดเดียวกันจะ deadlock
func TestUsageStockRace_LocksInSameOrderAsSales(t *testing.T) {
	f := raceSetup(t, 5)

	sale, pid := holdTx(t)
	require.NoError(t, stocklog.LockStock(sale, f.low.ID))
	usage := f.goUse()
	waitBlockedBy(t, pid, usage)

	// การใช้คอร์สรอ low อยู่ จึงต้องยังไม่ถือ high · NOWAIT = ถ้ามีคนถืออยู่ให้ error ทันที
	var s models.Stock
	require.NoError(t, sale.Clauses(clause.Locking{Strength: "UPDATE", Options: "NOWAIT"}).Select("id").First(&s, "id = ?", f.high.ID).Error,
		"การใช้คอร์สล็อก high ก่อน low")
	require.NoError(t, sale.Commit().Error)
	require.NoError(t, waitDone(t, usage))
}

// บิลขายจับแถวสินค้าไว้ตั้งแต่ตอนบันทึก order_items (foreign key) ตามลำดับในบิล ไม่ได้เรียงตาม stock_id
// ใช้คอร์สระหว่างนั้นต้องไม่ต้องรอบิล ไม่งั้นถือ low รอ high ขณะที่บิลถือ high รอ low
func TestUsageStockRace_DoesNotWaitForSaleItems(t *testing.T) {
	f := raceSetup(t, 5)

	sale, _ := holdTx(t)
	addLine := func(line int, stockID string) error {
		item := stockLine(stockID, 1)
		item.OrderID, item.LineNo = f.item.OrderID, line
		return sale.Create(&item).Error
	}
	require.NoError(t, addLine(2, f.high.ID))
	usage := f.goUse()
	require.NoError(t, waitDone(t, usage), "การใช้คอร์สต้องเสร็จได้ทั้งที่บิลยังไม่ commit")
	require.NoError(t, addLine(3, f.low.ID))
	require.NoError(t, sale.Commit().Error)
}

// กดพร้อมกัน 8 คน มีของ 3 → สำเร็จ 3 คนพอดี ที่เหลือได้ข้อความของไม่พอ
func TestUsageStockRace_ManyUsersNeverOversell(t *testing.T) {
	const users, balance = 8, 3
	f := raceSetup(t, balance)

	// รอให้ทุกคนเปิด tx ครบก่อนค่อยปล่อย ไม่งั้นเวลาต่อ connection จะทำให้ทยอยเข้ามาทีละคน
	start := make(chan struct{})
	errs := make([]error, users)
	var ready, wg sync.WaitGroup
	ready.Add(users)
	for i := range users {
		wg.Go(func() {
			tx := db.Begin()
			ready.Done()
			<-start
			if errs[i] = tx.Error; errs[i] != nil {
				return
			}
			if errs[i] = f.use(tx); errs[i] != nil {
				tx.Rollback()
				return
			}
			errs[i] = tx.Commit().Error
		})
	}
	ready.Wait()
	close(start)
	wg.Wait()

	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
			continue
		}
		assert.Contains(t, usDetail(t, err), "insufficient stock")
	}
	assert.Equal(t, balance, ok)
	assert.Equal(t, 0, stockBalance(t, db, f.low.ID, f.branch.ID))
	var usages int64
	require.NoError(t, db.Model(&models.ServiceUsage{}).Where("branch_id = ?", f.branch.ID).Count(&usages).Error)
	assert.EqualValues(t, balance, usages, "คนที่ของไม่พอต้องไม่ถูกบันทึกการใช้")
}
