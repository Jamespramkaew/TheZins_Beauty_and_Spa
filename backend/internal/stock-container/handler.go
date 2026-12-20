package stockcontainer

import (
	"backend/internal/currentuser"
	"backend/internal/middleware"
	_package "backend/package"

	"github.com/gofiber/fiber/v3"
)

const module = "stock-container"

// errLoginRequired ตอบ 401 เมื่อไม่มีผู้ใช้ใน request (ไม่ได้ผ่าน AuthMiddleware)
var errLoginRequired = _package.NewAppError("Login required", _package.CodeUnauthorized, "")

type Handler struct {
	service Service
}

func NewHandler(service Service) *Handler {
	return &Handler{service: service}
}

// RegisterRoutes: รายการกระปุก (GET /stocks/:id/containers) อยู่ใน package stock
func (h *Handler) RegisterRoutes(router fiber.Router) {
	router.Post("/stocks/:id/containers", middleware.AuthMiddleware, middleware.ReqEmptyCheck, h.OpenContainer)
	router.Post("/stock-containers/:id/close", middleware.AuthMiddleware, middleware.ReqEmptyCheck, h.CloseContainer)
}

// OpenContainer POST /api/stocks/:id/containers
func (h *Handler) OpenContainer(c fiber.Ctx) error {
	user, ok := currentuser.FromCtx(c)
	if !ok {
		return _package.SendError(c, errLoginRequired, module)
	}

	var req OpenContainerRequest
	if err := c.Bind().Body(&req); err != nil {
		return _package.SendBadBody(c, err)
	}

	opened, err := h.service.OpenContainer(c.Context(), user, c.Params("id"), req)
	if err != nil {
		return _package.SendError(c, err, module)
	}
	return _package.SendJSON(c, fiber.StatusCreated,
		_package.SuccessResponse("Container opened successfully", opened))
}

// CloseContainer POST /api/stock-containers/:id/close
func (h *Handler) CloseContainer(c fiber.Ctx) error {
	user, ok := currentuser.FromCtx(c)
	if !ok {
		return _package.SendError(c, errLoginRequired, module)
	}

	var req CloseContainerRequest
	if err := c.Bind().Body(&req); err != nil {
		return _package.SendBadBody(c, err)
	}

	closed, err := h.service.CloseContainer(c.Context(), user, c.Params("id"), req)
	if err != nil {
		return _package.SendError(c, err, module)
	}
	return _package.SendJSON(c, fiber.StatusOK,
		_package.SuccessResponse("Container closed successfully", closed))
}
