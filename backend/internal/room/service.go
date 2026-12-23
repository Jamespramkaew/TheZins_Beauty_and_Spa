package room

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"backend/internal/branch"
	"backend/internal/currentuser"
	"backend/internal/models"
	_package "backend/package"
)

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

const maxNameChars = 50 // rooms.room_name varchar(50) นับเป็นตัวอักษร ไม่ใช่ byte

type Service interface {
	ListRooms(ctx context.Context, user *currentuser.CurrentUser, q ListRoomsQuery) ([]RoomResponse, error)
	CreateRoom(ctx context.Context, req CreateRoomRequest) (RoomResponse, error)
	UpdateRoom(ctx context.Context, id string, req UpdateRoomRequest) (RoomResponse, error)
}

type service struct {
	repository       Repository
	branchRepository branch.Repository
}

func NewService(repository Repository, branchRepository branch.Repository) Service {
	return &service{repository: repository, branchRepository: branchRepository}
}

func invalid(format string, args ...any) error {
	return _package.NewAppError("Invalid request", _package.CodeValidation, fmt.Sprintf(format, args...))
}

func notFound(id string) error {
	return _package.NewAppError("Room not found", _package.CodeNotFound,
		fmt.Sprintf("Room with id '%s' not found", id))
}

func duplicateName(name string) error {
	return _package.NewAppError("Room name already exists", _package.CodeConflict,
		fmt.Sprintf("A room named '%s' already exists in this branch", name))
}

func hasUpcoming(n int64) error {
	return _package.NewAppError("Room has upcoming appointments", _package.CodeConflict,
		fmt.Sprintf("room has %d upcoming appointments; reschedule or cancel them first", n))
}

// ListRooms ห้องเรียงตามรหัสสาขา แล้วตามชื่อห้อง
// admin: เลือกสาขา (q.BranchID ว่าง = ทุกสาขา) และสถานะ (q.Active ว่าง = เฉพาะที่เปิดใช้) ได้
// บัญชีสาขา: ถูกบังคับเป็นห้องที่เปิดใช้ของสาขาตัวเองเสมอ (ไม่สนค่าที่ส่งมา กันดูข้ามสาขา)
func (s *service) ListRooms(ctx context.Context, user *currentuser.CurrentUser, q ListRoomsQuery) ([]RoomResponse, error) {
	activeOnly := true
	f := ListFilter{Active: &activeOnly}

	if user.Role == "admin" {
		f.BranchID = strings.TrimSpace(q.BranchID)
		if f.BranchID != "" && !uuidPattern.MatchString(f.BranchID) {
			return nil, invalid("branch_id must be a valid UUID")
		}
		active, err := parseActive(q.Active)
		if err != nil {
			return nil, err
		}
		f.Active = active
	} else {
		if user.BranchID == nil || *user.BranchID == "" {
			return nil, _package.NewAppError("Branch is required", _package.CodeForbidden, "Your account is not linked to a branch")
		}
		f.BranchID = *user.BranchID
	}

	rooms, err := s.repository.ListRooms(ctx, f)
	if err != nil {
		return nil, err
	}
	items := make([]RoomResponse, 0, len(rooms))
	for _, r := range rooms {
		items = append(items, toResponse(r))
	}
	return items, nil
}

// CreateRoom เพิ่มห้อง (admin เท่านั้น ด่านอยู่ที่ route) · ห้องใหม่เปิดใช้เสมอ
func (s *service) CreateRoom(ctx context.Context, req CreateRoomRequest) (RoomResponse, error) {
	var empty RoomResponse

	name, err := parseName(req.RoomName)
	if err != nil {
		return empty, err
	}
	b, err := s.openBranch(ctx, req.BranchID)
	if err != nil {
		return empty, err
	}

	exists, err := s.repository.ExistsName(ctx, b.ID, name, "")
	if err != nil {
		return empty, err
	}
	if exists {
		return empty, duplicateName(name)
	}

	room := models.Room{BranchID: b.ID, RoomName: name, IsActive: true}
	if err := s.repository.CreateRoom(ctx, &room); err != nil {
		return empty, err
	}
	room.Branch = b
	return toResponse(room), nil
}

