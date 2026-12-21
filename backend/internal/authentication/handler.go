package authentication

import (
	"errors"

	"backend/internal/currentuser"
	"backend/internal/middleware"
	_package "backend/package"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/session"
)

type Handler struct {
	service Service
}

func NewHandler(service Service) *Handler {
	return &Handler{
		service: service,
	}
}

func (h *Handler) RegisterRoutes(router fiber.Router) {
	auth := router.Group("/auth")
	auth.Post("/login", middleware.ReqEmptyCheck, h.Login)
	auth.Post("/logout", h.Logout)
	auth.Get("/me", middleware.AuthMiddleware, h.Me)
	auth.Patch("/change-password", middleware.AuthMiddleware, middleware.ReqEmptyCheck, h.ChangePassword)
}

// Login POST /api/auth/login
func (h *Handler) Login(c fiber.Ctx) error {
	var req LoginRequest

	if err := c.Bind().Body(&req); err != nil {
		return _package.SendBadBody(c, err)
	}

	if req.Username == "" || req.Password == "" {
		return _package.SendError(c,
			_package.NewAppError("Invalid request", _package.CodeValidation, "username and password are required"),
			"authentication",
		)
	}

	user, err := h.service.Login(c.Context(), req.Username, req.Password)
	if err != nil {
		return _package.SendError(c, err, "authentication")
	}

	sess := session.FromContext(c)
	if sess == nil {
		return _package.SendError(c, errors.New("session not found in context"), "authentication")
	}

	// เก็บข้อมูลใน session
	sess.Set("user_id", user.ID)
	sess.Set("username", user.Username)
	sess.Set("role", user.Role)
	sess.Set("pwd_fp", middleware.PasswordFingerprint(user.Password)) // เปลี่ยนรหัสเมื่อไร session นี้ใช้ไม่ได้

	if user.BranchID != nil {
		sess.Set("branchId", *user.BranchID)
	}

	// ส่ง response สำเร็จ
	return _package.SendJSON(c, fiber.StatusOK,
		_package.SuccessResponse("Login successfully", fiber.Map{
			"user_id":  user.ID,
			"username": user.Username,
			"role":     user.Role,
		}))
}

// Me GET /api/auth/me
// คืนข้อมูลผู้ใช้จาก session ปัจจุบัน ให้หน้าบ้านเช็คว่ายัง login อยู่ไหม (ยังไม่ login → AuthMiddleware ตอบ 401)
func (h *Handler) Me(c fiber.Ctx) error {
	user, ok := currentuser.FromCtx(c)
	if !ok {
		return _package.SendError(c,
			_package.NewAppError("Unauthorized", _package.CodeUnauthorized, "User not found in context"),
			"authentication",
		)
	}

	return _package.SendJSON(c, fiber.StatusOK,
		_package.SuccessResponse("Get current user successfully", fiber.Map{
			"user_id":   user.ID,
			"username":  user.Username,
			"role":      user.Role,
			"branch_id": user.BranchID, // null = admin (ไม่ผูกสาขา)
		}))
}

// Logout POST /api/auth/logout
func (h *Handler) Logout(c fiber.Ctx) error {
	sess := session.FromContext(c)
	if sess == nil {
		return _package.SendError(c, errors.New("session not found in context"), "authentication")
	}

	if err := sess.Destroy(); err != nil {
		return _package.SendError(c, err, "authentication")
	}

	c.Cookie(&fiber.Cookie{
		Name:     "the_zins_session",
		Value:    "",
		MaxAge:   -1,
		Path:     "/",
		HTTPOnly: true,
		Secure:   c.Protocol() == "https",
		SameSite: "Lax",
	})

	return _package.SendJSON(c, fiber.StatusOK,
		_package.SuccessResponse("Logout successfully", nil))
}

// Change Password PATCH /api/auth/change-password
func (h *Handler) ChangePassword(c fiber.Ctx) error {

	var req ChangePasswordRequest

	if err := c.Bind().Body(&req); err != nil {
		return _package.SendBadBody(c, err)
	}

	if req.CurrentPassword == "" || req.NewPassword == "" {
		return _package.SendError(c,
			_package.NewAppError("Invalid request", _package.CodeValidation, "current_password and new_password are required"),
			"authentication",
		)
	}

	user, ok := currentuser.FromCtx(c)
	if !ok {
		return _package.SendError(c,
			_package.NewAppError("Unauthorized", _package.CodeUnauthorized, "User not found in context"),
			"authentication",
		)
	}

	newHash, err := h.service.ChangePassword(c.Context(), user.Username, req.CurrentPassword, req.NewPassword)
	if err != nil {
		return _package.SendError(c, err, "authentication")
	}

	// session ที่ใช้เปลี่ยนรหัสใช้ต่อได้ ส่วน session อื่นของ user นี้ fingerprint ไม่ตรงแล้ว → 401
	if sess := session.FromContext(c); sess != nil {
		sess.Set("pwd_fp", middleware.PasswordFingerprint(newHash))
	}

	return _package.SendJSON(c, fiber.StatusOK,
		_package.SuccessResponse("Password changed successfully", nil))

}
