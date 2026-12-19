//go:build integration

package integration

import (
	"net/http"
	"testing"
	"time"

	"backend/internal/branch"
	"backend/internal/currentuser"
	"backend/internal/employee"
	"backend/internal/models"
	"backend/internal/stock"
	stockcontainer "backend/internal/stock-container"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// ---------- ตัวช่วย ----------

// scApp ลงทะเบียน handler จริง (ข้าม AuthMiddleware) branchID "" = ไม่มีสาขา
func scApp(tx *gorm.DB, role, branchID string) *fiber.App {
	h := stockcontainer.NewHandler(stockcontainer.NewService(
		stockcontainer.NewRepository(tx), stock.NewRepository(tx), branch.NewRepository(tx), employee.NewRepository(tx)))
	app := fiber.New()
	app.Use(func(c fiber.Ctx) error {
		user := &currentuser.CurrentUser{Role: role}
		if branchID != "" {
			user.BranchID = &branchID
		}
		currentuser.Set(c, user)
		return c.Next()
	})
	app.Post("/stocks/:id/containers", h.OpenContainer)
	app.Post("/stock-containers/:id/close", h.CloseContainer)
	return app
}

// scFixture = สินค้าแบบกระปุก (ใช้ได้ 3 ครั้ง) ที่สาขานี้มีของ 5 ชิ้น พร้อมพนักงาน 1 คน
type scFixture struct {
	stock  models.Stock
	branch models.Branch
	emp    models.Employee
}

func scSetup(t *testing.T, tx *gorm.DB) scFixture {
	t.Helper()
	f := scFixture{stock: mkStock(t, tx, uniqueName("itest-jar")), branch: mkBranch(t, tx)}
	f.emp = mkEmployee(t, tx, f.branch.ID, "manager")
	mkStockLogBy(t, tx, f.stock.ID, f.branch.ID, f.emp.ID, "receive", 5)
	return f
}

func (f scFixture) openPath() string { return "/stocks/" + f.stock.ID + "/containers" }

func (f scFixture) openBody() map[string]any {
	return map[string]any{"branch_id": f.branch.ID, "employee_id": f.emp.ID}
}

func scContainers(t *testing.T, tx *gorm.DB, stockID string) []models.StockContainer {
	t.Helper()
	var rows []models.StockContainer
	require.NoError(t, tx.Where("stock_id = ?", stockID).Order("opened_at, id").Find(&rows).Error)
	return rows
}

func scDetail(t *testing.T, body map[string]any) string {
	t.Helper()
	rows, ok := body["data"].([]any)
	require.True(t, ok && len(rows) == 1, "ต้องเป็น error response: %v", body)
	detail, _ := rows[0].(map[string]any)["error"].(map[string]any)["details"].(string)
	return detail
}

// ---------- เปิดกระปุก ----------

func TestOpenContainer_DeductsOneAndWritesOpenLog(t *testing.T) {
	tx := newTx(t)
	f := scSetup(t, tx)

	status, body := slPost(t, scApp(tx, "admin", ""), f.openPath(), f.openBody())

	require.Equal(t, http.StatusCreated, status, "%v", body)
	data := body["data"].(map[string]any)
	assert.EqualValues(t, 0, data["other_open_count"])

	rows := scContainers(t, tx, f.stock.ID)
	require.Len(t, rows, 1)
	assert.Equal(t, rows[0].ID, data["container"].(map[string]any)["id"])
	assert.Equal(t, f.branch.ID, rows[0].BranchID)
	assert.Nil(t, rows[0].ClosedAt)

	assert.Equal(t, 4, slBalance(t, tx, f.stock.ID, f.branch.ID), "มี 5 เปิด 1 ต้องเหลือ 4")
	var logs []models.StockLog
	require.NoError(t, tx.Where("stock_id = ? AND log_type = 'open'", f.stock.ID).Find(&logs).Error)
	require.Len(t, logs, 1)
	assert.Equal(t, -1, logs[0].QtyChange)
	assert.Equal(t, f.emp.ID, logs[0].EmployeeID)
	assert.True(t, logs[0].CreatedAt.Equal(rows[0].OpenedAt), "log กับกระปุกต้องเป็นเวลาเดียวกัน")
}

func TestOpenContainer_OverlapIsAllowedAndReported(t *testing.T) {
	tx := newTx(t)
	f := scSetup(t, tx)
	other := mkBranch(t, tx)
	mkContainer(t, tx, f.stock.ID, other.ID, f.stock.CreatedAt, false)            // สาขาอื่น ไม่นับ
	mkContainer(t, tx, f.stock.ID, f.branch.ID, f.stock.CreatedAt, true)          // ปิดแล้ว ไม่นับ
	open := mkContainer(t, tx, f.stock.ID, f.branch.ID, f.stock.CreatedAt, false) // เปิดค้าง นับ

	status, body := slPost(t, scApp(tx, "admin", ""), f.openPath(), f.openBody())

	require.Equal(t, http.StatusCreated, status, "%v", body)
	assert.EqualValues(t, 1, body["data"].(map[string]any)["other_open_count"])

	var old models.StockContainer
	require.NoError(t, tx.First(&old, "id = ?", open.ID).Error)
	assert.Nil(t, old.ClosedAt, "ใบเก่าต้องยังเปิดอยู่")
}

func TestOpenContainer_BranchUserIsLockedToOwnBranch(t *testing.T) {
	tx := newTx(t)
	f := scSetup(t, tx)
	body := f.openBody()
	body["branch_id"] = mkBranch(t, tx).ID // พยายามเปิดให้สาขาอื่น

	status, res := slPost(t, scApp(tx, "branch", f.branch.ID), f.openPath(), body)

	require.Equal(t, http.StatusCreated, status, "%v", res)
	rows := scContainers(t, tx, f.stock.ID)
	require.Len(t, rows, 1)
	assert.Equal(t, f.branch.ID, rows[0].BranchID)
}

func TestOpenContainer_BranchUserWithoutBranchReturns403(t *testing.T) {
	tx := newTx(t)
	f := scSetup(t, tx)
	status, _ := slPost(t, scApp(tx, "branch", ""), f.openPath(), f.openBody())
	assert.Equal(t, http.StatusForbidden, status)
}

// ทุกเคสที่ถูกปฏิเสธต้องไม่ทิ้งกระปุกหรือ log ไว้
func TestOpenContainer_Rejected(t *testing.T) {
	cases := []struct {
		name   string
		detail string
		change func(t *testing.T, tx *gorm.DB, f *scFixture, body map[string]any)
	}{
		{"ของหมด", "insufficient stock: available 0, requested 1", func(t *testing.T, tx *gorm.DB, f *scFixture, _ map[string]any) {
			mkStockLogBy(t, tx, f.stock.ID, f.branch.ID, f.emp.ID, "adjust", -5)
		}},
		{"ของใช้ครั้งเดียว", "stock is single-use and cannot be opened as a container", func(t *testing.T, tx *gorm.DB, f *scFixture, _ map[string]any) {
			require.NoError(t, tx.Model(&f.stock).Update("uses_per_unit", 1).Error)
		}},
		{"สินค้าปิดใช้งาน", "stock is not active", func(t *testing.T, tx *gorm.DB, f *scFixture, _ map[string]any) {
			slSetInactive(t, tx, &models.Stock{}, f.stock.ID)
		}},
		{"สินค้าถูกลบ", "stock_id not found", func(t *testing.T, tx *gorm.DB, f *scFixture, _ map[string]any) {
			require.NoError(t, tx.Delete(&models.Stock{}, "id = ?", f.stock.ID).Error)
		}},
		{"สาขาปิดใช้งาน", "branch is not active", func(t *testing.T, tx *gorm.DB, f *scFixture, _ map[string]any) {
			slSetInactive(t, tx, &models.Branch{}, f.branch.ID)
		}},
		{"admin ไม่ส่งสาขา", "branch_id is required", func(_ *testing.T, _ *gorm.DB, _ *scFixture, body map[string]any) {
			delete(body, "branch_id")
		}},
		{"ไม่เลือกพนักงาน", "employee_id is required", func(_ *testing.T, _ *gorm.DB, _ *scFixture, body map[string]any) {
			delete(body, "employee_id")
		}},
		{"พนักงานต่างสาขา", "employee does not belong to this branch", func(t *testing.T, tx *gorm.DB, _ *scFixture, body map[string]any) {
			body["employee_id"] = mkEmployee(t, tx, mkBranch(t, tx).ID, "manager").ID
		}},
		{"พนักงานปิดใช้งาน", "employee is not active", func(t *testing.T, tx *gorm.DB, f *scFixture, _ map[string]any) {
			slSetInactive(t, tx, &models.Employee{}, f.emp.ID)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tx := newTx(t)
			f := scSetup(t, tx)
			body := f.openBody()
			tc.change(t, tx, &f, body)
			logsBefore := slCountLogs(t, tx, f.stock.ID)

			status, res := slPost(t, scApp(tx, "admin", ""), f.openPath(), body)

			assert.Equal(t, http.StatusBadRequest, status)
			assert.Equal(t, tc.detail, scDetail(t, res))
			assert.Empty(t, scContainers(t, tx, f.stock.ID))
			assert.Equal(t, logsBefore, slCountLogs(t, tx, f.stock.ID))
		})
	}
}

// ---------- ปิดกระปุก ----------

func closePath(id string) string { return "/stock-containers/" + id + "/close" }

func scReload(t *testing.T, tx *gorm.DB, id string) models.StockContainer {
	t.Helper()
	var c models.StockContainer
	require.NoError(t, tx.First(&c, "id = ?", id).Error)
	return c
}

func TestCloseContainer_SetsAllFieldsAndWritesNoLog(t *testing.T) {
	for _, reason := range []string{"finished", "damaged", "expired"} {
		t.Run(reason, func(t *testing.T) {
			tx := newTx(t)
			f := scSetup(t, tx)
			c := mkContainer(t, tx, f.stock.ID, f.branch.ID, time.Now().Add(-time.Hour), false)
			logsBefore := slCountLogs(t, tx, f.stock.ID)

			status, body := slPost(t, scApp(tx, "branch", f.branch.ID), closePath(c.ID), map[string]any{"close_reason": reason})

			require.Equal(t, http.StatusOK, status, "%v", body)
			got := scReload(t, tx, c.ID)
			require.NotNil(t, got.ClosedAt)
			assert.WithinDuration(t, time.Now(), *got.ClosedAt, time.Minute)
			require.NotNil(t, got.CloseReason)
			assert.Equal(t, reason, *got.CloseReason)
			require.NotNil(t, got.UsesCount)

			data := body["data"].(map[string]any)
			assert.Equal(t, reason, data["close_reason"])
			assert.EqualValues(t, *got.UsesCount, data["uses_count"])

			assert.Equal(t, logsBefore, slCountLogs(t, tx, f.stock.ID), "ตัดสต็อกไปแล้วตอนเปิด ห้ามมี log เพิ่มตอนปิด")
			assert.Equal(t, 5, slBalance(t, tx, f.stock.ID, f.branch.ID))
		})
	}
}

func TestCloseContainer_TwiceReturns409AndKeepsFirstResult(t *testing.T) {
	tx := newTx(t)
	f := scSetup(t, tx)
	c := mkContainer(t, tx, f.stock.ID, f.branch.ID, time.Now().Add(-time.Hour), false)
	app := scApp(tx, "admin", "")

	status, _ := slPost(t, app, closePath(c.ID), map[string]any{"close_reason": "finished"})
	require.Equal(t, http.StatusOK, status)
	first := scReload(t, tx, c.ID)

	status, body := slPost(t, app, closePath(c.ID), map[string]any{"close_reason": "damaged"})

	assert.Equal(t, http.StatusConflict, status)
	assert.Equal(t, "container is already closed", scDetail(t, body))
	assert.Equal(t, first, scReload(t, tx, c.ID))
}

func TestCloseContainer_OtherBranchGets404(t *testing.T) {
	tx := newTx(t)
	f := scSetup(t, tx)
	c := mkContainer(t, tx, f.stock.ID, f.branch.ID, time.Now().Add(-time.Hour), false)

	status, _ := slPost(t, scApp(tx, "branch", mkBranch(t, tx).ID), closePath(c.ID), map[string]any{"close_reason": "finished"})

	assert.Equal(t, http.StatusNotFound, status)
	assert.Nil(t, scReload(t, tx, c.ID).ClosedAt)
}

func TestCloseContainer_WorksForDeletedStock(t *testing.T) {
	tx := newTx(t)
	f := scSetup(t, tx)
	c := mkContainer(t, tx, f.stock.ID, f.branch.ID, time.Now().Add(-time.Hour), false)
	require.NoError(t, tx.Delete(&models.Stock{}, "id = ?", f.stock.ID).Error)

	status, body := slPost(t, scApp(tx, "admin", ""), closePath(c.ID), map[string]any{"close_reason": "expired"})

	require.Equal(t, http.StatusOK, status, "%v", body)
	assert.NotNil(t, scReload(t, tx, c.ID).ClosedAt)
}

func TestCloseContainer_InvalidRequests(t *testing.T) {
	tx := newTx(t)
	f := scSetup(t, tx)
	c := mkContainer(t, tx, f.stock.ID, f.branch.ID, time.Now().Add(-time.Hour), false)

	for _, tc := range []struct {
		name, role, id, reason string
		want                   int
	}{
		{"เหตุผลผิด", "admin", c.ID, "lost", http.StatusBadRequest},
		{"ไม่ส่งเหตุผล", "admin", c.ID, "", http.StatusBadRequest},
		{"id ไม่ใช่ UUID", "admin", "x", "finished", http.StatusBadRequest},
		{"ไม่มีกระปุกนี้", "admin", "8f64ee52-1111-4222-8333-944455556666", "finished", http.StatusNotFound},
		{"บัญชีสาขาไม่มีสาขา", "branch", c.ID, "finished", http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, _ := slPost(t, scApp(tx, tc.role, ""), closePath(tc.id), map[string]any{"close_reason": tc.reason})
			assert.Equal(t, tc.want, status)
		})
	}
	assert.Nil(t, scReload(t, tx, c.ID).ClosedAt)
}

