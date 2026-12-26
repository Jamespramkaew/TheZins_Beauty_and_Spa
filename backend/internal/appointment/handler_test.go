package appointment

import (
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"backend/internal/currentuser"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// handler test ไม่แตะฐานข้อมูล: ดูว่า query ถูกส่งต่อครบ และหน้าตา JSON ที่หน้าเว็บจะได้
type mockService struct {
	gotUser   *currentuser.CurrentUser
	gotQuery  ListAppointmentsQuery
	gotCreate *CreateAppointmentRequest
	gotID     string
	gotUpdate *UpdateAppointmentRequest
	gotStatus *UpdateStatusRequest
	deleteErr error
}

func (m *mockService) Update(_ context.Context, user *currentuser.CurrentUser, id string, req UpdateAppointmentRequest) (AppointmentResponse, error) {
	m.gotUser, m.gotID, m.gotUpdate = user, id, &req
	return AppointmentResponse{ID: id, Status: "booked", Staff: []StaffInfo{}}, nil
}

func (m *mockService) UpdateStatus(_ context.Context, user *currentuser.CurrentUser, id string, req UpdateStatusRequest) (AppointmentResponse, error) {
	m.gotUser, m.gotID, m.gotStatus = user, id, &req
	return AppointmentResponse{ID: id, Status: req.Status, Staff: []StaffInfo{}}, nil
}

func (m *mockService) Delete(_ context.Context, user *currentuser.CurrentUser, id string) error {
	m.gotUser, m.gotID = user, id
	return m.deleteErr
}

func (m *mockService) Create(_ context.Context, user *currentuser.CurrentUser, req CreateAppointmentRequest) (AppointmentResponse, error) {
	m.gotUser, m.gotCreate = user, &req
	return AppointmentResponse{ID: "new-id", Status: "booked", Staff: []StaffInfo{}}, nil
}

func (m *mockService) ListByDay(_ context.Context, user *currentuser.CurrentUser, q ListAppointmentsQuery) (DayAppointments, error) {
	m.gotUser, m.gotQuery = user, q
	return DayAppointments{Date: "2026-12-24", Appointments: []AppointmentResponse{}}, nil
}

func newApp(svc Service, auth fiber.Handler) *fiber.App {
	app := fiber.New()
	NewHandler(svc).registerRoutes(app.Group("/api"), auth)
	return app
}

func fakeAuth(user *currentuser.CurrentUser) fiber.Handler {
	return func(c fiber.Ctx) error {
		currentuser.Set(c, user)
		return c.Next()
	}
}

func TestListAppointments_PassesQueryAndUser(t *testing.T) {
	svc := &mockService{}
	app := newApp(svc, fakeAuth(branchUser))

	res, err := app.Test(httptest.NewRequest("GET", "/api/appointments?date=2026-12-24&branch_id="+otherBranchID, nil))
	require.NoError(t, err)
	assert.Equal(t, 200, res.StatusCode)
	assert.Equal(t, branchUser, svc.gotUser)
	assert.Equal(t, ListAppointmentsQuery{Date: "2026-12-24", BranchID: otherBranchID}, svc.gotQuery)

	body, _ := io.ReadAll(res.Body)
	var parsed struct {
		Data struct {
			Date         string            `json:"date"`
			Appointments []json.RawMessage `json:"appointments"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(body, &parsed), string(body))
	assert.Equal(t, "2026-12-24", parsed.Data.Date)
	assert.NotNil(t, parsed.Data.Appointments, "ต้องเป็น [] ไม่ใช่ null: %s", body)
}

// ไม่มีผู้ใช้ใน context (ด่าน auth ปล่อยผ่านมาโดยไม่ได้ตั้งผู้ใช้) ต้องได้ 401 และไม่ถึง service
func TestListAppointments_NoUser401(t *testing.T) {
	svc := &mockService{}
	app := newApp(svc, func(c fiber.Ctx) error { return c.Next() })

	res, err := app.Test(httptest.NewRequest("GET", "/api/appointments", nil))
	require.NoError(t, err)
	assert.Equal(t, 401, res.StatusCode)
	assert.Nil(t, svc.gotUser)
}

func TestCreateAppointment_201AndBodyPassed(t *testing.T) {
	svc := &mockService{}
	app := newApp(svc, fakeAuth(branchUser))

	body := `{"customer_id":"c","room_id":"r","start_at":"2026-12-24T10:00:00+07:00","end_at":"2026-12-24T11:00:00+07:00","staff_ids":["e1","e2"],"note":"n"}`
	req := httptest.NewRequest("POST", "/api/appointments", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	res, err := app.Test(req)
	require.NoError(t, err)
	assert.Equal(t, 201, res.StatusCode)
	require.NotNil(t, svc.gotCreate)
	assert.Equal(t, CreateAppointmentRequest{
		CustomerID: "c", RoomID: "r", StartAt: "2026-12-24T10:00:00+07:00", EndAt: "2026-12-24T11:00:00+07:00",
		StaffIDs: []string{"e1", "e2"}, Note: "n",
	}, *svc.gotCreate)

	raw, _ := io.ReadAll(res.Body)
	var parsed struct {
		Data AppointmentResponse `json:"data"`
	}
	require.NoError(t, json.Unmarshal(raw, &parsed), string(raw))
	assert.Equal(t, "new-id", parsed.Data.ID)
}

// body ว่าง / JSON พัง / ชนิดผิด → 400 และไม่ถึง service
func TestCreateAppointment_BadBody400(t *testing.T) {
	for name, body := range map[string]string{
		"ว่าง":          "",
		"JSON พัง":      `{"room_id":`,
		"staff ผิดชนิด": `{"staff_ids":"e1"}`,
	} {
		t.Run(name, func(t *testing.T) {
			svc := &mockService{}
			app := newApp(svc, fakeAuth(branchUser))
			req := httptest.NewRequest("POST", "/api/appointments", strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			res, err := app.Test(req)
			require.NoError(t, err)
			assert.Equal(t, 400, res.StatusCode)
			assert.Nil(t, svc.gotCreate)
		})
	}
}

func send(t *testing.T, app *fiber.App, method, path, body string) (int, string) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	res, err := app.Test(req)
	require.NoError(t, err)
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(raw)
}

// ไม่ส่ง / null = nil (ไม่แก้) · [] = ลิสต์ว่าง (เอาพนักงานออกหมด)
func TestUpdateAppointment_BodyPassed(t *testing.T) {
	svc := &mockService{}
	app := newApp(svc, fakeAuth(branchUser))

	status, body := send(t, app, "PATCH", "/api/appointments/a1", `{"room_id":"r2","customer_id":null,"staff_ids":[],"note":""}`)
	assert.Equal(t, 200, status, body)
	assert.Equal(t, "a1", svc.gotID)
	assert.Equal(t, branchUser, svc.gotUser)
	assert.Equal(t, UpdateAppointmentRequest{RoomID: ptr("r2"), StaffIDs: &[]string{}, Note: ptr("")}, *svc.gotUpdate)
	assert.Nil(t, svc.gotStatus)
}

// /:id/status ต้องไปเส้นเปลี่ยนสถานะ ไม่ใช่เส้นแก้คิว
func TestUpdateAppointmentStatus_BodyPassed(t *testing.T) {
	svc := &mockService{}
	status, body := send(t, newApp(svc, fakeAuth(branchUser)), "PATCH", "/api/appointments/a1/status", `{"status":"no-show"}`)
	assert.Equal(t, 200, status, body)
	assert.Equal(t, "a1", svc.gotID)
	assert.Equal(t, UpdateStatusRequest{Status: "no-show"}, *svc.gotStatus)
	assert.Nil(t, svc.gotUpdate)
	assert.Contains(t, body, `"status":"no-show"`)
}

func TestDeleteAppointment(t *testing.T) {
	svc := &mockService{}
	app := newApp(svc, fakeAuth(branchUser))
	status, body := send(t, app, "DELETE", "/api/appointments/a1", "")
	assert.Equal(t, 200, status, body)
	assert.Equal(t, "a1", svc.gotID)

	svc.deleteErr = notBooked("done")
	status, body = send(t, app, "DELETE", "/api/appointments/a1", "")
	assert.Equal(t, 409, status)
	assert.Contains(t, body, "current status: done")

	svc.deleteErr = notFound("a1")
	status, _ = send(t, app, "DELETE", "/api/appointments/a1", "")
	assert.Equal(t, 404, status)
}

// body ว่าง / ชนิดผิด → 400 · ไม่มีผู้ใช้ → 401 · ทั้งสองแบบต้องไม่ถึง service
func TestChangeAppointment_BadBodyAndNoUser(t *testing.T) {
	for _, tc := range []struct{ method, path, body string }{
		{"PATCH", "/api/appointments/a1", ""},
		{"PATCH", "/api/appointments/a1", `{"staff_ids":"e1"}`},
		{"PATCH", "/api/appointments/a1/status", ""},
		{"PATCH", "/api/appointments/a1/status", `{"status":1}`},
	} {
		svc := &mockService{}
		status, _ := send(t, newApp(svc, fakeAuth(branchUser)), tc.method, tc.path, tc.body)
		assert.Equal(t, 400, status, tc.path+" "+tc.body)
		assert.Equal(t, "", svc.gotID)
	}
	for _, tc := range []struct{ method, path string }{
		{"PATCH", "/api/appointments/a1"}, {"PATCH", "/api/appointments/a1/status"}, {"DELETE", "/api/appointments/a1"},
	} {
		svc := &mockService{}
		status, _ := send(t, newApp(svc, func(c fiber.Ctx) error { return c.Next() }), tc.method, tc.path, `{"status":"done"}`)
		assert.Equal(t, 401, status, tc.path)
		assert.Equal(t, "", svc.gotID)
	}
}
