package employee

import (
	"context"
	"errors"
	"strings"
	"testing"

	"backend/internal/branch"
	"backend/internal/models"
	_package "backend/package"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------- ของปลอม (ไม่แตะ DB) ----------

const (
	openBranchID   = "aaaaaaaa-0000-0000-0000-000000000001"
	openBranch2ID  = "aaaaaaaa-0000-0000-0000-000000000002"
	closedBranchID = "aaaaaaaa-0000-0000-0000-000000000003"
	missingID      = "ffffffff-ffff-ffff-ffff-ffffffffffff"
)

// fakeStore = ตาราง employees ใน memory · updates = UpdateEmployee ถูกเรียกกี่ครั้ง
type fakeStore struct {
	Repository
	rows    map[string]models.Employee
	nextID  int
	updates int
	created int
}

func newFakeStore(rows ...models.Employee) *fakeStore {
	s := &fakeStore{rows: map[string]models.Employee{}}
	for _, r := range rows {
		s.rows[r.ID] = r
	}
	return s
}

func (s *fakeStore) FindEmployeeById(_ context.Context, id string) (*models.Employee, error) {
	e, ok := s.rows[id]
	if !ok {
		return nil, nil
	}
	return &e, nil
}

func (s *fakeStore) CreateEmployee(_ context.Context, e *models.Employee) error {
	s.nextID++
	s.created++
	e.ID = "new-" + string(rune('0'+s.nextID))
	s.rows[e.ID] = *e
	return nil
}

func (s *fakeStore) UpdateEmployee(_ context.Context, id string, fields map[string]any) error {
	s.updates++
	e := s.rows[id]
	for k, v := range fields {
		switch k {
		case "name":
			e.Name = v.(string)
		case "role":
			e.Role = v.(string)
		case "branch_id":
			e.BranchID = v.(string)
		case "is_active":
			e.IsActive = v.(bool)
		}
	}
	s.rows[id] = e
	return nil
}

func (s *fakeStore) ExistsActiveName(_ context.Context, branchId, name, excludeId string) (bool, error) {
	for _, e := range s.rows {
		if e.ID != excludeId && e.BranchID == branchId && e.IsActive && strings.EqualFold(e.Name, name) {
			return true, nil
		}
	}
	return false, nil
}

type fakeBranches struct{ branch.Repository }

func (fakeBranches) FindBranchById(_ context.Context, id string) (*models.Branch, error) {
	switch id {
	case openBranchID:
		return &models.Branch{ID: id, Code: "S1", Name: "สาขา 1", IsActive: true}, nil
	case openBranch2ID:
		return &models.Branch{ID: id, Code: "S2", Name: "สาขา 2", IsActive: true}, nil
	case closedBranchID:
		return &models.Branch{ID: id, Code: "S9", Name: "สาขาปิด", IsActive: false}, nil
	}
	return nil, nil
}

// requireAppError ต้องเป็น AppError รหัสนี้ (ไม่ใช่ error ดิบ = 500) และ detail มีข้อความนี้
func requireAppError(t *testing.T, err error, code, detail string) {
	t.Helper()
	require.Error(t, err)
	var appErr *_package.AppError
	require.True(t, errors.As(err, &appErr), "ต้องเป็น AppError ไม่ใช่ 500: %v", err)
	assert.Equal(t, code, appErr.Code)
	assert.Contains(t, appErr.Detail, detail)
}

func emp(id, name, role, branchID string, active bool) models.Employee {
	return models.Employee{ID: id, Name: name, Role: role, BranchID: branchID, IsActive: active}
}

func strp(s string) *string { return &s }
func boolp(b bool) *bool    { return &b }

// ---------- CreateEmployee ----------

func TestCreateEmployee_Success(t *testing.T) {
	store := newFakeStore()
	svc := NewService(store, fakeBranches{})

	got, err := svc.CreateEmployee(context.Background(), CreateEmployeeRequest{Name: "  สมศรี  ", Role: "TP", BranchID: openBranchID})

	require.NoError(t, err)
	assert.Equal(t, "สมศรี", got.Name, "ตัดช่องว่างหัวท้าย")
	assert.Equal(t, "TP", got.Role)
	assert.True(t, got.IsActive, "พนักงานใหม่ active เสมอ")
	require.NotNil(t, got.Branch)
	assert.Equal(t, "S1", got.Branch.Code)
	assert.Equal(t, 1, store.created)
}

func TestCreateEmployee_Invalid(t *testing.T) {
	long := strings.Repeat("ก", maxNameChars+1)
	cases := []struct {
		name   string
		req    CreateEmployeeRequest
		code   string
		detail string
	}{
		{"ไม่มีชื่อ", CreateEmployeeRequest{Name: "   ", Role: "TP", BranchID: openBranchID}, _package.CodeValidation, "name is required"},
		{"ชื่อยาวเกิน 100 ตัวอักษร", CreateEmployeeRequest{Name: long, Role: "TP", BranchID: openBranchID}, _package.CodeValidation, "at most 100"},
		{"ไม่มีตำแหน่ง", CreateEmployeeRequest{Name: "ก", BranchID: openBranchID}, _package.CodeValidation, "role is required"},
		{"ตำแหน่งผิด", CreateEmployeeRequest{Name: "ก", Role: "boss", BranchID: openBranchID}, _package.CodeValidation, "role must be one of"},
		{"ตำแหน่งตัวพิมพ์ผิด (DB CHECK ตรงตัว)", CreateEmployeeRequest{Name: "ก", Role: "tp", BranchID: openBranchID}, _package.CodeValidation, "role must be one of"},
		{"ไม่มีสาขา", CreateEmployeeRequest{Name: "ก", Role: "TP"}, _package.CodeValidation, "branch_id is required"},
		{"สาขาไม่ใช่ uuid", CreateEmployeeRequest{Name: "ก", Role: "TP", BranchID: "x"}, _package.CodeValidation, "branch_id must be a valid UUID"},
		{"ไม่มีสาขานี้", CreateEmployeeRequest{Name: "ก", Role: "TP", BranchID: missingID}, _package.CodeValidation, "branch not found"},
		{"สาขาปิดแล้ว", CreateEmployeeRequest{Name: "ก", Role: "TP", BranchID: closedBranchID}, _package.CodeValidation, "branch is not active"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			store := newFakeStore()
			_, err := NewService(store, fakeBranches{}).CreateEmployee(context.Background(), c.req)
			requireAppError(t, err, c.code, c.detail)
			assert.Equal(t, 0, store.created, "ต้องไม่บันทึก")
		})
	}
}

