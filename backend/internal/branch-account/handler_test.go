package branchaccount

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"backend/internal/currentuser"
	"backend/internal/middleware"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// handler test ไม่แตะฐานข้อมูล ใช้ mock service แล้วดูว่าด่านกันสิทธิ์ทำงานไหม
// called = service ถูกเรียกหรือยัง (ถ้าด่านกันได้จริง ต้องไม่ถึง service)
type mockService struct {
	Service
	called bool
}

func (m *mockService) List(context.Context) ([]BranchAccount, error) {
	m.called = true
	return []BranchAccount{}, nil
}

func (m *mockService) ResetPassword(context.Context, string, string) error {
	m.called = true
	return nil
}

const resetPath = "/api/branch-accounts/00000000-0000-0000-0000-000000000001/reset-password"

// newApp ส่ง auth ที่ต้องการเข้า registerRoutes ส่วน RequireAdminMiddleware อยู่ใน registerRoutes เอง (เปลี่ยนไม่ได้)
func newApp(svc Service, auth fiber.Handler) *fiber.App {
	app := fiber.New()
	NewHandler(svc).registerRoutes(app.Group("/api"), auth)
	return app
}

// fakeAuth ใส่ผู้ใช้ลง context แทน session (แบบ internal/branch/handler_test.go)
func fakeAuth(user *currentuser.CurrentUser) fiber.Handler {
	return func(c fiber.Ctx) error {
		currentuser.Set(c, user)
		return c.Next()
	}
}

func requests() map[string]func() *http.Request {
	return map[string]func() *http.Request{
		"GET list": func() *http.Request { return httptest.NewRequest(http.MethodGet, "/api/branch-accounts", nil) },
		"POST reset-password": func() *http.Request {
			r := httptest.NewRequest(http.MethodPost, resetPath, strings.NewReader(`{"new_password":"new-password-1"}`))
			r.Header.Set("Content-Type", "application/json")
			return r
		},
	}
}

// บัญชีสาขาเรียก API ตรง → 403 ทุกเส้นทาง และไม่ถึง service
func TestBranchAccountRoutes_BranchRoleForbidden(t *testing.T) {
	own := "b1"
	for name, req := range requests() {
		t.Run(name, func(t *testing.T) {
			svc := &mockService{}
			app := newApp(svc, fakeAuth(&currentuser.CurrentUser{ID: "u1", Role: "branch", BranchID: &own}))

			resp, err := app.Test(req())
			require.NoError(t, err)
			defer resp.Body.Close()

			assert.Equal(t, http.StatusForbidden, resp.StatusCode)
			assert.False(t, svc.called, "ด่าน admin ต้องกันก่อนถึง service")
		})
	}
}

// ยังไม่ล็อกอิน (AuthMiddleware ตัวจริง ไม่มี session) → 401 และไม่ถึง service
func TestBranchAccountRoutes_NoSessionUnauthorized(t *testing.T) {
	for name, req := range requests() {
		t.Run(name, func(t *testing.T) {
			svc := &mockService{}
			app := newApp(svc, middleware.AuthMiddleware)

			resp, err := app.Test(req())
			require.NoError(t, err)
			defer resp.Body.Close()

			assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
			assert.False(t, svc.called)
		})
	}
}

// admin → 200 และถึง service
func TestBranchAccountRoutes_AdminAllowed(t *testing.T) {
	for name, req := range requests() {
		t.Run(name, func(t *testing.T) {
			svc := &mockService{}
			app := newApp(svc, fakeAuth(&currentuser.CurrentUser{ID: "a1", Role: "admin"}))

			resp, err := app.Test(req())
			require.NoError(t, err)
			defer resp.Body.Close()

			assert.Equal(t, http.StatusOK, resp.StatusCode)
			assert.True(t, svc.called)
		})
	}
}
