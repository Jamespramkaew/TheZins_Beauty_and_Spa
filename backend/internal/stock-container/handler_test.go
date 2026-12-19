package stockcontainer

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// กฎธุรกิจทดสอบกับ DB จริงใน test/integration/stock_container_test.go

// RegisterRoutes ของจริงต้องติด AuthMiddleware: ไม่มี session = 401
func TestRegisterRoutes_RequiresAuth(t *testing.T) {
	app := fiber.New()
	NewHandler(nil).RegisterRoutes(app.Group("/api"))

	for _, path := range []string{"/api/stocks/x/containers", "/api/stock-containers/x/close"} {
		t.Run(path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"a":"x"}`))
			req.Header.Set("Content-Type", "application/json")
			resp, err := app.Test(req)
			require.NoError(t, err)
			defer resp.Body.Close()
			assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		})
	}
}