// ---------- นับ uses_count ----------

// scUsage บันทึกการใช้บริการ 1 ครั้ง courseID ไม่ nil = แบบ VIP (คอร์สอยู่ที่ตัว usage)
func scUsage(t *testing.T, tx *gorm.DB, orderItemID, branchID string, courseID *string, usedAt time.Time) {
	t.Helper()
	require.NoError(t, tx.Create(&models.ServiceUsage{
		OrderItemID: orderItemID, BranchID: branchID, CourseID: courseID, UsedAt: usedAt,
	}).Error)
}

// scCourse สร้างคอร์สที่ใช้ของชิ้นนี้ครั้งละ useQty แล้วขาย 1 รายการ
func scCourse(t *testing.T, tx *gorm.DB, stockID string, useQty int) (courseID, orderItemID string) {
	t.Helper()
	ci := mkCourseItem(t, tx, stockID)
	require.NoError(t, tx.Model(&ci).Update("use_qty", useQty).Error)
	return ci.CourseID, mkCourseOrderItem(t, tx, ci.CourseID).ID
}

func scClose(t *testing.T, tx *gorm.DB, id string) int {
	t.Helper()
	status, body := slPost(t, scApp(tx, "admin", ""), closePath(id), map[string]any{"close_reason": "finished"})
	require.Equal(t, http.StatusOK, status, "%v", body)
	return int(body["data"].(map[string]any)["uses_count"].(float64))
}

