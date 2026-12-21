package serviceusage

import (
	"backend/internal/currentuser"
	"backend/internal/middleware"
	_package "backend/package"

	"github.com/gofiber/fiber/v3"
)

const module = "service-usage"

var errLoginRequired = _package.NewAppError("Login required", _package.CodeUnauthorized, "")

type Handler struct {
	service Service
}

func NewHandler(service Service) *Handler {
	return &Handler{service: service}
}

// RegisterRoutes: ทั้ง admin และบัญชีสาขาดูได้ (เห็นคอร์สของลูกค้าจากทุกสาขา)
func (h *Handler) RegisterRoutes(router fiber.Router) {
	h.registerRoutes(router, middleware.AuthMiddleware)
}

// registerRoutes รับ auth แยก ให้ handler test ใส่ผู้ใช้ปลอมได้
func (h *Handler) registerRoutes(router fiber.Router, auth fiber.Handler) {
	router.Get("/customers/:id/courses", auth, h.ListCustomerCourses)
	router.Get("/customers/:id/course-usages", auth, h.ListCustomerUsages)
	router.Post("/course-usages", auth, middleware.ReqEmptyCheck, h.RecordUsage)
}

// RecordUsage POST /api/course-usages (เฉพาะบัญชีสาขา) สร้างใหม่ 201 · ส่งซ้ำรหัสเดิม 200
func (h *Handler) RecordUsage(c fiber.Ctx) error {
	user, ok := currentuser.FromCtx(c)
	if !ok {
		return _package.SendError(c, errLoginRequired, module)
	}
	var req RecordUsageRequest
	if err := c.Bind().Body(&req); err != nil {
		return _package.SendBadBody(c, err)
	}
	result, err := h.service.RecordUsage(c.Context(), user, req)
	if err != nil {
		return _package.SendError(c, err, module)
	}
	status, msg := fiber.StatusCreated, "Course usage recorded successfully"
	if result.Replayed {
		status, msg = fiber.StatusOK, "Course usage already recorded"
	}
	return _package.SendJSON(c, status, _package.SuccessResponse(msg, result))
}

// ListCustomerCourses GET /api/customers/:id/courses
func (h *Handler) ListCustomerCourses(c fiber.Ctx) error {
	courses, err := h.service.ListCustomerCourses(c.Context(), c.Params("id"))
	if err != nil {
		return _package.SendError(c, err, module)
	}
	return _package.SendJSON(c, fiber.StatusOK,
		_package.SuccessResponse("Customer courses retrieved successfully", courses))
}

// ListCustomerUsages GET /api/customers/:id/course-usages?page=&page_size=
func (h *Handler) ListCustomerUsages(c fiber.Ctx) error {
	q := ListUsagesQuery{Page: c.Query("page"), PageSize: c.Query("page_size")}
	usages, meta, err := h.service.ListCustomerUsages(c.Context(), c.Params("id"), q)
	if err != nil {
		return _package.SendError(c, err, module)
	}
	return _package.SendJSON(c, fiber.StatusOK,
		_package.SuccessPagedResponse("Course usages retrieved successfully", usages, meta))
}
