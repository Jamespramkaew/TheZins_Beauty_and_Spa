//go:build integration

package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"backend/internal/authentication"
	branchaccount "backend/internal/branch-account"
	"backend/internal/middleware"
	"backend/internal/models"
	_package "backend/package"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/extractors"
	"github.com/gofiber/fiber/v3/middleware/session"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

const oldPassword = "old-password-1"

// mkUser สร้างบัญชีผู้ใช้ รหัสผ่าน oldPassword (branchID = nil → admin)
func mkUser(t *testing.T, tx *gorm.DB, role string, branchID *string) models.User {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(oldPassword), bcrypt.MinCost)
	require.NoError(t, err)
	u := models.User{Username: uniqueName("itest-user"), Password: string(hash), Role: role, BranchID: branchID}
	require.NoError(t, tx.Create(&u).Error)
	return u
}

// passwordHash อ่าน hash ปัจจุบันจากฐานข้อมูล
func passwordHash(t *testing.T, tx *gorm.DB, userID string) string {
	t.Helper()
	var u models.User
	require.NoError(t, tx.First(&u, "id = ?", userID).Error)
	return u.Password
}

func newBranchAccountService(tx *gorm.DB) branchaccount.Service {
	return branchaccount.NewService(branchaccount.NewRepository(tx))
}

// requireAppCode เช็กว่าเป็น AppError รหัสที่ต้องการ (400 = CodeValidation, 404 = CodeNotFound)
func requireAppCode(t *testing.T, err error, code string) {
	t.Helper()
	require.Error(t, err)
	var appErr *_package.AppError
	require.ErrorAs(t, err, &appErr)
	assert.Equal(t, code, appErr.Code)
}

// list คืนเฉพาะ role branch (รวมสาขาที่ปิดใช้งาน) เรียงตามรหัสสาขา และไม่มีช่อง password ใน JSON
func TestBranchAccount_ListOnlyBranchAccounts(t *testing.T) {
	tx := newTx(t)
	svc := newBranchAccountService(tx)
	open := mkBranch(t, tx)
	closed := mkBranch(t, tx)
	require.NoError(t, tx.Model(&closed).Update("is_active", false).Error)
	openUser := mkUser(t, tx, "branch", &open.ID)
	closedUser := mkUser(t, tx, "branch", &closed.ID)
	admin := mkUser(t, tx, "admin", nil)

	accounts, err := svc.List(ctx)
	require.NoError(t, err)

	byID := map[string]branchaccount.BranchAccount{}
	codes := []string{}
	for _, a := range accounts {
		byID[a.ID] = a
		codes = append(codes, a.Branch.Code)
	}
	assert.NotContains(t, byID, admin.ID, "ต้องไม่มีบัญชี admin")
	require.Contains(t, byID, openUser.ID)
	require.Contains(t, byID, closedUser.ID, "ต้องมีบัญชีของสาขาที่ปิดใช้งานด้วย")
	assert.Equal(t, openUser.Username, byID[openUser.ID].Username)
	assert.Equal(t, open.ID, byID[openUser.ID].Branch.ID)
	assert.Equal(t, open.Name, byID[openUser.ID].Branch.Name)
	assert.True(t, byID[openUser.ID].Branch.IsActive)
	assert.False(t, byID[closedUser.ID].Branch.IsActive, "ต้องบอกว่าสาขาปิดใช้งาน")
	assert.True(t, sort.StringsAreSorted(codes), "ต้องเรียงตามรหัสสาขา: %v", codes)

	// ทุกแถวที่คืนต้องเป็น role branch จริงในฐานข้อมูล (กันกรณีมีบัญชีอื่นอยู่แล้วใน DB)
	ids := make([]string, 0, len(accounts))
	for _, a := range accounts {
		ids = append(ids, a.ID)
	}
	var nonBranch int64
	require.NoError(t, tx.Model(&models.User{}).Where("id IN ? AND role <> ?", ids, "branch").Count(&nonBranch).Error)
	assert.Zero(t, nonBranch, "list ต้องคืนเฉพาะ role branch")

	raw, err := json.Marshal(accounts)
	require.NoError(t, err)
	assert.NotContains(t, strings.ToLower(string(raw)), "password", "ห้ามส่ง password (hash) ออกไป")
}

