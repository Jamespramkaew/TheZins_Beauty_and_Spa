package serviceusage

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"backend/internal/currentuser"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// กฎธุรกิจทดสอบกับ DB จริงใน test/integration/service_usage_test.go

var paths = []string{"/courses", "/course-usages"}

// ยังไม่ล็อกอิน (AuthMiddleware ตัวจริง) → 401
func TestRoutes_RequireAuth(t *testing.T) {
	app := fiber.New()
	NewHandler(NewService(nil)).RegisterRoutes(app.Group("/api"))

	for _, p := range paths {
		t.Run(p, func(t *testing.T) {
			resp, err := app.Test(httptest.NewRequest(http.MethodGet, "/api/customers/00000000-0000-0000-0000-000000000001"+p, nil))
			require.NoError(t, err)
			defer resp.Body.Close()
			assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		})
	}
}

// id ไม่ใช่ uuid → 400 ก่อนถึง DB (repo = nil ถ้าแตะจะ panic)
func TestRoutes_InvalidCustomerID(t *testing.T) {
	app := fiber.New()
	auth := func(c fiber.Ctx) error {
		currentuser.Set(c, &currentuser.CurrentUser{ID: "u1", Role: "admin"})
		return c.Next()
	}
	NewHandler(NewService(nil)).registerRoutes(app.Group("/api"), auth)

	for _, p := range paths {
		t.Run(p, func(t *testing.T) {
			resp, err := app.Test(httptest.NewRequest(http.MethodGet, "/api/customers/not-a-uuid"+p, nil))
			require.NoError(t, err)
			defer resp.Body.Close()
			assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
		})
	}
}