// hoursAgo คืนเวลาในอดีต เพราะการปิดใช้เวลาปัจจุบันเสมอ
func hoursAgo(h float64) time.Time { return time.Now().Add(-time.Duration(h * float64(time.Hour))) }

func TestUsesCount_ZeroWhenNeverUsed(t *testing.T) {
	tx := newTx(t)
	f := scSetup(t, tx)
	c := mkContainer(t, tx, f.stock.ID, f.branch.ID, hoursAgo(5), false)
	assert.Equal(t, 0, scClose(t, tx, c.ID))
}

func TestUsesCount_CountsPurchasedCourseAndVIP(t *testing.T) {
	tx := newTx(t)
	f := scSetup(t, tx)
	c := mkContainer(t, tx, f.stock.ID, f.branch.ID, hoursAgo(5), false)
	courseID, courseItem := scCourse(t, tx, f.stock.ID, 1)

	scUsage(t, tx, courseItem, f.branch.ID, nil, hoursAgo(4)) // คอร์สที่ซื้อปกติ
	vipItem := mkOrderItem(t, tx, f.stock.ID)                 // รายการที่ไม่มี course_id
	require.Nil(t, vipItem.CourseID)
	scUsage(t, tx, vipItem.ID, f.branch.ID, &courseID, hoursAgo(3)) // VIP

	assert.Equal(t, 2, scClose(t, tx, c.ID))
}

