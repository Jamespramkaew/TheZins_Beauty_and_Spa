package appointment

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
	appointments := router.Group("/appointments", auth)
	appointments.Get("", h.ListAppointments)                             // ทุกบัญชี · สาขาไหนดูได้ตัดสินที่ service
	appointments.Post("", middleware.ReqEmptyCheck, h.CreateAppointment) // บัญชีสาขาเท่านั้น (เช็คที่ service)
	// แก้ได้เฉพาะบัญชีสาขาเจ้าของคิว และเฉพาะคิวที่ยัง booked (เช็คที่ service / repository)
	appointments.Patch("/:id", middleware.ReqEmptyCheck, h.UpdateAppointment)
	appointments.Patch("/:id/status", middleware.ReqEmptyCheck, h.UpdateAppointmentStatus)
	appointments.Delete("/:id", h.DeleteAppointment)
}

// ListAppointments GET /api/appointments?date=YYYY-MM-DD&branch_id=
func (h *Handler) ListAppointments(c fiber.Ctx) error {
	user, ok := currentuser.FromCtx(c)
	if !ok {
		return _package.SendError(c,
			_package.NewAppError("Login required", _package.CodeUnauthorized, ""), "appointment")
	}

	q := ListAppointmentsQuery{Date: c.Query("date"), BranchID: c.Query("branch_id")}
	day, err := h.service.ListByDay(c.Context(), user, q)
	if err != nil {
		return _package.SendError(c, err, "appointment")
	}
	return _package.SendJSON(c, fiber.StatusOK,
		_package.SuccessResponse("Appointments retrieved successfully", day))
}

// CreateAppointment POST /api/appointments body { customer_id, room_id, start_at, end_at, staff_ids?, note? }
func (h *Handler) CreateAppointment(c fiber.Ctx) error {
	user, ok := currentuser.FromCtx(c)
	if !ok {
		return _package.SendError(c,
			_package.NewAppError("Login required", _package.CodeUnauthorized, ""), "appointment")
	}

	var req CreateAppointmentRequest
	if err := c.Bind().Body(&req); err != nil {
		return _package.SendBadBody(c, err)
	}

	appointment, err := h.service.Create(c.Context(), user, req)
	if err != nil {
		return _package.SendError(c, err, "appointment")
	}
	return _package.SendJSON(c, fiber.StatusCreated,
		_package.SuccessResponse("Appointment booked successfully", appointment))
}

// UpdateAppointment PATCH /api/appointments/:id
// body เฉพาะช่องที่แก้ { customer_id?, room_id?, start_at? + end_at?, staff_ids?, note? }
func (h *Handler) UpdateAppointment(c fiber.Ctx) error {
	user, ok := currentuser.FromCtx(c)
	if !ok {
		return _package.SendError(c,
			_package.NewAppError("Login required", _package.CodeUnauthorized, ""), "appointment")
	}

	var req UpdateAppointmentRequest
	if err := c.Bind().Body(&req); err != nil {
		return _package.SendBadBody(c, err)
	}

	appointment, err := h.service.Update(c.Context(), user, c.Params("id"), req)
	if err != nil {
		return _package.SendError(c, err, "appointment")
	}
	return _package.SendJSON(c, fiber.StatusOK,
		_package.SuccessResponse("Appointment updated successfully", appointment))
}

// UpdateAppointmentStatus PATCH /api/appointments/:id/status body { status: done | cancelled | no-show }
func (h *Handler) UpdateAppointmentStatus(c fiber.Ctx) error {
	user, ok := currentuser.FromCtx(c)
	if !ok {
		return _package.SendError(c,
			_package.NewAppError("Login required", _package.CodeUnauthorized, ""), "appointment")
	}

	var req UpdateStatusRequest
	if err := c.Bind().Body(&req); err != nil {
		return _package.SendBadBody(c, err)
	}

	appointment, err := h.service.UpdateStatus(c.Context(), user, c.Params("id"), req)
	if err != nil {
		return _package.SendError(c, err, "appointment")
	}
	return _package.SendJSON(c, fiber.StatusOK,
		_package.SuccessResponse("Appointment status updated successfully", appointment))
}

// DeleteAppointment DELETE /api/appointments/:id ลบจริง (คิวที่กรอกผิด)
func (h *Handler) DeleteAppointment(c fiber.Ctx) error {
	user, ok := currentuser.FromCtx(c)
	if !ok {
		return _package.SendError(c,
			_package.NewAppError("Login required", _package.CodeUnauthorized, ""), "appointment")
	}

	if err := h.service.Delete(c.Context(), user, c.Params("id")); err != nil {
		return _package.SendError(c, err, "appointment")
	}
	return _package.SendJSON(c, fiber.StatusOK,
		_package.SuccessResponse("Appointment deleted successfully", nil))
}