// ชื่อเต็ม 100 ตัวอักษรไทย (300 byte) ต้องผ่าน: นับตัวอักษร ไม่ใช่ byte
func TestCreateEmployee_NameLimitCountsCharacters(t *testing.T) {
	_, err := NewService(newFakeStore(), fakeBranches{}).CreateEmployee(context.Background(),
		CreateEmployeeRequest{Name: strings.Repeat("ก", maxNameChars), Role: "TP", BranchID: openBranchID})
	require.NoError(t, err)
}

func TestCreateEmployee_DuplicateName(t *testing.T) {
	cases := []struct {
		name     string
		existing models.Employee
		newName  string
		wantErr  bool
	}{
		{"ชื่อซ้ำ active สาขาเดียวกัน → 409", emp("e1", "Somsri", "TP", openBranchID, true), "Somsri", true},
		{"ต่างแค่ตัวพิมพ์ → 409", emp("e1", "Somsri", "TP", openBranchID, true), "somsri", true},
		{"ชื่อซ้ำแต่คนเดิมปิดใช้งานแล้ว → ได้", emp("e1", "Somsri", "TP", openBranchID, false), "Somsri", false},
		{"ชื่อซ้ำแต่คนละสาขา → ได้", emp("e1", "Somsri", "TP", openBranch2ID, true), "Somsri", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			store := newFakeStore(c.existing)
			_, err := NewService(store, fakeBranches{}).CreateEmployee(context.Background(),
				CreateEmployeeRequest{Name: c.newName, Role: "consult", BranchID: openBranchID})
			if c.wantErr {
				requireAppError(t, err, _package.CodeConflict, "already exists")
				assert.Equal(t, 0, store.created)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

// ---------- UpdateEmployee ----------

const somsriID = "bbbbbbbb-0000-0000-0000-000000000001"

func TestUpdateEmployee_EditFields(t *testing.T) {
	store := newFakeStore(emp(somsriID, "สมศรี", "TP", openBranchID, true))
	svc := NewService(store, fakeBranches{})

	got, err := svc.UpdateEmployee(context.Background(), somsriID, UpdateEmployeeRequest{
		Name: strp(" สมศรี ใจดี "), Role: strp("manager"), BranchID: strp(openBranch2ID),
	})

	require.NoError(t, err)
	assert.Equal(t, "สมศรี ใจดี", got.Name)
	assert.Equal(t, "manager", got.Role)
	assert.Equal(t, openBranch2ID, got.BranchID)
	require.NotNil(t, got.Branch)
	assert.Equal(t, "S2", got.Branch.Code, "response ต้องเป็นสาขาใหม่")
	assert.True(t, got.IsActive, "ไม่ได้ส่ง is_active = ไม่แก้")
	assert.Equal(t, store.rows[somsriID].Name, "สมศรี ใจดี", "บันทึกจริง")
}

// แก้เฉพาะช่องที่ส่ง ช่องอื่นต้องเท่าเดิม
func TestUpdateEmployee_OnlySentFields(t *testing.T) {
	store := newFakeStore(emp(somsriID, "สมศรี", "TP", openBranchID, true))

	_, err := NewService(store, fakeBranches{}).UpdateEmployee(context.Background(), somsriID, UpdateEmployeeRequest{Role: strp("consult")})

	require.NoError(t, err)
	assert.Equal(t, emp(somsriID, "สมศรี", "consult", openBranchID, true), store.rows[somsriID])
}

func TestUpdateEmployee_DeactivateAndReactivate(t *testing.T) {
	store := newFakeStore(emp(somsriID, "สมศรี", "TP", openBranchID, true))
	svc := NewService(store, fakeBranches{})

	got, err := svc.UpdateEmployee(context.Background(), somsriID, UpdateEmployeeRequest{IsActive: boolp(false)})
	require.NoError(t, err)
	assert.False(t, got.IsActive)
	assert.False(t, store.rows[somsriID].IsActive, "ปิดใช้งาน = is_active false ไม่ลบแถว")

	got, err = svc.UpdateEmployee(context.Background(), somsriID, UpdateEmployeeRequest{IsActive: boolp(true)})
	require.NoError(t, err)
	assert.True(t, got.IsActive, "เปิดใช้งานกลับได้")
}

// ฟอร์มส่งทุกช่องกลับมาแม้ไม่ได้แก้: ค่าเท่าเดิม = ไม่ต้องเขียน DB
func TestUpdateEmployee_NothingChangedSkipsWrite(t *testing.T) {
	store := newFakeStore(emp(somsriID, "สมศรี", "TP", openBranchID, true))

	_, err := NewService(store, fakeBranches{}).UpdateEmployee(context.Background(), somsriID, UpdateEmployeeRequest{
		Name: strp("สมศรี"), Role: strp("TP"), BranchID: strp(strings.ToUpper(openBranchID)), IsActive: boolp(true),
	})

	require.NoError(t, err)
	assert.Equal(t, 0, store.updates)
}

// พนักงานในสาขาที่ปิดไปแล้ว: ฟอร์มส่งสาขาเดิมกลับมา ต้องยังแก้ชื่อ/ปิดใช้งานได้ (ไม่โดน "branch is not active")
func TestUpdateEmployee_InClosedBranchStillEditable(t *testing.T) {
	store := newFakeStore(emp(somsriID, "สมศรี", "TP", closedBranchID, true))

	got, err := NewService(store, fakeBranches{}).UpdateEmployee(context.Background(), somsriID, UpdateEmployeeRequest{
		Name: strp("สมศรี 2"), BranchID: strp(closedBranchID), IsActive: boolp(false),
	})

	require.NoError(t, err)
	assert.Equal(t, "สมศรี 2", got.Name)
	assert.False(t, got.IsActive)
}

func TestUpdateEmployee_Invalid(t *testing.T) {
	cases := []struct {
		name   string
		id     string
		req    UpdateEmployeeRequest
		code   string
		detail string
	}{
		{"id ไม่ใช่ uuid", "x", UpdateEmployeeRequest{Role: strp("TP")}, _package.CodeValidation, "id must be a valid UUID"},
		{"ไม่มีช่องที่แก้ได้เลย", somsriID, UpdateEmployeeRequest{}, _package.CodeValidation, "at least one of"},
		{"ไม่มีพนักงานคนนี้", missingID, UpdateEmployeeRequest{Role: strp("TP")}, _package.CodeNotFound, missingID},
		{"ชื่อว่าง", somsriID, UpdateEmployeeRequest{Name: strp(" ")}, _package.CodeValidation, "name is required"},
		{"ตำแหน่งผิด", somsriID, UpdateEmployeeRequest{Role: strp("boss")}, _package.CodeValidation, "role must be one of"},
		{"สาขาว่าง", somsriID, UpdateEmployeeRequest{BranchID: strp("")}, _package.CodeValidation, "branch_id is required"},
		{"ย้ายไปสาขาที่ไม่มี", somsriID, UpdateEmployeeRequest{BranchID: strp(missingID)}, _package.CodeValidation, "branch not found"},
		{"ย้ายไปสาขาที่ปิด", somsriID, UpdateEmployeeRequest{BranchID: strp(closedBranchID)}, _package.CodeValidation, "branch is not active"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			before := emp(somsriID, "สมศรี", "TP", openBranchID, true)
			store := newFakeStore(before)

			_, err := NewService(store, fakeBranches{}).UpdateEmployee(context.Background(), c.id, c.req)

			requireAppError(t, err, c.code, c.detail)
			assert.Equal(t, 0, store.updates, "ต้องไม่เขียน DB")
			assert.Equal(t, before, store.rows[somsriID], "ข้อมูลเดิมต้องไม่เปลี่ยน")
		})
	}
}

// ชื่อซ้ำ: เช็กเฉพาะตอนผลลัพธ์ active และชื่อ/สาขา/สถานะเปลี่ยน
func TestUpdateEmployee_DuplicateName(t *testing.T) {
	const otherID = "bbbbbbbb-0000-0000-0000-000000000002"
	cases := []struct {
		name    string
		target  models.Employee // คนที่ถูกแก้
		other   models.Employee // คนที่มีอยู่แล้ว
		req     UpdateEmployeeRequest
		wantErr bool
	}{
		{"เปลี่ยนชื่อไปชนคน active สาขาเดียวกัน → 409",
			emp(somsriID, "สมศรี", "TP", openBranchID, true), emp(otherID, "สมหญิง", "TP", openBranchID, true),
			UpdateEmployeeRequest{Name: strp("สมหญิง")}, true},
		{"ย้ายไปสาขาที่มีชื่อนี้ active อยู่ → 409",
			emp(somsriID, "สมศรี", "TP", openBranchID, true), emp(otherID, "สมศรี", "TP", openBranch2ID, true),
			UpdateEmployeeRequest{BranchID: strp(openBranch2ID)}, true},
		{"เปิดใช้งานกลับ ขณะที่มีคน active ชื่อเดียวกันแล้ว → 409",
			emp(somsriID, "สมศรี", "TP", openBranchID, false), emp(otherID, "สมศรี", "TP", openBranchID, true),
			UpdateEmployeeRequest{IsActive: boolp(true)}, true},
		// ข้อมูลเก่าใน DB ซ้ำกันอยู่แล้ว: แก้อย่างอื่นต้องไม่ติด
		{"ชื่อซ้ำอยู่ก่อนแล้ว แก้แค่ตำแหน่ง → ได้",
			emp(somsriID, "สมศรี", "TP", openBranchID, true), emp(otherID, "สมศรี", "TP", openBranchID, true),
			UpdateEmployeeRequest{Role: strp("manager")}, false},
		{"ชื่อซ้ำอยู่ก่อนแล้ว ปิดใช้งาน → ได้",
			emp(somsriID, "สมศรี", "TP", openBranchID, true), emp(otherID, "สมศรี", "TP", openBranchID, true),
			UpdateEmployeeRequest{IsActive: boolp(false)}, false},
		{"เปลี่ยนชื่อไปชนคนที่ปิดใช้งานแล้ว → ได้",
			emp(somsriID, "สมศรี", "TP", openBranchID, true), emp(otherID, "สมหญิง", "TP", openBranchID, false),
			UpdateEmployeeRequest{Name: strp("สมหญิง")}, false},
		{"เปลี่ยนแค่ตัวพิมพ์ของชื่อตัวเอง → ได้ (ไม่นับตัวเอง)",
			emp(somsriID, "Somsri", "TP", openBranchID, true), emp(otherID, "สมหญิง", "TP", openBranchID, true),
			UpdateEmployeeRequest{Name: strp("SOMSRI")}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			store := newFakeStore(c.target, c.other)
			_, err := NewService(store, fakeBranches{}).UpdateEmployee(context.Background(), somsriID, c.req)
			if c.wantErr {
				requireAppError(t, err, _package.CodeConflict, "already exists")
				assert.Equal(t, 0, store.updates)
				assert.Equal(t, c.target, store.rows[somsriID], "ข้อมูลเดิมต้องไม่เปลี่ยน")
			} else {
				require.NoError(t, err)
			}
		})
	}
}