func TestUsesCount_SumsUseQty(t *testing.T) {
	tx := newTx(t)
	f := scSetup(t, tx)
	c := mkContainer(t, tx, f.stock.ID, f.branch.ID, hoursAgo(5), false)
	_, two := scCourse(t, tx, f.stock.ID, 2)
	_, one := scCourse(t, tx, f.stock.ID, 1)

	scUsage(t, tx, two, f.branch.ID, nil, hoursAgo(4))
	scUsage(t, tx, two, f.branch.ID, nil, hoursAgo(3))
	scUsage(t, tx, one, f.branch.ID, nil, hoursAgo(2))

	assert.Equal(t, 5, scClose(t, tx, c.ID), "2 + 2 + 1")
}

func TestUsesCount_IgnoresUnrelatedUsages(t *testing.T) {
	tx := newTx(t)
	f := scSetup(t, tx)
	c := mkContainer(t, tx, f.stock.ID, f.branch.ID, hoursAgo(5), false)
	_, item := scCourse(t, tx, f.stock.ID, 1)
	_, otherStockItem := scCourse(t, tx, mkStock(t, tx, uniqueName("itest-other-jar")).ID, 1)

	scUsage(t, tx, item, f.branch.ID, nil, hoursAgo(6))           // ก่อนเปิด
	scUsage(t, tx, item, f.branch.ID, nil, hoursAgo(-1))          // หลังปิด
	scUsage(t, tx, item, mkBranch(t, tx).ID, nil, hoursAgo(4))    // สาขาอื่น
	scUsage(t, tx, otherStockItem, f.branch.ID, nil, hoursAgo(4)) // คอร์สที่ใช้ของอย่างอื่น

	assert.Equal(t, 0, scClose(t, tx, c.ID))
}