// UpdateRoom แก้ชื่อ / ปิด-เปิดใช้ เฉพาะช่องที่ส่งมา (admin เท่านั้น ด่านอยู่ที่ route)
// ปิดใช้ = is_active false (ไม่ลบจริง คิวเก่ายังผูกกับห้องนี้) · ยังมีคิวที่ยังไม่จบ = 409
// เปิดห้องกลับในสาขาที่ปิดไปแล้วได้ (ไม่มีผลอะไร เพราะสาขาที่ปิดจองคิวไม่ได้อยู่แล้ว)
func (s *service) UpdateRoom(ctx context.Context, id string, req UpdateRoomRequest) (RoomResponse, error) {
	var empty RoomResponse

	if !uuidPattern.MatchString(id) {
		return empty, invalid("id must be a valid UUID")
	}
	if req.RoomName == nil && req.IsActive == nil {
		return empty, invalid("at least one of room_name, is_active is required")
	}

	current, err := s.repository.FindRoomById(ctx, id)
	if err != nil {
		return empty, err
	}
	if current == nil {
		return empty, notFound(id)
	}

	// ค่าหลังแก้ (เริ่มจากค่าเดิม แล้วทับด้วยช่องที่ส่งมา) · fields = เฉพาะคอลัมน์ที่เปลี่ยนจริง
	next := *current
	fields := map[string]any{}

	if req.RoomName != nil {
		name, err := parseName(*req.RoomName)
		if err != nil {
			return empty, err
		}
		if name != current.RoomName {
			exists, err := s.repository.ExistsName(ctx, current.BranchID, name, id)
			if err != nil {
				return empty, err
			}
			if exists {
				return empty, duplicateName(name)
			}
			next.RoomName = name
			fields["room_name"] = name
		}
	}
	if req.IsActive != nil && *req.IsActive != current.IsActive {
		next.IsActive = *req.IsActive
		fields["is_active"] = *req.IsActive
	}

	if len(fields) > 0 {
		upcoming, err := s.repository.UpdateRoom(ctx, id, fields)
		if err != nil {
			return empty, err
		}
		if upcoming > 0 {
			return empty, hasUpcoming(upcoming)
		}
	}
	return toResponse(next), nil
}

// openBranch ตรวจ branch_id: UUID + มีจริง + เปิดใช้งาน (ไม่ตรวจ = ชน FK แล้วได้ 500)
func (s *service) openBranch(ctx context.Context, raw string) (*models.Branch, error) {
	id := strings.TrimSpace(raw)
	if id == "" {
		return nil, invalid("branch_id is required")
	}
	if !uuidPattern.MatchString(id) {
		return nil, invalid("branch_id must be a valid UUID")
	}
	b, err := s.branchRepository.FindBranchById(ctx, id)
	if err != nil {
		return nil, err
	}
	if b == nil {
		return nil, invalid("branch not found")
	}
	if !b.IsActive {
		return nil, invalid("branch is not active")
	}
	return b, nil
}

// parseName ตัดช่องว่างหัวท้าย · ห้ามว่าง · ไม่เกิน 50 ตัวอักษร
func parseName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", invalid("room_name is required")
	}
	if utf8.RuneCountInString(name) > maxNameChars {
		return "", invalid("room_name must be at most %d characters", maxNameChars)
	}
	return name, nil
}

// parseActive แปลง ?active= เป็นตัวกรอง: ว่าง/true = เปิดใช้ · false = ปิดใช้ · all = nil (ทั้งหมด)
// แบบเดียวกับ ?active= ของ GET /api/employees
func parseActive(raw string) (*bool, error) {
	var active bool
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "true":
		active = true
	case "false":
		active = false
	case "all":
		return nil, nil
	default:
		return nil, invalid("active must be one of: true, false, all")
	}
	return &active, nil
}

func toResponse(r models.Room) RoomResponse {
	res := RoomResponse{ID: r.ID, RoomName: r.RoomName, BranchID: r.BranchID, IsActive: r.IsActive}
	if r.Branch != nil {
		res.Branch = &BranchInfo{ID: r.Branch.ID, Code: r.Branch.Code, Name: r.Branch.Name, IsActive: r.Branch.IsActive}
	}
	return res
}
