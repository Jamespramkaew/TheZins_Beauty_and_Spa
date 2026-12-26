//go:build integration

package integration

import (
	"testing"
	"time"

	"backend/internal/models"
	serviceusage "backend/internal/service-usage"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// เวลาไทย แบบเดียวกับ service ใช้หา "วันนี้"
var bangkokTZ = time.FixedZone("Asia/Bangkok", 7*60*60)

// bangkokDay = วันที่ตามเวลาไทย เลื่อนไป offset วัน (เก็บเป็น 00:00 UTC แบบคอลัมน์ DATE)
func bangkokDay(offset int) time.Time {
	y, m, d := time.Now().In(bangkokTZ).AddDate(0, 0, offset).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// mkCourseLine สร้างบิล 1 ใบของลูกค้าที่ขายคอร์ส 1 บรรทัด ราคา 1000 จ่ายแล้ว paid (0 = ยังไม่จ่าย)
func mkCourseLine(t *testing.T, tx *gorm.DB, customerID, branchID, courseID string, orderDate time.Time, sessions int, expiresAt *time.Time, paid int64) models.OrderItem {
	t.Helper()
	o := models.Order{OrderNo: "T" + tag(), CustomerID: customerID, BranchID: branchID, OrderDate: orderDate}
	require.NoError(t, tx.Create(&o).Error)
	item := models.OrderItem{
		OrderID: o.ID, LineNo: 1, ItemType: "course", CourseID: &courseID, Qty: 1,
		UnitPrice: decimal.NewFromInt(1000), TotalSession: &sessions, ExpiresAt: expiresAt,
	}
	require.NoError(t, tx.Create(&item).Error)
	if paid > 0 {
		require.NoError(t, tx.Create(&models.Payment{OrderID: o.ID, Amount: decimal.NewFromInt(paid), Method: "cash"}).Error)
	}
	return item
}

func mkUsage(t *testing.T, tx *gorm.DB, itemID, branchID string, usedAt time.Time, note string) models.ServiceUsage {
	t.Helper()
	u := models.ServiceUsage{OrderItemID: itemID, BranchID: branchID, UsedAt: usedAt, Note: note}
	require.NoError(t, tx.Create(&u).Error)
	return u
}

func newServiceUsageService(tx *gorm.DB) serviceusage.Service {
	return serviceusage.NewService(serviceusage.NewRepository(tx, serviceusage.NoopDeductor{}))
}

func coursesByItem(t *testing.T, svc serviceusage.Service, customerID string) ([]serviceusage.CustomerCourse, map[string]serviceusage.CustomerCourse) {
	t.Helper()
	list, err := svc.ListCustomerCourses(ctx, customerID)
	require.NoError(t, err)
	m := map[string]serviceusage.CustomerCourse{}
	for _, c := range list {
		m[c.OrderItemID] = c
	}
	return list, m
}

// คอร์ส 3 แบบ: ใช้ได้ / หมดอายุ / บิลค้างจ่าย (+ ใช้ครบ) → usable + reason ถูก, ใช้ 2 ครั้ง remaining ลด 2
func TestServiceUsage_CustomerCoursesStatus(t *testing.T) {
	tx := newTx(t)
	svc := newServiceUsageService(tx)
	b1, b2 := mkBranch(t, tx), mkBranch(t, tx)
	customer := mkCustomer(t, tx)
	course := mkCourse(t, tx, uniqueName("itest-course"))
	require.NoError(t, tx.Model(&course).Update("service_comm", "125.50").Error)
	future, past := bangkokDay(30), bangkokDay(-1)

	usable := mkCourseLine(t, tx, customer.ID, b1.ID, course.ID, bangkokDay(-10), 5, &future, 1000)
	expired := mkCourseLine(t, tx, customer.ID, b2.ID, course.ID, bangkokDay(-9), 5, &past, 0) // ค้างจ่ายด้วย แต่ expired มาก่อน
	unpaid := mkCourseLine(t, tx, customer.ID, b1.ID, course.ID, bangkokDay(-1), 5, &future, 400)
	usedUp := mkCourseLine(t, tx, customer.ID, b1.ID, course.ID, bangkokDay(-8), 1, nil, 0) // ค้างจ่ายด้วย แต่ used_up มาก่อน
	mkUsage(t, tx, usedUp.ID, b1.ID, time.Now(), "")
	other := mkCustomer(t, tx) // คอร์สของลูกค้าคนอื่นต้องไม่ติดมา
	notMine := mkCourseLine(t, tx, other.ID, b1.ID, course.ID, bangkokDay(0), 5, nil, 1000)

	list, by := coursesByItem(t, svc, customer.ID)
	require.Len(t, list, 4)
	assert.NotContains(t, by, notMine.ID)

	assert.True(t, by[usable.ID].Usable)
	assert.Equal(t, "", by[usable.ID].Reason)
	assert.Equal(t, 5, by[usable.ID].Remaining)
	assert.True(t, by[usable.ID].Outstanding.IsZero())
	assert.Equal(t, course.Name, by[usable.ID].CourseName)
	assert.True(t, by[usable.ID].ServiceComm.Equal(decimal.RequireFromString("125.50")), "service_comm ต้องเป็นค่าของคอร์ส got %s", by[usable.ID].ServiceComm)

	assert.Equal(t, "expired", by[expired.ID].Reason)
	assert.True(t, by[expired.ID].Expired)
	assert.Equal(t, b2.ID, by[expired.ID].OrderBranchID, "เห็นคอร์สจากทุกสาขา")

	assert.Equal(t, "unpaid", by[unpaid.ID].Reason)
	assert.True(t, by[unpaid.ID].Outstanding.Equal(decimal.NewFromInt(600)), "outstanding = 1000 - 400, got %s", by[unpaid.ID].Outstanding)

	assert.Equal(t, "used_up", by[usedUp.ID].Reason)
	assert.Equal(t, 0, by[usedUp.ID].Remaining)

	// เรียง: usable ก่อน แล้ว order_date ใหม่ก่อน
	order := []string{}
	for _, c := range list {
		order = append(order, c.OrderItemID)
	}
	assert.Equal(t, []string{usable.ID, unpaid.ID, usedUp.ID, expired.ID}, order)

	// ใช้บริการ 2 ครั้ง → used 2, remaining ลด 2
	mkUsage(t, tx, usable.ID, b1.ID, time.Now(), "")
	mkUsage(t, tx, usable.ID, b2.ID, time.Now(), "")
	_, by = coursesByItem(t, svc, customer.ID)
	assert.Equal(t, 2, by[usable.ID].Used)
	assert.Equal(t, 3, by[usable.ID].Remaining)
	assert.True(t, by[usable.ID].Usable)
}

// expires_at = วันนี้ (เวลาไทย) ยังใช้ได้ · expires_at = NULL ไม่มีวันหมดอายุ
func TestServiceUsage_ExpiryBoundary(t *testing.T) {
	tx := newTx(t)
	svc := newServiceUsageService(tx)
	b := mkBranch(t, tx)
	customer := mkCustomer(t, tx)
	course := mkCourse(t, tx, uniqueName("itest-course"))
	today := bangkokDay(0)

	todayItem := mkCourseLine(t, tx, customer.ID, b.ID, course.ID, bangkokDay(-5), 5, &today, 1000)
	noExpiry := mkCourseLine(t, tx, customer.ID, b.ID, course.ID, bangkokDay(-400), 5, nil, 1000)

	_, by := coursesByItem(t, svc, customer.ID)
	assert.False(t, by[todayItem.ID].Expired, "วันที่ expires_at เองยังใช้ได้")
	assert.True(t, by[todayItem.ID].Usable)
	assert.False(t, by[noExpiry.ID].Expired)
	assert.Nil(t, by[noExpiry.ID].ExpiresAt)
	assert.True(t, by[noExpiry.ID].Usable)
}

func TestServiceUsage_CustomerNotFound(t *testing.T) {
	tx := newTx(t)
	svc := newServiceUsageService(tx)
	const missing = "00000000-0000-0000-0000-000000000000"

	_, err := svc.ListCustomerCourses(ctx, missing)
	requireAppCode(t, err, "NOT_FOUND")
	_, _, err = svc.ListCustomerUsages(ctx, missing, serviceusage.ListUsagesQuery{})
	requireAppCode(t, err, "NOT_FOUND")
	_, err = svc.ListCustomerCourses(ctx, "bad")
	requireAppCode(t, err, "VALIDATION_ERROR")
}

// ประวัติการใช้: ใหม่ก่อน มีชื่อสาขา + พนักงาน แบ่งหน้าได้
func TestServiceUsage_CustomerUsages(t *testing.T) {
	tx := newTx(t)
	svc := newServiceUsageService(tx)
	b := mkBranch(t, tx)
	customer := mkCustomer(t, tx)
	course := mkCourse(t, tx, uniqueName("itest-course"))
	item := mkCourseLine(t, tx, customer.ID, b.ID, course.ID, bangkokDay(-3), 5, nil, 1000)
	emp := mkEmployee(t, tx, b.ID, "TP")

	older := mkUsage(t, tx, item.ID, b.ID, time.Now().Add(-2*time.Hour), "ครั้งแรก")
	newer := mkUsage(t, tx, item.ID, b.ID, time.Now().Add(-time.Hour), "")
	require.NoError(t, tx.Create(&models.UsageStaff{UsageID: older.ID, EmployeeID: emp.ID, Commission: decimal.NewFromInt(50)}).Error)

	usages, meta, err := svc.ListCustomerUsages(ctx, customer.ID, serviceusage.ListUsagesQuery{})
	require.NoError(t, err)
	require.Len(t, usages, 2)
	assert.EqualValues(t, 2, meta.Total)
	assert.Equal(t, newer.ID, usages[0].UsageID, "ใหม่ก่อน")
	assert.Empty(t, usages[0].Staff)
	assert.NotNil(t, usages[0].Staff, "ไม่มีพนักงานส่ง [] ไม่ใช่ null")
	assert.Equal(t, course.Name, usages[1].CourseName)
	assert.Equal(t, b.Name, usages[1].BranchName)
	assert.Equal(t, "ครั้งแรก", usages[1].Note)
	require.Len(t, usages[1].Staff, 1)
	assert.Equal(t, emp.ID, usages[1].Staff[0].EmployeeID)
	assert.Equal(t, emp.Name, usages[1].Staff[0].Name)
	assert.True(t, usages[1].Staff[0].Commission.Equal(decimal.NewFromInt(50)))

	page2, meta, err := svc.ListCustomerUsages(ctx, customer.ID, serviceusage.ListUsagesQuery{Page: "2", PageSize: "1"})
	require.NoError(t, err)
	require.Len(t, page2, 1)
	assert.Equal(t, older.ID, page2[0].UsageID)
	assert.Equal(t, 2, meta.TotalPages)
}
