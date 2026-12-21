package branchaccount

import (
	"backend/internal/middleware"
	_package "backend/package"

	"github.com/gofiber/fiber/v3"
)

type Handler struct {
	service Service
}

func NewHandler(service Service) *Handler {
	return &Handler{service: service}
}

func (h *Handler) RegisterRoutes(router fiber.Router) {
	h.registerRoutes(router, middleware.AuthMiddleware)
}

// registerRoutes แยก auth ออกมาให้ test ใส่ตัวตั้งผู้ใช้ปลอมแทน session ได้
// ส่วนด่าน admin เขียนตายตัวที่ group: ทุกเส้นทางใต้ /branch-accounts โดนครบ และ test เปลี่ยนไม่ได้
func (h *Handler) registerRoutes(router fiber.Router, auth fiber.Handler) {
	accounts := router.Group("/branch-accounts", auth, middleware.RequireAdminMiddleware)
	accounts.Get("", h.List)
	accounts.Post("/:id/reset-password", middleware.ReqEmptyCheck, h.ResetPassword)
}

// List GET /api/branch-accounts
func (h *Handler) List(c fiber.Ctx) error {
	accounts, err := h.service.List(c.Context())
	if err != nil {
		return _package.SendError(c, err, "branch-account")
	}
	return _package.SendJSON(c, fiber.StatusOK,
		_package.SuccessResponse("Branch accounts retrieved successfully", accounts))
}

// ResetPassword POST /api/branch-accounts/:id/reset-password  body { "new_password": "..." }
func (h *Handler) ResetPassword(c fiber.Ctx) error {
	var req ResetPasswordRequest
	if err := c.Bind().Body(&req); err != nil {
		return _package.SendBadBody(c, err)
	}
	if err := h.service.ResetPassword(c.Context(), c.Params("id"), req.NewPassword); err != nil {
		return _package.SendError(c, err, "branch-account")
	}
	return _package.SendJSON(c, fiber.StatusOK,
		_package.SuccessResponse("Password reset successfully", nil))
}
