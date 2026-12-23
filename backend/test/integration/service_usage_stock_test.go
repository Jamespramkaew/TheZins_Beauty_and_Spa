//go:build integration

package integration

import (
	"testing"

	"backend/internal/models"
	serviceusage "backend/internal/service-usage"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// ---------- RecordUsage + ตัวตัดสต็อกจริงของ stock-log (#56) ----------

// linkStock ผูกสินค้าใหม่ (usesPerUnit ครั้งต่อชิ้น) เข้ากับคอร์สของ fixture ใช้ครั้งละ 1
func linkStock(t *testing.T, tx *gorm.DB, f usageFixture, usesPerUnit int) models.Stock {
	t.Helper()
	s := mkStock(t, tx, uniqueName("itest-usage-stock")) // mkStock ตั้ง uses_per_unit = 3 จึงต้องตั้งใหม่เสมอ
	require.NoError(t, tx.Model(&s).Update("uses_per_unit", usesPerUnit).Error)
	require.NoError(t, tx.Create(&models.CourseItem{CourseID: *f.item.CourseID, StockID: s.ID, UseQty: 1}).Error)
	return s
}

func realSvc(tx *gorm.DB) serviceusage.Service {
	return recordSvc(tx, serviceusage.NewStockLogDeductor())
}

// ก. ของชิ้นเดียว: ใช้ที่สาขา use → stock_logs use -1 ของสาขา use ผูก usage_id · สาขาที่ซื้อไม่เปลี่ยน
func TestRecordUsage_RealDeductSingleUse(t *testing.T) {
	tx := newTx(t)
	f := newUsageFixture(t, tx, 3, 1000)
	stock := linkStock(t, tx, f, 1)
	mkStockLogBy(t, tx, stock.ID, f.use.ID, f.emps[0].ID, "receive", 5)
	buyer := mkEmployee(t, tx, f.buy.ID, "manager")
	mkStockLogBy(t, tx, stock.ID, f.buy.ID, buyer.ID, "receive", 5)

	res, err := realSvc(tx).RecordUsage(ctx, f.user, f.req(serviceusage.ModeEach))
	require.NoError(t, err)

	var logs []models.StockLog
	require.NoError(t, tx.Where("stock_id = ? AND log_type = ?", stock.ID, "use").Find(&logs).Error)
	require.Len(t, logs, 1)
	assert.Equal(t, -1, logs[0].QtyChange)
	assert.Equal(t, f.use.ID, logs[0].BranchID)
	require.NotNil(t, logs[0].UsageID)
	assert.Equal(t, res.UsageID, *logs[0].UsageID)
	assert.Equal(t, f.emps[0].ID, logs[0].EmployeeID)
	assert.Equal(t, 4, stockBalance(t, tx, stock.ID, f.use.ID))
	assert.Equal(t, 5, stockBalance(t, tx, stock.ID, f.buy.ID), "สาขาที่ซื้อต้องไม่ถูกตัด")
}

// ข. ของไม่พอ: 400 บอกชื่อของที่ขาด · rollback ทุกตาราง · ครั้งคงเหลือเท่าเดิม
func TestRecordUsage_RealDeductInsufficient(t *testing.T) {
	tx := newTx(t)
	f := newUsageFixture(t, tx, 3, 1000)
	stock := linkStock(t, tx, f, 1) // สาขา use ไม่มีของเลย
	before := countRows(t, tx, "stock_logs", "stock_id = ?", stock.ID)

	_, err := realSvc(tx).RecordUsage(ctx, f.user, f.req(serviceusage.ModeEach))
	requireDetail(t, err, "VALIDATION_ERROR", stock.Name)

	assert.Zero(t, countRows(t, tx, "service_usages", "order_item_id = ?", f.item.ID))
	assert.Zero(t, countRows(t, tx, "usage_staff", "employee_id = ?", f.emps[0].ID))
	assert.Equal(t, before, countRows(t, tx, "stock_logs", "stock_id = ?", stock.ID))
	_, by := coursesByItem(t, newServiceUsageService(tx), mustCustomerOf(t, tx, f.item))
	assert.Equal(t, 3, by[f.item.ID].Remaining)
}

// ค. ของแบบกระปุกที่สาขาไม่มีใบเปิด: บันทึกได้ + warnings บอกของนั้น
func TestRecordUsage_RealDeductContainerWarning(t *testing.T) {
	tx := newTx(t)
	f := newUsageFixture(t, tx, 3, 1000)
	jar := linkStock(t, tx, f, 10)

	res, err := realSvc(tx).RecordUsage(ctx, f.user, f.req(serviceusage.ModeEach))
	require.NoError(t, err)
	assert.False(t, res.Replayed)
	assert.Equal(t, []serviceusage.ContainerWarning{{StockID: jar.ID, StockName: jar.Name}}, res.Warnings)
	assert.Zero(t, countRows(t, tx, "stock_logs", "stock_id = ?", jar.ID), "กระปุกไม่ตัดตอนใช้")
}

// ง. ส่งซ้ำ request_id เดิม: replayed และไม่ตัดสต็อกรอบสอง
func TestRecordUsage_RealDeductReplayNoDoubleDeduct(t *testing.T) {
	tx := newTx(t)
	f := newUsageFixture(t, tx, 3, 1000)
	stock := linkStock(t, tx, f, 1)
	mkStockLogBy(t, tx, stock.ID, f.use.ID, f.emps[0].ID, "receive", 5)
	svc := realSvc(tx)
	req := f.req(serviceusage.ModeEach)

	first, err := svc.RecordUsage(ctx, f.user, req)
	require.NoError(t, err)
	again, err := svc.RecordUsage(ctx, f.user, req)
	require.NoError(t, err)

	assert.False(t, first.Replayed)
	assert.True(t, again.Replayed)
	assert.Equal(t, 4, stockBalance(t, tx, stock.ID, f.use.ID), "ตัดครั้งเดียว")
	assert.EqualValues(t, 1, countRows(t, tx, "stock_logs", "stock_id = ? AND log_type = ?", stock.ID, "use"))
}
