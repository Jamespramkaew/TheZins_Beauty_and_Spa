package room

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
	rooms := router.Group("/rooms", auth)
	rooms.Get("", h.ListRooms) // ทุกบัญชี (ช่องเลือกห้องตอนจองคิว)
	// ด่าน admin ใส่ทีละเส้นทาง ห้ามย้ายไปที่ group: บัญชีสาขาต้องยังเรียก GET ได้
	rooms.Post("", middleware.RequireAdminMiddleware, middleware.ReqEmptyCheck, h.CreateRoom)
	rooms.Patch("/:id", middleware.RequireAdminMiddleware, middleware.ReqEmptyCheck, h.UpdateRoom)
}

// ListRooms GET /api/rooms?branch_id=&active=
// กติกาว่าใครเห็นสาขา/สถานะไหน อยู่ที่ service.ListRooms
func (h *Handler) ListRooms(c fiber.Ctx) error {
	user, ok := currentuser.FromCtx(c)
	if !ok {
		return _package.SendError(c,
			_package.NewAppError("Login required", _package.CodeUnauthorized, ""), "room")
	}

	q := ListRoomsQuery{BranchID: c.Query("branch_id"), Active: c.Query("active")}
	items, err := h.service.ListRooms(c.Context(), user, q)
	if err != nil {
		return _package.SendError(c, err, "room")
	}
	return _package.SendJSON(c, fiber.StatusOK,
		_package.SuccessResponse("Rooms retrieved successfully", items))
}

// CreateRoom POST /api/rooms (admin เท่านั้น เช็คที่ route) body { branch_id, room_name }
func (h *Handler) CreateRoom(c fiber.Ctx) error {
	var req CreateRoomRequest
	if err := c.Bind().Body(&req); err != nil {
		return _package.SendBadBody(c, err)
	}

	room, err := h.service.CreateRoom(c.Context(), req)
	if err != nil {
		return _package.SendError(c, err, "room")
	}
	return _package.SendJSON(c, fiber.StatusCreated,
		_package.SuccessResponse("Room created successfully", room))
}

// UpdateRoom PATCH /api/rooms/:id (admin เท่านั้น เช็คที่ route) body เฉพาะช่องที่แก้ { room_name?, is_active? }
func (h *Handler) UpdateRoom(c fiber.Ctx) error {
	var req UpdateRoomRequest
	if err := c.Bind().Body(&req); err != nil {
		return _package.SendBadBody(c, err)
	}

	room, err := h.service.UpdateRoom(c.Context(), c.Params("id"), req)
	if err != nil {
		return _package.SendError(c, err, "room")
	}
	return _package.SendJSON(c, fiber.StatusOK,
		_package.SuccessResponse("Room updated successfully", room))
}