// A เปิด ───────────────────────── ปิด
// B        เปิด ──────── ปิด
// ใช้   1 → A      2 → B       3 → A
func TestUsesCount_Overlap_NewerClosedFirst(t *testing.T) {
	tx := newTx(t)
	f := scSetup(t, tx)
	_, item := scCourse(t, tx, f.stock.ID, 1)
	a := mkContainer(t, tx, f.stock.ID, f.branch.ID, hoursAgo(8), false)
	b := mkContainer(t, tx, f.stock.ID, f.branch.ID, hoursAgo(6), false)
	scUsage(t, tx, item, f.branch.ID, nil, hoursAgo(7))
	scUsage(t, tx, item, f.branch.ID, nil, hoursAgo(5))

	assert.Equal(t, 1, scClose(t, tx, b.ID))
	// ย้อนเวลาปิดของ B ให้มีช่วงที่เหลือ A ใบเดียว แล้วใช้อีกครั้งในช่วงนั้น
	require.NoError(t, tx.Model(&models.StockContainer{}).Where("id = ?", b.ID).Update("closed_at", hoursAgo(3)).Error)
	scUsage(t, tx, item, f.branch.ID, nil, hoursAgo(2))

	assert.Equal(t, 2, scClose(t, tx, a.ID))
}

func TestUsesCount_Overlap_OlderClosedFirst(t *testing.T) {
	tx := newTx(t)
	f := scSetup(t, tx)
	_, item := scCourse(t, tx, f.stock.ID, 1)
	a := mkContainer(t, tx, f.stock.ID, f.branch.ID, hoursAgo(8), false)
	b := mkContainer(t, tx, f.stock.ID, f.branch.ID, hoursAgo(6), false)
	mkContainer(t, tx, f.stock.ID, mkBranch(t, tx).ID, hoursAgo(7.5), false) // กระปุกสาขาอื่นต้องไม่แย่งนับ
	scUsage(t, tx, item, f.branch.ID, nil, hoursAgo(7))
	scUsage(t, tx, item, f.branch.ID, nil, hoursAgo(5))
	scUsage(t, tx, item, f.branch.ID, nil, hoursAgo(4))

	assert.Equal(t, 1, scClose(t, tx, a.ID))
	assert.Equal(t, 2, scClose(t, tx, b.ID))
}

// เปิดเวลาเดียวกันเป๊ะ: การใช้ 1 ครั้งต้องเข้าใบเดียว ไม่ซ้ำ ไม่หาย
func TestUsesCount_SameOpenedAtCountsOnce(t *testing.T) {
	tx := newTx(t)
	f := scSetup(t, tx)
	_, item := scCourse(t, tx, f.stock.ID, 1)
	at := hoursAgo(5)
	a := mkContainer(t, tx, f.stock.ID, f.branch.ID, at, false)
	b := mkContainer(t, tx, f.stock.ID, f.branch.ID, at, false)
	scUsage(t, tx, item, f.branch.ID, nil, hoursAgo(4))

	assert.Equal(t, 1, scClose(t, tx, a.ID)+scClose(t, tx, b.ID))
}