// reset สำเร็จ → รหัสใหม่ผ่าน bcrypt · รหัสเก่าไม่ผ่าน · ไม่ trim (ช่องว่างหัวท้ายเป็นส่วนหนึ่งของรหัส)
func TestBranchAccount_ResetPassword(t *testing.T) {
	cases := map[string]string{
		"รหัสปกติ":                "new-password-1",
		"ยาวพอดี 8 ตัว":           "abcdefgh",
		"ยาวพอดี 72 byte":         strings.Repeat("a", 72),
		"ภาษาไทย 8 ตัว (24 byte)": "รหัสผ่าน",
		"มีช่องว่างหัวท้าย":       "  spaced-pass  ",
	}
	for name, newPassword := range cases {
		t.Run(name, func(t *testing.T) {
			tx := newTx(t)
			svc := newBranchAccountService(tx)
			branch := mkBranch(t, tx)
			user := mkUser(t, tx, "branch", &branch.ID)

			require.NoError(t, svc.ResetPassword(ctx, user.ID, newPassword))

			hash := passwordHash(t, tx, user.ID)
			assert.NoError(t, bcrypt.CompareHashAndPassword([]byte(hash), []byte(newPassword)), "รหัสใหม่ต้องใช้ได้")
			assert.Error(t, bcrypt.CompareHashAndPassword([]byte(hash), []byte(oldPassword)), "รหัสเก่าต้องใช้ไม่ได้")
			if strings.TrimSpace(newPassword) != newPassword {
				assert.Error(t, bcrypt.CompareHashAndPassword([]byte(hash), []byte(strings.TrimSpace(newPassword))), "ต้องไม่ trim")
			}

			var after models.User
			require.NoError(t, tx.First(&after, "id = ?", user.ID).Error)
			assert.Equal(t, user.Username, after.Username, "บันทึกเฉพาะช่อง password")
			assert.Equal(t, "branch", after.Role)
			assert.Equal(t, user.BranchID, after.BranchID)
		})
	}
}

// id ไม่ใช่บัญชีสาขา → 404 · uuid ผิดรูปแบบ → 400
func TestBranchAccount_ResetPassword_BadTarget(t *testing.T) {
	tx := newTx(t)
	svc := newBranchAccountService(tx)
	admin := mkUser(t, tx, "admin", nil)

	t.Run("บัญชี admin → 404", func(t *testing.T) {
		requireAppCode(t, svc.ResetPassword(ctx, admin.ID, "new-password-1"), _package.CodeNotFound)
		assert.NoError(t, bcrypt.CompareHashAndPassword([]byte(passwordHash(t, tx, admin.ID)), []byte(oldPassword)),
			"รหัส admin ต้องไม่เปลี่ยน")
	})
	t.Run("uuid ที่ไม่มี → 404", func(t *testing.T) {
		requireAppCode(t, svc.ResetPassword(ctx, "00000000-0000-0000-0000-000000000000", "new-password-1"), _package.CodeNotFound)
	})
	t.Run("uuid ผิดรูปแบบ → 400", func(t *testing.T) {
		requireAppCode(t, svc.ResetPassword(ctx, "not-a-uuid", "new-password-1"), _package.CodeValidation)
	})
}

// รหัสใหม่ผิดกฎ → 400 และรหัสในฐานข้อมูลไม่เปลี่ยน
func TestBranchAccount_ResetPassword_InvalidPassword(t *testing.T) {
	cases := map[string]string{
		"ว่าง":                          "",
		"สั้นกว่า 8 ตัว":                "abcdefg",
		"ยาวเกิน 72 byte":               strings.Repeat("a", 73),
		"ภาษาไทย 25 ตัว (75 byte) เกิน": strings.Repeat("ก", 25),
	}
	for name, newPassword := range cases {
		t.Run(name, func(t *testing.T) {
			tx := newTx(t)
			svc := newBranchAccountService(tx)
			branch := mkBranch(t, tx)
			user := mkUser(t, tx, "branch", &branch.ID)
			before := passwordHash(t, tx, user.ID)

			requireAppCode(t, svc.ResetPassword(ctx, user.ID, newPassword), _package.CodeValidation)
			assert.Equal(t, before, passwordHash(t, tx, user.ID), "รหัสในฐานข้อมูลต้องไม่เปลี่ยน")
		})
	}
}

// ---------- session ถูกตัดหลังรหัสเปลี่ยน (review PR #77) ----------

