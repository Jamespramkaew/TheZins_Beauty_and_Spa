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
