//go:build integration

package integration

import (
	"errors"
	"testing"
	"time"

	"backend/internal/models"
	stocklog "backend/internal/stock-log"
	_package "backend/package"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// ---------- ตัวช่วย ----------

// usFixture = สาขาที่มีพนักงาน 1 คน กับคอร์สที่ยังไม่ผูกของ
type usFixture struct {
	tx     *gorm.DB
	branch models.Branch
	emp    models.Employee
	course models.Course
}

func usSetup(t *testing.T) usFixture {
	t.Helper()
	tx := newTx(t)
	f := usFixture{tx: tx, branch: mkBranch(t, tx)}
	f.emp = mkEmployee(t, tx, f.branch.ID, "TP")
	f.course = models.Course{Name: uniqueName("itest-usage"), Price: decimal.NewFromInt(1000), MaxSession: 10, IsActive: true}
	require.NoError(t, tx.Create(&f.course).Error)
	return f
}

// item สร้างสินค้า รับเข้าสาขานี้ balance ชิ้น แล้วผูกกับคอร์สครั้งละ useQty
func (f usFixture) item(t *testing.T, usesPerUnit, useQty, balance int) models.Stock {
	t.Helper()
	s := mkStock(t, f.tx, uniqueName("itest-usage-stock"))
	require.NoError(t, f.tx.Model(&s).Update("uses_per_unit", usesPerUnit).Error)
	require.NoError(t, f.tx.Create(&models.CourseItem{CourseID: f.course.ID, StockID: s.ID, UseQty: useQty}).Error)
	if balance > 0 {
		mkStockLogBy(t, f.tx, s.ID, f.branch.ID, f.emp.ID, "receive", balance)
	}
	return s
}

// use บันทึกการใช้คอร์ส 1 ครั้งแล้วตัดสต็อก แบบเดียวกับที่ผู้เรียกจริงต้องทำ
func (f usFixture) use(t *testing.T) (usageID string, warnings []stocklog.ContainerWarning, err error) {
	t.Helper()
	usage := models.ServiceUsage{OrderItemID: mkCourseOrderItem(t, f.tx, f.course.ID).ID, BranchID: f.branch.ID}
	require.NoError(t, f.tx.Create(&usage).Error)
	warnings, err = stocklog.NewUsageDeductor().DeductForUsage(f.tx, stocklog.UsageDeduction{
		UsageID: usage.ID, CourseID: f.course.ID, BranchID: f.branch.ID, EmployeeID: f.emp.ID,
	})
	return usage.ID, warnings, err
}

func (f usFixture) balance(t *testing.T, s models.Stock) int {
	t.Helper()
	return stockBalance(t, f.tx, s.ID, f.branch.ID)
}

func (f usFixture) useLogs(t *testing.T) []models.StockLog {
	t.Helper()
	logs := []models.StockLog{}
	require.NoError(t, f.tx.Where("branch_id = ? AND log_type = 'use'", f.branch.ID).Find(&logs).Error)
	return logs
}

func usDetail(t *testing.T, err error) string {
	t.Helper()
	var appErr *_package.AppError
	require.True(t, errors.As(err, &appErr), "ต้องเป็น AppError: %v", err)
	assert.Equal(t, _package.CodeValidation, appErr.Code)
	return appErr.Detail
}

// ---------- ของชิ้นเดียว ----------

func TestUsageStock_DeductsUseQtyAndWritesLog(t *testing.T) {
	f := usSetup(t)
	mask := f.item(t, 1, 2, 5)

	usageID, warnings, err := f.use(t)

	require.NoError(t, err)
	assert.NotNil(t, warnings, "ต้องเป็น [] ไม่ใช่ null")
	assert.Empty(t, warnings)
	assert.Equal(t, 3, f.balance(t, mask), "มี 5 ใช้ครั้งละ 2 ต้องเหลือ 3")

	logs := f.useLogs(t)
	require.Len(t, logs, 1)
	assert.Equal(t, mask.ID, logs[0].StockID)
	assert.Equal(t, -2, logs[0].QtyChange)
	assert.Equal(t, f.emp.ID, logs[0].EmployeeID)
	require.NotNil(t, logs[0].UsageID)
	assert.Equal(t, usageID, *logs[0].UsageID)
	assert.Nil(t, logs[0].OrderItemID)
}

func TestUsageStock_CanUseTheLastPiece(t *testing.T) {
	f := usSetup(t)
	mask := f.item(t, 1, 1, 1)

	_, _, err := f.use(t)
	require.NoError(t, err)
	assert.Equal(t, 0, f.balance(t, mask))

	_, _, err = f.use(t)
	assert.Equal(t, "insufficient stock: "+mask.Name+" available 0, requested 1", usDetail(t, err))
	assert.Equal(t, 0, f.balance(t, mask), "ยอดต้องไม่ติดลบ")
}

func TestUsageStock_ShortageReportsEveryItemAndDeductsNothing(t *testing.T) {
	f := usSetup(t)
	enough := f.item(t, 1, 1, 5)
	low := f.item(t, 1, 2, 1)
	none := f.item(t, 1, 1, 0)

	_, _, err := f.use(t)

	detail := usDetail(t, err)
	assert.Contains(t, detail, low.Name+" available 1, requested 2")
	assert.Contains(t, detail, none.Name+" available 0, requested 1")
	assert.NotContains(t, detail, enough.Name, "ของที่พอต้องไม่ถูกบอกว่าขาด")
	assert.Empty(t, f.useLogs(t), "ขาดแค่บางชิ้นก็ต้องไม่ตัดเลย")
	assert.Equal(t, 5, f.balance(t, enough))
}

// ของที่อยู่สาขาอื่นใช้แทนไม่ได้
func TestUsageStock_OtherBranchStockDoesNotCount(t *testing.T) {
	f := usSetup(t)
	mask := f.item(t, 1, 1, 0)
	other := mkBranch(t, f.tx)
	mkStockLog(t, f.tx, mask.ID, other.ID) // สาขาอื่นมี 5

	_, _, err := f.use(t)

	assert.Contains(t, usDetail(t, err), "available 0, requested 1")
	assert.Equal(t, 5, stockBalance(t, f.tx, mask.ID, other.ID))
}

func TestUsageStock_DeletedOrInactiveStockAndCourseStillWork(t *testing.T) {
	f := usSetup(t)
	deleted := f.item(t, 1, 1, 3)
	inactive := f.item(t, 1, 1, 3)
	require.NoError(t, f.tx.Delete(&models.Stock{}, "id = ?", deleted.ID).Error)
	slSetInactive(t, f.tx, &models.Stock{}, inactive.ID)
	require.NoError(t, f.tx.Delete(&models.Course{}, "id = ?", f.course.ID).Error)

	_, _, err := f.use(t)

	require.NoError(t, err)
	assert.Equal(t, 2, f.balance(t, deleted))
	assert.Equal(t, 2, f.balance(t, inactive))
}

// ---------- ของแบบกระปุก ----------

func TestUsageStock_ContainerIsNotDeducted(t *testing.T) {
	f := usSetup(t)
	mask := f.item(t, 1, 1, 5)
	gel := f.item(t, 20, 2, 5)
	mkContainer(t, f.tx, gel.ID, f.branch.ID, time.Now().Add(-time.Hour), false)

	_, warnings, err := f.use(t)

	require.NoError(t, err)
	assert.Empty(t, warnings, "มีกระปุกเปิดอยู่ ไม่ต้องเตือน")
	assert.Equal(t, 4, f.balance(t, mask))
	assert.Equal(t, 5, f.balance(t, gel), "กระปุกตัดไปแล้วตอนเปิด ห้ามตัดซ้ำ")
	assert.Len(t, f.useLogs(t), 1)
}

func TestUsageStock_WarnsWhenNoOpenContainerInThisBranch(t *testing.T) {
	f := usSetup(t)
	opened := f.item(t, 20, 1, 0)
	never := f.item(t, 20, 1, 0)
	closed := f.item(t, 20, 1, 0)
	elsewhere := f.item(t, 20, 1, 0)
	at := time.Now().Add(-time.Hour)
	mkContainer(t, f.tx, opened.ID, f.branch.ID, at, false)
	mkContainer(t, f.tx, closed.ID, f.branch.ID, at, true)
	mkContainer(t, f.tx, elsewhere.ID, mkBranch(t, f.tx).ID, at, false)

	_, warnings, err := f.use(t)

	require.NoError(t, err, "ไม่มีกระปุกเปิดเป็นแค่คำเตือน")
	assert.ElementsMatch(t, []stocklog.ContainerWarning{
		{StockID: never.ID, StockName: never.Name},
		{StockID: closed.ID, StockName: closed.Name},
		{StockID: elsewhere.ID, StockName: elsewhere.Name},
	}, warnings)
	assert.Empty(t, f.useLogs(t))
}

// ---------- คอร์ส และ transaction ----------

func TestUsageStock_CourseWithoutItemsPasses(t *testing.T) {
	f := usSetup(t)

	_, warnings, err := f.use(t)

	require.NoError(t, err)
	assert.NotNil(t, warnings)
	assert.Empty(t, warnings)
	assert.Empty(t, f.useLogs(t))
}

func TestUsageStock_UnknownCourseIsAnError(t *testing.T) {
	f := usSetup(t)
	f.item(t, 1, 1, 5)

	missingID := "00000000-0000-4000-8000-000000000000"
	_, err := stocklog.NewUsageDeductor().DeductForUsage(f.tx, stocklog.UsageDeduction{
		UsageID: missingID, CourseID: missingID, BranchID: f.branch.ID, EmployeeID: f.emp.ID,
	})

	assert.Equal(t, "course not found", usDetail(t, err))
	assert.Empty(t, f.useLogs(t))
}

// ผู้เรียกล้มหลังตัดสต็อกไปแล้ว → rollback ทั้งการใช้คอร์สและสต็อก
func TestUsageStock_CallerRollbackRestoresStock(t *testing.T) {
	f := usSetup(t)
	mask := f.item(t, 1, 1, 5)
	boom := errors.New("caller failed")
	var usageID string

	err := f.tx.Transaction(func(tx *gorm.DB) error {
		inner := f
		inner.tx = tx
		var err error
		usageID, _, err = inner.use(t)
		require.NoError(t, err)
		require.Equal(t, 4, inner.balance(t, mask))
		return boom
	})

	require.ErrorIs(t, err, boom)
	assert.Equal(t, 5, f.balance(t, mask))
	var usages int64
	require.NoError(t, f.tx.Model(&models.ServiceUsage{}).Where("id = ?", usageID).Count(&usages).Error)
	assert.Zero(t, usages)
}
