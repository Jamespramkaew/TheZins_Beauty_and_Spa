//go:build integration

package integration

import (
	"strings"
	"testing"

	"backend/internal/branch"
	"backend/internal/currentuser"
	"backend/internal/employee"
	"backend/internal/models"
	_package "backend/package"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// employeeEnv สาขา 1 แห่ง: พนักงานใช้งาน 1 คน + ปิดใช้งาน 1 คน
type employeeEnv struct {
	tx       *gorm.DB
	svc      employee.Service
	branch   models.Branch
	active   models.Employee
	inactive models.Employee
}

func newEmployeeEnv(t *testing.T) employeeEnv {
	t.Helper()
	tx := newTx(t)
	e := employeeEnv{tx: tx, svc: employee.NewService(employee.NewRepository(tx), branch.NewRepository(tx))}
	e.branch = mkBranch(t, tx)
	e.active = mkEmployee(t, tx, e.branch.ID, "consult")
	e.inactive = mkEmployee(t, tx, e.branch.ID, "TP")
	require.NoError(t, tx.Model(&e.inactive).Update("is_active", false).Error)
	return e
}

var adminUser = &currentuser.CurrentUser{ID: "itest-admin", Username: "itest-admin", Role: "admin"}

// idsOf รายการ id ในผลลัพธ์
func idsOf(list []employee.EmployeeResponse) []string {
	ids := make([]string, 0, len(list))
	for _, e := range list {
		ids = append(ids, e.ID)
	}
	return ids
}

// admin เลือกสถานะได้ · ไม่ส่ง = เฉพาะที่ใช้งาน (ค่าเดิมที่ช่องเลือกพนักงานพึ่ง)
func TestEmployeeList_AdminActiveFilter(t *testing.T) {
	e := newEmployeeEnv(t)

	cases := []struct {
		active string
		want   []string
	}{
		{"", []string{e.active.ID}},
		{"true", []string{e.active.ID}},
		{"false", []string{e.inactive.ID}},
		{"all", []string{e.active.ID, e.inactive.ID}},
	}
	for _, c := range cases {
		t.Run("active="+c.active, func(t *testing.T) {
			list, err := e.svc.ListEmployees(ctx, adminUser, employee.ListEmployeesQuery{BranchID: e.branch.ID, Active: c.active})
			require.NoError(t, err)
			assert.ElementsMatch(t, c.want, idsOf(list))
		})
	}
}

// response มีสถานะและสาขา แม้สาขาจะปิดใช้งานไปแล้ว
func TestEmployeeList_IncludesStatusAndClosedBranch(t *testing.T) {
	e := newEmployeeEnv(t)
	require.NoError(t, e.tx.Model(&e.branch).Update("is_active", false).Error)

	list, err := e.svc.ListEmployees(ctx, adminUser, employee.ListEmployeesQuery{BranchID: e.branch.ID, Active: "all"})
	require.NoError(t, err)
	require.Len(t, list, 2)

	for _, emp := range list {
		require.NotNil(t, emp.Branch, "ต้องมีข้อมูลสาขา")
		assert.Equal(t, e.branch.Code, emp.Branch.Code)
		assert.False(t, emp.Branch.IsActive, "สาขาปิดแล้วต้องยังแสดงได้")
		assert.Equal(t, emp.ID == e.active.ID, emp.IsActive)
	}
}

// บัญชีสาขาส่ง active=all + สาขาอื่นมา → ยังได้แค่พนักงาน active ของสาขาตัวเอง
func TestEmployeeList_BranchAccountOnlyOwnActive(t *testing.T) {
	e := newEmployeeEnv(t)
	other := mkBranch(t, e.tx)
	mkEmployee(t, e.tx, other.ID, "manager")
	user := &currentuser.CurrentUser{ID: "itest", Username: "itest", Role: "branch", BranchID: &e.branch.ID}

	list, err := e.svc.ListEmployees(ctx, user, employee.ListEmployeesQuery{BranchID: other.ID, Active: "all"})
	require.NoError(t, err)
	assert.Equal(t, []string{e.active.ID}, idsOf(list))
}

// ---------- เพิ่ม / แก้ / ปิดใช้งาน กับ DB จริง (Phase 3) ----------

// reloadEmployee อ่านแถวจาก DB ตรง (ไม่ผ่าน service)
func reloadEmployee(t *testing.T, tx *gorm.DB, id string) models.Employee {
	t.Helper()
	var e models.Employee
	require.NoError(t, tx.First(&e, "id = ?", id).Error)
	return e
}

func TestEmployeeCreate_SavesRow(t *testing.T) {
	e := newEmployeeEnv(t)
	name := uniqueName("itest-new")

	got, err := e.svc.CreateEmployee(ctx, employee.CreateEmployeeRequest{Name: " " + name + " ", Role: "manager", BranchID: e.branch.ID})
	require.NoError(t, err)

	row := reloadEmployee(t, e.tx, got.ID)
	assert.Equal(t, name, row.Name)
	assert.Equal(t, "manager", row.Role)
	assert.Equal(t, e.branch.ID, row.BranchID)
	assert.True(t, row.IsActive)
	assert.False(t, row.CreatedAt.IsZero(), "created_at ต้องถูกเติม")
}

// is_active = false ต้องถึง DB จริง (GORM ข้ามค่า false ถ้าอัปเดตด้วย struct)
func TestEmployeeUpdate_DeactivatePersists(t *testing.T) {
	e := newEmployeeEnv(t)

	_, err := e.svc.UpdateEmployee(ctx, e.active.ID, employee.UpdateEmployeeRequest{IsActive: boolPtr(false)})
	require.NoError(t, err)

	row := reloadEmployee(t, e.tx, e.active.ID)
	assert.False(t, row.IsActive)
	assert.Equal(t, e.active.Name, row.Name, "ช่องอื่นไม่เปลี่ยน")
	assert.Equal(t, e.active.Role, row.Role)
	assert.Equal(t, e.active.BranchID, row.BranchID)
}

func TestEmployeeUpdate_EditAndMoveBranch(t *testing.T) {
	e := newEmployeeEnv(t)
	other := mkBranch(t, e.tx)
	newName := uniqueName("itest-renamed")

	got, err := e.svc.UpdateEmployee(ctx, e.active.ID, employee.UpdateEmployeeRequest{
		Name: &newName, Role: strPtr("manager"), BranchID: &other.ID,
	})
	require.NoError(t, err)
	require.NotNil(t, got.Branch)
	assert.Equal(t, other.Code, got.Branch.Code)

	row := reloadEmployee(t, e.tx, e.active.ID)
	assert.Equal(t, newName, row.Name)
	assert.Equal(t, "manager", row.Role)
	assert.Equal(t, other.ID, row.BranchID)
	assert.True(t, row.IsActive)
}

// ชื่อซ้ำเช็กด้วย SQL จริง (LOWER) · คนที่ปิดแล้วไม่นับ
func TestEmployee_DuplicateNameInDB(t *testing.T) {
	e := newEmployeeEnv(t)

	_, err := e.svc.CreateEmployee(ctx, employee.CreateEmployeeRequest{Name: strings.ToUpper(e.active.Name), Role: "TP", BranchID: e.branch.ID})
	requireConflict(t, err)

	_, err = e.svc.CreateEmployee(ctx, employee.CreateEmployeeRequest{Name: e.inactive.Name, Role: "TP", BranchID: e.branch.ID})
	require.NoError(t, err, "ชื่อซ้ำกับคนที่ปิดใช้งานแล้ว = ได้")

	// ตอนนี้มีคน active ชื่อเดียวกับ e.inactive แล้ว → เปิดใช้งาน e.inactive กลับไม่ได้
	_, err = e.svc.UpdateEmployee(ctx, e.inactive.ID, employee.UpdateEmployeeRequest{IsActive: boolPtr(true)})
	requireConflict(t, err)
	assert.False(t, reloadEmployee(t, e.tx, e.inactive.ID).IsActive, "ต้องยังปิดอยู่")
}

// เงื่อนไขเสร็จของ #52: ปิดใช้งานผ่าน API แล้ว → ไม่อยู่ในช่องเลือก และหน้าขายใช้คนนี้ไม่ได้
func TestEmployee_DeactivatedDisappearsAndIsRejected(t *testing.T) {
	s := newSellerEnv(t) // บิลพร้อมขายจาก order_test.go (พนักงาน empA/empB/empC สาขาเดียวกัน)
	empSvc := employee.NewService(employee.NewRepository(s.tx), branch.NewRepository(s.tx))

	_, err := empSvc.UpdateEmployee(ctx, s.empB.ID, employee.UpdateEmployeeRequest{IsActive: boolPtr(false)})
	require.NoError(t, err)

	// ช่องเลือกพนักงาน (GET /api/employees ของบัญชีสาขา)
	list, err := empSvc.ListEmployees(ctx, s.user, employee.ListEmployeesQuery{})
	require.NoError(t, err)
	assert.NotContains(t, idsOf(list), s.empB.ID, "คนที่ปิดแล้วต้องไม่อยู่ในช่องเลือก")
	assert.Contains(t, idsOf(list), s.empA.ID)

	// เป็นคนขาย → 400
	_, err = s.svc.Create(ctx, s.user, s.request([]string{s.empA.ID}, []string{s.empB.ID}))
	requireValidation(t, err, "seller must be an active employee")

	// เป็นพนักงานเปิดบิล → 400
	req := s.request([]string{s.empA.ID}, []string{s.empC.ID})
	req.EmployeeID = s.empB.ID
	_, err = s.svc.Create(ctx, s.user, req)
	requireValidation(t, err, "employee must be an active employee")

	// เปิดใช้งานกลับ → ขายได้อีกครั้ง
	_, err = empSvc.UpdateEmployee(ctx, s.empB.ID, employee.UpdateEmployeeRequest{IsActive: boolPtr(true)})
	require.NoError(t, err)
	_, err = s.svc.Create(ctx, s.user, s.request([]string{s.empA.ID}, []string{s.empB.ID}))
	require.NoError(t, err)
}

func requireConflict(t *testing.T, err error) {
	t.Helper()
	var appErr *_package.AppError
	require.ErrorAs(t, err, &appErr)
	assert.Equal(t, _package.CodeConflict, appErr.Code)
}

func requireValidation(t *testing.T, err error, detail string) {
	t.Helper()
	var appErr *_package.AppError
	require.ErrorAs(t, err, &appErr)
	assert.Equal(t, _package.CodeValidation, appErr.Code)
	assert.Contains(t, appErr.Detail, detail)
}

func boolPtr(b bool) *bool    { return &b }
func strPtr(s string) *string { return &s }
