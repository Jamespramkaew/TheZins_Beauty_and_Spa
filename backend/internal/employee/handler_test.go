package employee

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"backend/internal/currentuser"
	"backend/internal/middleware"
	"backend/internal/models"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	branchA = "11111111-1111-1111-1111-111111111111"
	branchB = "22222222-2222-2222-2222-222222222222"
)

type mockRepo struct {
	Repository
	calls      int
	lastBranch string
	lastActive *bool // nil = ขอทั้งหมด
}

func (m *mockRepo) ListEmployees(_ context.Context, f ListFilter) ([]models.Employee, error) {
	m.calls++
	m.lastBranch = f.BranchID
	m.lastActive = f.Active
	return []models.Employee{{
		ID: "e1", Name: "สมหญิง", Role: "TP", BranchID: branchA, IsActive: true,
		Branch: &models.Branch{ID: branchA, Code: "S1", Name: "สาขา 1", IsActive: true},
	}}, nil
}

// activeFilter อ่านค่าตัวกรองสถานะที่ส่งไป repository: "true" / "false" / "all"
func activeFilter(t *testing.T, repo *mockRepo) string {
	t.Helper()
	require.Equal(t, 1, repo.calls, "ต้องเรียก repository 1 ครั้ง")
	if repo.lastActive == nil {
		return "all"
	}
	if *repo.lastActive {
		return "true"
	}
	return "false"
}

func newTestApp(repo Repository, user *currentuser.CurrentUser) *fiber.App {
	app := fiber.New()
	fakeAuth := func(c fiber.Ctx) error {
		if user != nil {
			currentuser.Set(c, user)
		}
		return c.Next()
	}
	// service จริง + repository ปลอม: เทสต์ครอบทั้ง handler และกติกาใน service
	NewHandler(NewService(repo, nil)).registerRoutes(app.Group("/api"), fakeAuth)
	return app
}

func get(t *testing.T, app *fiber.App, url string) (int, map[string]any) {
	t.Helper()
	resp, err := app.Test(httptest.NewRequest(http.MethodGet, url, nil))
	require.NoError(t, err)
	defer resp.Body.Close()
	var body map[string]any
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	return resp.StatusCode, body
}

func TestGetActiveEmployees_AdminCanFilterBranch(t *testing.T) {
	repo := &mockRepo{}
	app := newTestApp(repo, &currentuser.CurrentUser{Role: "admin"})

	status, body := get(t, app, "/api/employees?branch_id="+branchB)

	assert.Equal(t, http.StatusOK, status)
	assert.Equal(t, branchB, repo.lastBranch)
	data := body["data"].([]any)
	require.Len(t, data, 1)
	assert.Equal(t, "สมหญิง", data[0].(map[string]any)["name"])
}

func TestGetActiveEmployees_AdminWithoutBranchSeesAll(t *testing.T) {
	repo := &mockRepo{}
	app := newTestApp(repo, &currentuser.CurrentUser{Role: "admin"})

	status, _ := get(t, app, "/api/employees")

	assert.Equal(t, http.StatusOK, status)
	assert.Equal(t, "", repo.lastBranch)
}

func TestGetActiveEmployees_BranchAccountLockedToOwnBranch(t *testing.T) {
	repo := &mockRepo{}
	own := branchA
	app := newTestApp(repo, &currentuser.CurrentUser{Role: "branch", BranchID: &own})

	// ส่งสาขาอื่นมา ต้องถูกเมินและใช้สาขาของตัวเองแทน
	status, _ := get(t, app, "/api/employees?branch_id="+branchB)

	assert.Equal(t, http.StatusOK, status)
	assert.Equal(t, branchA, repo.lastBranch)
}

func TestGetActiveEmployees_BranchAccountWithoutBranchForbidden(t *testing.T) {
	repo := &mockRepo{}
	app := newTestApp(repo, &currentuser.CurrentUser{Role: "branch"})

	status, _ := get(t, app, "/api/employees")

	assert.Equal(t, http.StatusForbidden, status)
	assert.Equal(t, 0, repo.calls)
}

func TestGetActiveEmployees_InvalidBranchID(t *testing.T) {
	repo := &mockRepo{}
	app := newTestApp(repo, &currentuser.CurrentUser{Role: "admin"})

	status, _ := get(t, app, "/api/employees?branch_id=not-a-uuid")

	assert.Equal(t, http.StatusBadRequest, status)
	assert.Equal(t, 0, repo.calls)
}

func TestGetActiveEmployees_NoUser(t *testing.T) {
	app := newTestApp(&mockRepo{}, nil)

	status, _ := get(t, app, "/api/employees")

	assert.Equal(t, http.StatusUnauthorized, status)
}

