package employee

import (
	"backend/internal/currentuser"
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
func (h *Handler) registerRoutes(router fiber.Router, auth fiber.Handler) {
	employees := router.Group("/employees", auth)
	employees.Get("", h.ListEmployees) // ทุกบัญชี (ช่องเลือกพนักงานทุกหน้าใช้)
	// ด่าน admin ใส่ทีละเส้นทาง ห้ามย้ายไปที่ group: บัญชีสาขาต้องยังเรียก GET ได้
	employees.Post("", middleware.RequireAdminMiddleware, middleware.ReqEmptyCheck, h.CreateEmployee)
	employees.Patch("/:id", middleware.RequireAdminMiddleware, middleware.ReqEmptyCheck, h.UpdateEmployee)
}

// CreateEmployee POST /api/employees (admin เท่านั้น เช็คที่ route) body { name, role, branch_id }
func (h *Handler) CreateEmployee(c fiber.Ctx) error {
	var req CreateEmployeeRequest
	if err := c.Bind().Body(&req); err != nil {
		return _package.SendBadBody(c, err)
	}

	emp, err := h.service.CreateEmployee(c.Context(), req)
	if err != nil {
		return _package.SendError(c, err, "employee")
	}
	return _package.SendJSON(c, fiber.StatusCreated,
		_package.SuccessResponse("Employee created successfully", emp))
}

// UpdateEmployee PATCH /api/employees/:id (admin เท่านั้น เช็คที่ route)
// body เฉพาะช่องที่แก้ { name?, role?, branch_id?, is_active? }
func (h *Handler) UpdateEmployee(c fiber.Ctx) error {
	var req UpdateEmployeeRequest
	if err := c.Bind().Body(&req); err != nil {
		return _package.SendBadBody(c, err)
	}

	emp, err := h.service.UpdateEmployee(c.Context(), c.Params("id"), req)
	if err != nil {
		return _package.SendError(c, err, "employee")
	}
	return _package.SendJSON(c, fiber.StatusOK,
		_package.SuccessResponse("Employee updated successfully", emp))
}

// ListEmployees GET /api/employees?branch_id=&active=
// กติกาว่าใครเห็นสาขา/สถานะไหน อยู่ที่ service.ListEmployees
func (h *Handler) ListEmployees(c fiber.Ctx) error {
	user, ok := currentuser.FromCtx(c)
	if !ok {
		return _package.SendError(c,
			_package.NewAppError("Login required", _package.CodeUnauthorized, ""), "employee")
	}

	q := ListEmployeesQuery{BranchID: c.Query("branch_id"), Active: c.Query("active")}
	items, err := h.service.ListEmployees(c.Context(), user, q)
	if err != nil {
		return _package.SendError(c, err, "employee")
	}
	return _package.SendJSON(c, fiber.StatusOK,
		_package.SuccessResponse("Employees retrieved successfully", items))
}
