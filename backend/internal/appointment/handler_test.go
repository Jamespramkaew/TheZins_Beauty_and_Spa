package appointment

import (
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"testing"

	"backend/internal/currentuser"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// handler test ไม่แตะฐานข้อมูล: ดูว่า query ถูกส่งต่อครบ และหน้าตา JSON ที่หน้าเว็บจะได้
type mockService struct {
	gotUser  *currentuser.CurrentUser
	gotQuery ListAppointmentsQuery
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