// ---------- ?active= (Phase 2: หน้าจัดการพนักงานของ admin ต้องเห็นคนที่ปิดใช้งานด้วย) ----------

// ไม่ส่ง active = เฉพาะที่ใช้งาน (ค่าเดิมก่อนมีช่องนี้ ช่องเลือกพนักงานทุกหน้าพึ่งค่านี้)
func TestListEmployees_DefaultIsActiveOnly(t *testing.T) {
	for name, user := range map[string]*currentuser.CurrentUser{
		"admin":     {Role: "admin"},
		"บัญชีสาขา": {Role: "branch", BranchID: ptr(branchA)},
	} {
		t.Run(name, func(t *testing.T) {
			repo := &mockRepo{}
			status, _ := get(t, newTestApp(repo, user), "/api/employees")

			assert.Equal(t, http.StatusOK, status)
			assert.Equal(t, "true", activeFilter(t, repo))
		})
	}
}

// admin เลือกสถานะได้ (ตัวพิมพ์ใหญ่/เล็กไม่สำคัญ)
func TestListEmployees_AdminChoosesActive(t *testing.T) {
	cases := map[string]string{"true": "true", "false": "false", "all": "all", "ALL": "all", " false ": "false"}
	for param, want := range cases {
		t.Run(param, func(t *testing.T) {
			repo := &mockRepo{}
			app := newTestApp(repo, &currentuser.CurrentUser{Role: "admin"})

			status, _ := get(t, app, "/api/employees?active="+url.QueryEscape(param))

			assert.Equal(t, http.StatusOK, status)
			assert.Equal(t, want, activeFilter(t, repo))
		})
	}
}

// บัญชีสาขาส่ง active=all/false มา → ถูกเมิน ยังได้แค่ active ของสาขาตัวเอง
// (กันพนักงานที่ปิดแล้วโผล่ในช่องเลือก)
func TestListEmployees_BranchAccountCannotSeeInactive(t *testing.T) {
	for _, param := range []string{"all", "false", "nonsense"} {
		t.Run(param, func(t *testing.T) {
			repo := &mockRepo{}
			app := newTestApp(repo, &currentuser.CurrentUser{Role: "branch", BranchID: ptr(branchA)})

			status, _ := get(t, app, "/api/employees?active="+param+"&branch_id="+branchB)

			assert.Equal(t, http.StatusOK, status)
			assert.Equal(t, "true", activeFilter(t, repo))
			assert.Equal(t, branchA, repo.lastBranch)
		})
	}
}

func TestListEmployees_AdminInvalidActive(t *testing.T) {
	repo := &mockRepo{}
	app := newTestApp(repo, &currentuser.CurrentUser{Role: "admin"})

	status, body := get(t, app, "/api/employees?active=yes")

	assert.Equal(t, http.StatusBadRequest, status)
	errData := body["data"].([]any)[0].(map[string]any)["error"].(map[string]any)
	assert.Contains(t, errData["details"], "active must be one of")
	assert.Equal(t, 0, repo.calls)
}

// response มี is_active และสาขา (หน้า admin แสดงชื่อสาขาได้แม้สาขาปิดไปแล้ว)
func TestListEmployees_ResponseHasStatusAndBranch(t *testing.T) {
	app := newTestApp(&mockRepo{}, &currentuser.CurrentUser{Role: "admin"})

	_, body := get(t, app, "/api/employees?active=all")

	data := body["data"].([]any)
	require.Len(t, data, 1)
	emp := data[0].(map[string]any)
	assert.Equal(t, true, emp["is_active"])
	assert.Equal(t, branchA, emp["branch_id"], "ช่องเดิมต้องยังอยู่")
	branch := emp["branch"].(map[string]any)
	assert.Equal(t, "S1", branch["code"])
	assert.Equal(t, "สาขา 1", branch["name"])
}

func ptr(s string) *string { return &s }

// ---------- POST / PATCH: ด่านสิทธิ์ (Phase 3) ----------

// spyService จด call ไว้ ใช้ดูว่า request ผ่านด่านไปถึง service ไหม
type spyService struct {
	Service
	called bool
}

func (s *spyService) ListEmployees(context.Context, *currentuser.CurrentUser, ListEmployeesQuery) ([]EmployeeResponse, error) {
	s.called = true
	return []EmployeeResponse{}, nil
}

func (s *spyService) CreateEmployee(context.Context, CreateEmployeeRequest) (EmployeeResponse, error) {
	s.called = true
	return EmployeeResponse{ID: "new"}, nil
}

func (s *spyService) UpdateEmployee(context.Context, string, UpdateEmployeeRequest) (EmployeeResponse, error) {
	s.called = true
	return EmployeeResponse{ID: "e1"}, nil
}