// newSessionApp ประกอบ app แบบ main.go: session + AuthMiddleware ตัวจริง + lookup จริงบน tx ของเทสต์
func newSessionApp(t *testing.T, tx *gorm.DB) *fiber.App {
	t.Helper()
	middleware.SetPasswordLookup(middleware.DBPasswordLookup(tx))
	t.Cleanup(func() { middleware.SetPasswordLookup(nil) })

	app := fiber.New()
	app.Use(session.New(session.Config{Extractor: extractors.FromCookie("the_zins_session")}))
	api := app.Group("/api")
	authentication.NewHandler(authentication.NewService(authentication.NewRepository(tx))).RegisterRoutes(api)
	branchaccount.NewHandler(newBranchAccountService(tx)).RegisterRoutes(api)
	return app
}

// do ส่ง request (body = JSON หรือ "") พร้อม cookie แล้วคืน status กับ cookie ที่ได้กลับมา
func do(t *testing.T, app *fiber.App, method, path, body string, cookies []*http.Cookie) (int, []*http.Cookie) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	resp, err := app.Test(req)
	require.NoError(t, err)
	return resp.StatusCode, resp.Cookies()
}

func loginAs(t *testing.T, app *fiber.App, username, password string) []*http.Cookie {
	t.Helper()
	body, err := json.Marshal(map[string]string{"username": username, "password": password})
	require.NoError(t, err)
	status, cookies := do(t, app, http.MethodPost, "/api/auth/login", string(body), nil)
	require.Equal(t, fiber.StatusOK, status, "login %s", username)
	require.NotEmpty(t, cookies)
	return cookies
}

func me(t *testing.T, app *fiber.App, cookies []*http.Cookie) int {
	t.Helper()
	status, _ := do(t, app, http.MethodGet, "/api/auth/me", "", cookies)
	return status
}

// admin รีเซ็ตรหัส s1 → cookie เดิมของ s1 ใช้ไม่ได้, รหัสใหม่ login ได้, s2 ไม่โดนเตะ
func TestBranchAccount_ResetKicksOldSession(t *testing.T) {
	tx := newTx(t)
	app := newSessionApp(t, tx)
	b1, b2 := mkBranch(t, tx), mkBranch(t, tx)
	s1 := mkUser(t, tx, "branch", &b1.ID)
	s2 := mkUser(t, tx, "branch", &b2.ID)
	admin := mkUser(t, tx, "admin", nil)

	s1Cookies := loginAs(t, app, s1.Username, oldPassword)
	s2Cookies := loginAs(t, app, s2.Username, oldPassword)
	adminCookies := loginAs(t, app, admin.Username, oldPassword)
	require.Equal(t, fiber.StatusOK, me(t, app, s1Cookies))

	const newPassword = "new-password-1"
	status, _ := do(t, app, http.MethodPost, "/api/branch-accounts/"+s1.ID+"/reset-password",
		`{"new_password":"`+newPassword+`"}`, adminCookies)
	require.Equal(t, fiber.StatusOK, status)

	assert.Equal(t, fiber.StatusUnauthorized, me(t, app, s1Cookies), "session เก่าของ s1 ต้องใช้ไม่ได้")
	assert.Equal(t, fiber.StatusOK, me(t, app, loginAs(t, app, s1.Username, newPassword)), "รหัสใหม่ login ได้")
	assert.Equal(t, fiber.StatusOK, me(t, app, s2Cookies), "s2 ต้องไม่โดนเตะ")
	assert.Equal(t, fiber.StatusOK, me(t, app, adminCookies), "admin ที่รีเซ็ตยังใช้ต่อได้")
}

// s1 login 2 เครื่อง → เปลี่ยนรหัสด้วยเครื่อง A → A ใช้ต่อได้, B ใช้ไม่ได้
func TestAuth_ChangePasswordKeepsOnlyCurrentSession(t *testing.T) {
	tx := newTx(t)
	app := newSessionApp(t, tx)
	b := mkBranch(t, tx)
	s1 := mkUser(t, tx, "branch", &b.ID)

	a := loginAs(t, app, s1.Username, oldPassword)
	bCookies := loginAs(t, app, s1.Username, oldPassword)

	status, _ := do(t, app, http.MethodPatch, "/api/auth/change-password",
		`{"current_password":"`+oldPassword+`","new_password":"changed-password-1"}`, a)
	require.Equal(t, fiber.StatusOK, status)

	assert.Equal(t, fiber.StatusOK, me(t, app, a), "เครื่องที่เปลี่ยนรหัสใช้ต่อได้")
	assert.Equal(t, fiber.StatusUnauthorized, me(t, app, bCookies), "อีกเครื่องต้องโดนเตะ")
}
