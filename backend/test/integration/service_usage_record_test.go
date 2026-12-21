//go:build integration

package integration

import (
	"errors"
	"strings"
	"sync"
	"testing"

	"backend/internal/currentuser"
	"backend/internal/models"
	serviceusage "backend/internal/service-usage"
	_package "backend/package"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// ---------- POST /api/course-usages (#55 ส่วนที่ 2) ----------

// fakeDeductor คืน err ที่ตั้งไว้ (nil = ผ่าน) และจดว่าถูกเรียกด้วยอะไร
type fakeDeductor struct {
	err   error
	calls []serviceusage.UsageDeduction
}

func (f *fakeDeductor) DeductForUsage(_ *gorm.DB, d serviceusage.UsageDeduction) ([]serviceusage.ContainerWarning, error) {
	f.calls = append(f.calls, d)
	return nil, f.err
}

// usageFixture: ซื้อคอร์สที่สาขา buy (จ่ายครบ ค่ามือ 100) มาใช้ที่สาขา use มีพนักงาน use 3 คน
type usageFixture struct {
	buy, use models.Branch
	user     *currentuser.CurrentUser
	item     models.OrderItem
	emps     []models.Employee
}

func newUsageFixture(t *testing.T, tx *gorm.DB, sessions int, paid int64) usageFixture {
	t.Helper()
	f := usageFixture{buy: mkBranch(t, tx), use: mkBranch(t, tx)}
	f.user = &currentuser.CurrentUser{ID: "u-" + tag(), Role: "branch", BranchID: &f.use.ID}
	course := mkCourse(t, tx, uniqueName("itest-course"))
	require.NoError(t, tx.Model(&course).Update("service_comm", 100).Error)
	f.item = mkCourseLine(t, tx, mkCustomer(t, tx).ID, f.buy.ID, course.ID, bangkokDay(-1), sessions, nil, paid)
	for i := 0; i < 3; i++ {
		f.emps = append(f.emps, mkEmployee(t, tx, f.use.ID, "TP"))
	}
	return f
}

func (f usageFixture) req(mode string, staff ...serviceusage.RecordStaffInput) serviceusage.RecordUsageRequest {
	if len(staff) == 0 {
		staff = []serviceusage.RecordStaffInput{{EmployeeID: f.emps[0].ID}}
	}
	return serviceusage.RecordUsageRequest{OrderItemID: f.item.ID, RequestID: uuid.NewString(), CommissionMode: mode, Staff: staff}
}

func staffOf(ids ...string) []serviceusage.RecordStaffInput {
	out := []serviceusage.RecordStaffInput{}
	for _, id := range ids {
		out = append(out, serviceusage.RecordStaffInput{EmployeeID: id})
	}
	return out
}

func recordSvc(db *gorm.DB, d serviceusage.StockDeductor) serviceusage.Service {
	return serviceusage.NewService(serviceusage.NewRepository(db, d))
}

func countRows(t *testing.T, tx *gorm.DB, table, where string, args ...any) int64 {
	t.Helper()
	var n int64
	require.NoError(t, tx.Table(table).Where(where, args...).Count(&n).Error)
	return n
}

func commissionsOf(t *testing.T, tx *gorm.DB, usageID string) map[string]string {
	t.Helper()
	var rows []models.UsageStaff
	require.NoError(t, tx.Where("usage_id = ?", usageID).Find(&rows).Error)
	m := map[string]string{}
	for _, r := range rows {
		m[r.EmployeeID] = r.Commission.StringFixed(2)
	}
	return m
}

func requireDetail(t *testing.T, err error, code, detail string) {
	t.Helper()
	requireAppCode(t, err, code)
	var appErr *_package.AppError
	require.True(t, errors.As(err, &appErr))
	assert.Contains(t, appErr.Detail, detail)
}

// ซื้อที่สาขาหนึ่ง ใช้อีกสาขาได้: remaining ลด 1 · usage_staff ครบ · branch_id = สาขาผู้ใช้ · deductor ได้ staff[0]
func TestRecordUsage_Success(t *testing.T) {
	tx := newTx(t)
	f := newUsageFixture(t, tx, 3, 1000)
	d := &fakeDeductor{}
	svc := recordSvc(tx, d)

	res, err := svc.RecordUsage(ctx, f.user, f.req(serviceusage.ModeEach, staffOf(f.emps[0].ID, f.emps[1].ID)...))
	require.NoError(t, err)
	assert.Equal(t, 2, res.Remaining)
	assert.False(t, res.Replayed)
	assert.NotNil(t, res.Warnings)

	var u models.ServiceUsage
	require.NoError(t, tx.First(&u, "id = ?", res.UsageID).Error)
	assert.Equal(t, f.use.ID, u.BranchID, "branch_id ต้องเป็นสาขาผู้ใช้ ไม่ใช่สาขาที่ซื้อ")
	assert.Nil(t, u.CourseID)
	assert.False(t, u.PriceCharged.Valid)
	assert.Equal(t, map[string]string{f.emps[0].ID: "100.00", f.emps[1].ID: "100.00"}, commissionsOf(t, tx, res.UsageID))

	require.Len(t, d.calls, 1)
	assert.Equal(t, serviceusage.UsageDeduction{UsageID: res.UsageID, CourseID: *f.item.CourseID, BranchID: f.use.ID, EmployeeID: f.emps[0].ID}, d.calls[0])

	_, by := coursesByItem(t, newServiceUsageService(tx), mustCustomerOf(t, tx, f.item))
	assert.Equal(t, 2, by[f.item.ID].Remaining)
}

func mustCustomerOf(t *testing.T, tx *gorm.DB, item models.OrderItem) string {
	t.Helper()
	var o models.Order
	require.NoError(t, tx.First(&o, "id = ?", item.OrderID).Error)
	return o.CustomerID
}

func TestRecordUsage_Rejections(t *testing.T) {
	t.Run("หมดอายุ 400", func(t *testing.T) {
		tx := newTx(t)
		f := newUsageFixture(t, tx, 3, 1000)
		require.NoError(t, tx.Model(&f.item).Update("expires_at", bangkokDay(-1)).Error)
		_, err := recordSvc(tx, &fakeDeductor{}).RecordUsage(ctx, f.user, f.req(serviceusage.ModeEach))
		requireDetail(t, err, "VALIDATION_ERROR", "course expired")
	})
	t.Run("ใช้ครบ 400", func(t *testing.T) {
		tx := newTx(t)
		f := newUsageFixture(t, tx, 1, 1000)
		mkUsage(t, tx, f.item.ID, f.use.ID, bangkokDay(0), "")
		_, err := recordSvc(tx, &fakeDeductor{}).RecordUsage(ctx, f.user, f.req(serviceusage.ModeEach))
		requireDetail(t, err, "VALIDATION_ERROR", "no sessions left")
	})
	t.Run("บิลค้างจ่าย 400", func(t *testing.T) {
		tx := newTx(t)
		f := newUsageFixture(t, tx, 3, 400)
		_, err := recordSvc(tx, &fakeDeductor{}).RecordUsage(ctx, f.user, f.req(serviceusage.ModeEach))
		requireDetail(t, err, "VALIDATION_ERROR", "order not fully paid: outstanding 600.00")
	})
	t.Run("admin 403", func(t *testing.T) {
		tx := newTx(t)
		f := newUsageFixture(t, tx, 3, 1000)
		_, err := recordSvc(tx, &fakeDeductor{}).RecordUsage(ctx, &currentuser.CurrentUser{ID: "a", Role: "admin"}, f.req(serviceusage.ModeEach))
		requireAppCode(t, err, "FORBIDDEN")
	})
	t.Run("ไม่ใช่รายการคอร์ส 404", func(t *testing.T) {
		tx := newTx(t)
		f := newUsageFixture(t, tx, 3, 1000)
		r := f.req(serviceusage.ModeEach)
		r.OrderItemID = mkOrderItem(t, tx, mkStock(t, tx, uniqueName("itest-stock")).ID).ID
		_, err := recordSvc(tx, &fakeDeductor{}).RecordUsage(ctx, f.user, r)
		requireAppCode(t, err, "NOT_FOUND")
	})
	t.Run("พนักงานสาขาอื่น 400", func(t *testing.T) {
		tx := newTx(t)
		f := newUsageFixture(t, tx, 3, 1000)
		other := mkEmployee(t, tx, f.buy.ID, "TP")
		_, err := recordSvc(tx, &fakeDeductor{}).RecordUsage(ctx, f.user, f.req(serviceusage.ModeEach, staffOf(f.emps[0].ID, other.ID)...))
		requireDetail(t, err, "VALIDATION_ERROR", "staff[1]: employee is not in your branch")
	})
	t.Run("พนักงานไม่ active 400", func(t *testing.T) {
		tx := newTx(t)
		f := newUsageFixture(t, tx, 3, 1000)
		require.NoError(t, tx.Model(&f.emps[0]).Update("is_active", false).Error)
		_, err := recordSvc(tx, &fakeDeductor{}).RecordUsage(ctx, f.user, f.req(serviceusage.ModeEach))
		requireDetail(t, err, "VALIDATION_ERROR", "staff[0]: employee is not active")
	})
}

func TestRecordUsage_Commission(t *testing.T) {
	custom := func(f usageFixture, amounts ...string) []serviceusage.RecordStaffInput {
		out := []serviceusage.RecordStaffInput{}
		for i, a := range amounts {
			d := decimal.RequireFromString(a)
			out = append(out, serviceusage.RecordStaffInput{EmployeeID: f.emps[i].ID, Commission: &d})
		}
		return out
	}
	t.Run("split 100÷3", func(t *testing.T) {
		tx := newTx(t)
		f := newUsageFixture(t, tx, 3, 1000)
		res, err := recordSvc(tx, &fakeDeductor{}).RecordUsage(ctx, f.user, f.req(serviceusage.ModeSplit, staffOf(f.emps[0].ID, f.emps[1].ID, f.emps[2].ID)...))
		require.NoError(t, err)
		assert.Equal(t, map[string]string{f.emps[0].ID: "33.34", f.emps[1].ID: "33.33", f.emps[2].ID: "33.33"}, commissionsOf(t, tx, res.UsageID))
	})
	t.Run("custom 30/70 ผ่าน", func(t *testing.T) {
		tx := newTx(t)
		f := newUsageFixture(t, tx, 3, 1000)
		res, err := recordSvc(tx, &fakeDeductor{}).RecordUsage(ctx, f.user, f.req(serviceusage.ModeCustom, custom(f, "30", "70")...))
		require.NoError(t, err)
		assert.Equal(t, map[string]string{f.emps[0].ID: "30.00", f.emps[1].ID: "70.00"}, commissionsOf(t, tx, res.UsageID))
	})
	for _, amounts := range [][]string{{"30", "60"}, {"50", "70"}} {
		t.Run("custom "+strings.Join(amounts, "/")+" → 400", func(t *testing.T) {
			tx := newTx(t)
			f := newUsageFixture(t, tx, 3, 1000)
			_, err := recordSvc(tx, &fakeDeductor{}).RecordUsage(ctx, f.user, f.req(serviceusage.ModeCustom, custom(f, amounts...)...))
			requireDetail(t, err, "VALIDATION_ERROR", "must equal course service_comm 100.00")
			assert.Zero(t, countRows(t, tx, "service_usages", "order_item_id = ?", f.item.ID))
		})
	}
}

// deductor ล้ม → ไม่เหลือแถว · ส่ง request_id เดิมซ้ำตอน deductor ผ่าน → บันทึกได้ตามปกติ
func TestRecordUsage_DeductorFailureRollsBack(t *testing.T) {
	tx := newTx(t)
	f := newUsageFixture(t, tx, 3, 1000)
	req := f.req(serviceusage.ModeEach)

	_, err := recordSvc(tx, &fakeDeductor{err: errors.New("stock short")}).RecordUsage(ctx, f.user, req)
	require.Error(t, err)
	assert.Zero(t, countRows(t, tx, "service_usages", "order_item_id = ?", f.item.ID))
	assert.Zero(t, countRows(t, tx, "usage_staff", "employee_id = ?", f.emps[0].ID))

	res, err := recordSvc(tx, &fakeDeductor{}).RecordUsage(ctx, f.user, req)
	require.NoError(t, err)
	assert.False(t, res.Replayed, "ครั้งแรกถูก rollback ครั้งนี้ต้องเป็นการบันทึกใหม่")
	assert.EqualValues(t, 1, countRows(t, tx, "service_usages", "order_item_id = ?", f.item.ID))
}

// request_id เดิม: ครั้งที่ 2 คืนผลเดิม replayed · คนละ order_item → 409
func TestRecordUsage_Idempotent(t *testing.T) {
	tx := newTx(t)
	f := newUsageFixture(t, tx, 3, 1000)
	svc := recordSvc(tx, &fakeDeductor{})
	req := f.req(serviceusage.ModeEach)

	first, err := svc.RecordUsage(ctx, f.user, req)
	require.NoError(t, err)
	again, err := svc.RecordUsage(ctx, f.user, req)
	require.NoError(t, err)
	assert.True(t, again.Replayed)
	assert.Equal(t, first.UsageID, again.UsageID)
	assert.Equal(t, first.Remaining, again.Remaining)
	assert.Equal(t, first.Staff[0].EmployeeID, again.Staff[0].EmployeeID)
	assert.EqualValues(t, 1, countRows(t, tx, "service_usages", "request_id = ?", req.RequestID))

	other := newUsageFixture(t, tx, 3, 1000)
	r2 := other.req(serviceusage.ModeEach)
	r2.RequestID = req.RequestID
	_, err = svc.RecordUsage(ctx, other.user, r2)
	requireAppCode(t, err, "CONFLICT")
}

// ---------- race: ต้องใช้ tx แยกกันจริง จึงสร้างข้อมูลแบบ commit แล้วลบเองตอนจบ ----------

// committedFixture ใช้ได้เฉพาะ DB ที่ลงท้าย _test (ไม่ทิ้งข้อมูลค้างใน DB dev ถ้าเทสต์ถูกฆ่ากลางทาง)
func committedFixture(t *testing.T, sessions int) usageFixture {
	t.Helper()
	var name string
	require.NoError(t, db.Raw("SELECT current_database()").Scan(&name).Error)
	if !strings.HasSuffix(name, "_test") {
		t.Skipf("race test ต้อง commit ข้อมูลจริง รันเฉพาะ DB ที่ลงท้าย _test (ตอนนี้ %s): ใช้ make test-integration-isolated", name)
	}
	f := newUsageFixture(t, db, sessions, 1000)
	t.Cleanup(func() { cleanupFixture(t, f) })
	return f
}

func cleanupFixture(t *testing.T, f usageFixture) {
	var o models.Order
	require.NoError(t, db.First(&o, "id = ?", f.item.OrderID).Error)
	usages := db.Model(&models.ServiceUsage{}).Select("id").Where("order_item_id = ?", f.item.ID)
	steps := []*gorm.DB{
		db.Where("usage_id IN (?)", usages).Delete(&models.UsageStaff{}),
		db.Where("order_item_id = ?", f.item.ID).Delete(&models.ServiceUsage{}),
		db.Where("order_id = ?", o.ID).Delete(&models.Payment{}),
		db.Where("order_id = ?", o.ID).Delete(&models.OrderItem{}),
		db.Where("id = ?", o.ID).Delete(&models.Order{}),
		db.Where("id = ?", o.CustomerID).Delete(&models.Customer{}),
		db.Where("branch_id IN ?", []string{f.buy.ID, f.use.ID}).Delete(&models.Employee{}),
		db.Unscoped().Where("id = ?", *f.item.CourseID).Delete(&models.Course{}),
		db.Where("id IN ?", []string{f.buy.ID, f.use.ID}).Delete(&models.Branch{}),
	}
	for _, s := range steps {
		assert.NoError(t, s.Error)
	}
}

// ยิง 2 คำขอพร้อมกัน คืนผล/ข้อผิดพลาดของแต่ละตัว
func race(svc serviceusage.Service, user *currentuser.CurrentUser, reqs ...serviceusage.RecordUsageRequest) ([]serviceusage.UsageResult, []error) {
	results := make([]serviceusage.UsageResult, len(reqs))
	errs := make([]error, len(reqs))
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i, r := range reqs {
		wg.Add(1)
		go func(i int, r serviceusage.RecordUsageRequest) {
			defer wg.Done()
			<-start
			results[i], errs[i] = svc.RecordUsage(ctx, user, r)
		}(i, r)
	}
	close(start)
	wg.Wait()
	return results, errs
}

// เปิด 2 แท็บ เหลือ 1 ครั้ง request_id ต่างกัน → สำเร็จ 1 ล้ม 1 (no sessions left) · DB มี 1 แถว
func TestRecordUsage_RaceLastSession(t *testing.T) {
	f := committedFixture(t, 1)
	svc := recordSvc(db, serviceusage.NoopDeductor{})

	_, errs := race(svc, f.user, f.req(serviceusage.ModeEach), f.req(serviceusage.ModeEach))

	ok, failed := 0, 0
	for _, err := range errs {
		if err == nil {
			ok++
			continue
		}
		failed++
		requireDetail(t, err, "VALIDATION_ERROR", "no sessions left")
	}
	assert.Equal(t, 1, ok)
	assert.Equal(t, 1, failed)
	assert.EqualValues(t, 1, countRows(t, db, "service_usages", "order_item_id = ?", f.item.ID))
}

// request_id เดียวกันพร้อมกัน → DB มี 1 แถว · ตัวหนึ่งสร้างใหม่ อีกตัว replayed · ไม่มี error
func TestRecordUsage_RaceSameRequestID(t *testing.T) {
	f := committedFixture(t, 3)
	svc := recordSvc(db, serviceusage.NoopDeductor{})
	req := f.req(serviceusage.ModeEach)

	results, errs := race(svc, f.user, req, req)

	for _, err := range errs {
		require.NoError(t, err, "ต้องไม่มี 500 หรือ error ใดๆ")
	}
	assert.NotEqual(t, results[0].Replayed, results[1].Replayed, "ต้องสร้างใหม่ 1 ตัว ส่งซ้ำ 1 ตัว")
	assert.Equal(t, results[0].UsageID, results[1].UsageID)
	assert.EqualValues(t, 1, countRows(t, db, "service_usages", "request_id = ?", req.RequestID))
}
