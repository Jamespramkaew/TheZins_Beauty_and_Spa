package serviceusage

import (
	"backend/internal/middleware"
	_package "backend/package"

	"github.com/gofiber/fiber/v3"
)

const module = "service-usage"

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
