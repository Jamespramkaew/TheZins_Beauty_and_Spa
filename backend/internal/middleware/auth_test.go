package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/session"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

const testHash = "$2a$10$fake-hash-for-unit-test"

// newAuthApp: /login ใส่ user_id (และ pwd_fp ถ้าส่ง ?fp=) ลง session, /protected ผ่าน AuthMiddleware
func newAuthApp() *fiber.App {
	app := fiber.New()
	app.Use(session.New())
	app.Get("/login", func(c fiber.Ctx) error {
		sess := session.FromContext(c)
		sess.Set("user_id", "u1")
		if fp := c.Query("fp"); fp != "" {
			sess.Set("pwd_fp", fp)
		}
		return c.SendStatus(fiber.StatusOK)
	})
	app.Get("/protected", AuthMiddleware, func(c fiber.Ctx) error {
		return c.SendStatus(fiber.StatusOK)
	})
	return app
}

// login คืน cookie ของ session ที่ /login สร้าง
func login(t *testing.T, app *fiber.App, fp string) []*http.Cookie {
	t.Helper()
	url := "/login"
	if fp != "" {
		url += "?fp=" + fp
	}
	resp, err := app.Test(httptest.NewRequest(http.MethodGet, url, nil))
	require.NoError(t, err)
	require.Equal(t, fiber.StatusOK, resp.StatusCode)
	cookies := resp.Cookies()
	require.NotEmpty(t, cookies)
	return cookies
}

func getProtected(t *testing.T, app *fiber.App, cookies []*http.Cookie) int {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	resp, err := app.Test(req)
	require.NoError(t, err)
	return resp.StatusCode
}

func withLookup(t *testing.T, fn PasswordLookup) {
	t.Helper()
	SetPasswordLookup(fn)
	t.Cleanup(func() { SetPasswordLookup(nil) })
}

func TestPasswordFingerprint(t *testing.T) {
	fp := PasswordFingerprint(testHash)
	assert.Len(t, fp, 16)
	assert.Equal(t, fp, PasswordFingerprint(testHash))
	assert.NotEqual(t, fp, PasswordFingerprint(testHash+"x"))
	assert.NotContains(t, testHash, fp)
}

func TestAuthMiddleware_NoLookupKeepsOldBehavior(t *testing.T) {
	SetPasswordLookup(nil)
	app := newAuthApp()
	assert.Equal(t, fiber.StatusOK, getProtected(t, app, login(t, app, "")), "ไม่มี pwd_fp ก็ผ่านเมื่อไม่ได้ตั้ง lookup")
	assert.Equal(t, fiber.StatusUnauthorized, getProtected(t, app, nil), "ไม่มี session → 401 เหมือนเดิม")
}

func TestAuthMiddleware_WithLookup(t *testing.T) {
	found := func(ctx context.Context, userID string) (string, error) { return testHash, nil }

	cases := []struct {
		name   string
		fp     string
		lookup PasswordLookup
		want   int
	}{
		{"fingerprint ตรง → ผ่าน", PasswordFingerprint(testHash), found, fiber.StatusOK},
		{"fingerprint ไม่ตรง → 401", PasswordFingerprint("old-hash"), found, fiber.StatusUnauthorized},
		{"ไม่มี pwd_fp → 401", "", found, fiber.StatusUnauthorized},
		{"ไม่พบ user → 401", PasswordFingerprint(testHash),
			func(context.Context, string) (string, error) { return "", gorm.ErrRecordNotFound }, fiber.StatusUnauthorized},
		{"DB error อื่น → 500", PasswordFingerprint(testHash),
			func(context.Context, string) (string, error) { return "", errors.New("db down") }, fiber.StatusInternalServerError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app := newAuthApp()
			cookies := login(t, app, tc.fp)
			withLookup(t, tc.lookup)
			assert.Equal(t, tc.want, getProtected(t, app, cookies))
		})
	}
}

// fingerprint ไม่ตรงแล้ว session ถูกทิ้ง: ต่อให้ hash กลับมาตรง cookie เดิมก็ใช้ไม่ได้อีก
func TestAuthMiddleware_MismatchDestroysSession(t *testing.T) {
	current := "new-hash"
	withLookup(t, func(context.Context, string) (string, error) { return current, nil })
	app := newAuthApp()
	cookies := login(t, app, PasswordFingerprint("old-hash"))

	assert.Equal(t, fiber.StatusUnauthorized, getProtected(t, app, cookies))
	current = "old-hash"
	assert.Equal(t, fiber.StatusUnauthorized, getProtected(t, app, cookies))
}