func newSpyApp(svc Service, auth fiber.Handler) *fiber.App {
	app := fiber.New()
	NewHandler(svc).registerRoutes(app.Group("/api"), auth)
	return app
}

func fakeAuthAs(user *currentuser.CurrentUser) fiber.Handler {
	return func(c fiber.Ctx) error {
		currentuser.Set(c, user)
		return c.Next()
	}
}

const employeePath = "/api/employees/00000000-0000-0000-0000-000000000001"

func writeRequests() map[string]func() *http.Request {
	jsonReq := func(method, path, body string) func() *http.Request {
		return func() *http.Request {
			r := httptest.NewRequest(method, path, strings.NewReader(body))
			r.Header.Set("Content-Type", "application/json")
			return r
		}
	}
	return map[string]func() *http.Request{
		"POST create":      jsonReq(http.MethodPost, "/api/employees", `{"name":"สมศรี","role":"TP","branch_id":"`+branchA+`"}`),
		"PATCH edit":       jsonReq(http.MethodPatch, employeePath, `{"role":"manager"}`),
		"PATCH deactivate": jsonReq(http.MethodPatch, employeePath, `{"is_active":false}`),
	}
}

// บัญชีสาขาเรียก API ตรง → 403 ทุกเส้นทางที่เขียน และไม่ถึง service (เงื่อนไขเสร็จของ #52)
func TestEmployeeWrite_BranchAccountForbidden(t *testing.T) {
	for name, req := range writeRequests() {
		t.Run(name, func(t *testing.T) {
			svc := &spyService{}
			app := newSpyApp(svc, fakeAuthAs(&currentuser.CurrentUser{ID: "u1", Role: "branch", BranchID: ptr(branchA)}))

			resp, err := app.Test(req())
			require.NoError(t, err)
			defer resp.Body.Close()

			assert.Equal(t, http.StatusForbidden, resp.StatusCode)
			assert.False(t, svc.called, "ด่าน admin ต้องกันก่อนถึง service")
		})
	}
}

// ไม่มี session (AuthMiddleware ตัวจริง) → 401 และไม่ถึง service
func TestEmployeeWrite_NoSessionUnauthorized(t *testing.T) {
	for name, req := range writeRequests() {
		t.Run(name, func(t *testing.T) {
			svc := &spyService{}
			app := newSpyApp(svc, middleware.AuthMiddleware)

			resp, err := app.Test(req())
			require.NoError(t, err)
			defer resp.Body.Close()

			assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
			assert.False(t, svc.called)
		})
	}
}

// admin → ถึง service · POST = 201 · PATCH = 200
func TestEmployeeWrite_AdminAllowed(t *testing.T) {
	want := map[string]int{"POST create": http.StatusCreated, "PATCH edit": http.StatusOK, "PATCH deactivate": http.StatusOK}
	for name, req := range writeRequests() {
		t.Run(name, func(t *testing.T) {
			svc := &spyService{}
			app := newSpyApp(svc, fakeAuthAs(&currentuser.CurrentUser{ID: "a1", Role: "admin"}))

			resp, err := app.Test(req())
			require.NoError(t, err)
			defer resp.Body.Close()

			assert.Equal(t, want[name], resp.StatusCode)
			assert.True(t, svc.called)
		})
	}
}

// ด่าน admin อยู่ทีละเส้นทาง ไม่ใช่ที่ group: บัญชีสาขายังเรียก GET ได้
func TestEmployeeRead_BranchAccountStillAllowed(t *testing.T) {
	svc := &spyService{}
	app := newSpyApp(svc, fakeAuthAs(&currentuser.CurrentUser{ID: "u1", Role: "branch", BranchID: ptr(branchA)}))

	resp, err := app.Test(httptest.NewRequest(http.MethodGet, "/api/employees", nil))
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.True(t, svc.called)
}

// body ผิด → 400 ไม่ถึง service (ว่าง · {} · ชนิดข้อมูลผิด)
func TestEmployeeWrite_BadBody(t *testing.T) {
	cases := map[string]struct{ method, path, body string }{
		"POST ไม่มี body": {http.MethodPost, "/api/employees", ""},
		"PATCH {}":        {http.MethodPatch, employeePath, `{}`},
		"PATCH is_active เป็นข้อความ": {http.MethodPatch, employeePath, `{"is_active":"no"}`},
		"POST name เป็นตัวเลข":        {http.MethodPost, "/api/employees", `{"name":123}`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			svc := &spyService{}
			app := newSpyApp(svc, fakeAuthAs(&currentuser.CurrentUser{ID: "a1", Role: "admin"}))
			r := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
			r.Header.Set("Content-Type", "application/json")

			resp, err := app.Test(r)
			require.NoError(t, err)
			defer resp.Body.Close()

			assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
			assert.False(t, svc.called)
		})
	}
}
