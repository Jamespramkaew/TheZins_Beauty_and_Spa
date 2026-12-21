package middleware

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"

	"backend/internal/currentuser"
	_package "backend/package"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/session"
	"gorm.io/gorm"
)

// PasswordLookup อ่าน hash รหัสผ่านปัจจุบันของ user จาก DB
// ไม่พบ user ต้องคืน gorm.ErrRecordNotFound
type PasswordLookup func(ctx context.Context, userID string) (hash string, err error)

// passwordLookup = nil → AuthMiddleware ไม่เทียบกับ DB (พฤติกรรมเดิม ใช้ในเทสต์ที่ไม่มี DB)
var passwordLookup PasswordLookup

// SetPasswordLookup ตั้งตัวอ่าน hash ให้ AuthMiddleware (เรียกครั้งเดียวตอนเริ่ม server)
func SetPasswordLookup(fn PasswordLookup) {
	passwordLookup = fn
}

// PasswordFingerprint = hex(sha256(hash)) 16 ตัวแรก
// เก็บใน session แทน hash ตัวจริง: hash เปลี่ยน (รีเซ็ต/เปลี่ยนรหัส) → fingerprint ไม่ตรง → session เก่าใช้ไม่ได้
func PasswordFingerprint(hash string) string {
	sum := sha256.Sum256([]byte(hash))
	return hex.EncodeToString(sum[:])[:16]
}

// DBPasswordLookup อ่านเฉพาะคอลัมน์ password: SELECT password FROM users WHERE id = ?
// main.go กับ integration test ใช้ตัวเดียวกัน
func DBPasswordLookup(db *gorm.DB) PasswordLookup {
	return func(ctx context.Context, userID string) (string, error) {
		var hashes []string
		if err := db.WithContext(ctx).Raw("SELECT password FROM users WHERE id = ?", userID).Scan(&hashes).Error; err != nil {
			return "", err
		}
		if len(hashes) == 0 {
			return "", gorm.ErrRecordNotFound
		}
		return hashes[0], nil
	}
}

func unauthorized(c fiber.Ctx) error {
	return _package.SendError(c,
		_package.NewAppError("Unauthorized", _package.CodeUnauthorized, "You must login first"),
		"middleware",
	)
}

func AuthMiddleware(c fiber.Ctx) error {

	currentSession := session.FromContext(c)

	if currentSession == nil {
		return _package.SendError(c,
			_package.NewAppError("Unauthorized", _package.CodeUnauthorized, "You must login first"),
			"middleware",
		)
	}

	if currentSession.Get("user_id") == nil {
		return _package.SendError(c,
			_package.NewAppError("Unauthorized", _package.CodeUnauthorized, "You must login first"),
			"middleware",
		)
	}

	userID, _ := currentSession.Get("user_id").(string)

	if lookup := passwordLookup; lookup != nil {
		fp, _ := currentSession.Get("pwd_fp").(string)
		if fp == "" {
			return unauthorized(c) // session จากก่อนมีระบบนี้ ให้ login ใหม่
		}

		hash, err := lookup(c.Context(), userID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return unauthorized(c)
		}
		if err != nil {
			return _package.SendError(c, err, "middleware") // DB มีปัญหา → 500 ไม่ใช่การไม่ได้ login
		}

		if PasswordFingerprint(hash) != fp {
			// รหัสถูกเปลี่ยนหลัง login → ทิ้ง session นี้
			if err := currentSession.Destroy(); err != nil {
				return _package.SendError(c, err, "middleware")
			}
			return unauthorized(c)
		}
	}

	// สร้าง CurrentUser จาก session ให้ handler อ่านด้วย currentuser.FromCtx(c)
	user := &currentuser.CurrentUser{}
	user.ID = userID
	user.Username, _ = currentSession.Get("username").(string)
	user.Role, _ = currentSession.Get("role").(string)
	if branchID, ok := currentSession.Get("branchId").(string); ok {
		user.BranchID = &branchID // admin ไม่มี branchId → ปล่อยเป็น nil
	}
	currentuser.Set(c, user)

	return c.Next()
}

// RequireAdminMiddleware ตรวจสอบว่า user ที่ login เป็น admin หรือไม่
// ใช้หลังจาก AuthMiddleware เท่านั้น
func RequireAdminMiddleware(c fiber.Ctx) error {

	user, ok := currentuser.FromCtx(c)
	if !ok {
		return _package.SendError(c,
			_package.NewAppError("Forbidden", _package.CodeForbidden, "Unable to verify user role"),
			"middleware",
		)
	}

	if user.Role != "admin" {
		return _package.SendError(c,
			_package.NewAppError("Forbidden", _package.CodeForbidden, "Admin access required"),
			"middleware",
		)
	}

	return c.Next()
}
