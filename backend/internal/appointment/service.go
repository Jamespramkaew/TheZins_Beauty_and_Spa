package appointment

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"backend/internal/currentuser"
	"backend/internal/models"
	_package "backend/package"
)

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// bangkok วันของคิวนับตามเวลาไทย (UTC+7 ไม่มี DST) FixedZone ไม่ต้องพึ่ง tzdata ของเครื่อง
var bangkok = time.FixedZone("Asia/Bangkok", 7*60*60)

const dateLayout = "2006-01-02"

const (
	maxStaff     = 10             // พนักงานต่อคิว
	maxNoteChars = 500            // หมายเหตุ นับเป็นตัวอักษร
	maxDuration  = 12 * time.Hour // กันพิมพ์วันผิด เช่น จบวันถัดไป
)

type Service interface {
	ListByDay(ctx context.Context, user *currentuser.CurrentUser, q ListAppointmentsQuery) (DayAppointments, error)
	Create(ctx context.Context, user *currentuser.CurrentUser, req CreateAppointmentRequest) (AppointmentResponse, error)
}

type service struct {
	repository Repository
	now        func() time.Time
}

func NewService(repository Repository) Service {
	return &service{repository: repository, now: time.Now}
}

func invalid(format string, args ...any) error {
	return _package.NewAppError("Invalid request", _package.CodeValidation, fmt.Sprintf(format, args...))
}

// ErrBranchOnly จองคิวได้เฉพาะบัญชีสาขา (admin ไม่ผูกสาขา จึงไม่รู้ว่าจองให้สาขาไหน)
var ErrBranchOnly = _package.NewAppError("Branch account required", _package.CodeForbidden,
	"Only branch accounts can book appointments")

// roomTaken ห้องนี้มีคิว (จองไว้ / มาแล้ว) เวลาทับอยู่
func roomTaken() error {
	return _package.NewAppError("Room is already booked", _package.CodeConflict,
		"room is already booked for this time")
}

// ListByDay คิวของวันเดียว (ตามเวลาไทย) ทุกสถานะ
// admin: เลือกสาขาได้ (ว่าง = ทุกสาขา) · บัญชีสาขา: ถูกบังคับเป็นสาขาตัวเองเสมอ (ไม่สน branch_id ที่ส่งมา)
func (s *service) ListByDay(ctx context.Context, user *currentuser.CurrentUser, q ListAppointmentsQuery) (DayAppointments, error) {
	var empty DayAppointments

	day, err := s.parseDate(q.Date)
	if err != nil {
		return empty, err
	}

	f := ListFilter{From: day, To: day.AddDate(0, 0, 1)}
	if user.Role == "admin" {
		f.BranchID = strings.TrimSpace(q.BranchID)
		if f.BranchID != "" && !uuidPattern.MatchString(f.BranchID) {
			return empty, invalid("branch_id must be a valid UUID")
		}
	} else {
		if user.BranchID == nil || *user.BranchID == "" {
			return empty, _package.NewAppError("Branch is required", _package.CodeForbidden, "Your account is not linked to a branch")
		}
		f.BranchID = *user.BranchID
	}

	rows, err := s.repository.ListByRange(ctx, f)
	if err != nil {
		return empty, err
	}
	ids := make([]string, 0, len(rows))
	for _, a := range rows {
		ids = append(ids, a.ID)
	}
	staff, err := s.repository.StaffOf(ctx, ids)
	if err != nil {
		return empty, err
	}

	items := make([]AppointmentResponse, 0, len(rows))
	for _, a := range rows {
		items = append(items, toResponse(a, staff[a.ID]))
	}
	return DayAppointments{Date: day.Format(dateLayout), Appointments: items}, nil
}

// Create จองคิว 1 คิว (บัญชีสาขาเท่านั้น) · ตรวจรูปแบบที่นี่ (ไม่แตะ DB) แล้วให้ repository ตรวจกับข้อมูลจริงและบันทึกใน tx เดียว
// คืนคิวที่บันทึกแล้ว หน้าตาเดียวกับ GET /api/appointments
func (s *service) Create(ctx context.Context, user *currentuser.CurrentUser, req CreateAppointmentRequest) (AppointmentResponse, error) {
	var empty AppointmentResponse
	if user == nil || user.Role != "branch" || user.BranchID == nil || *user.BranchID == "" {
		return empty, ErrBranchOnly
	}
	in, err := s.validateCreate(req)
	if err != nil {
		return empty, err
	}
	in.BranchID = *user.BranchID

	id, err := s.repository.Create(ctx, in)
	if err != nil {
		return empty, err
	}
	a, err := s.repository.FindByID(ctx, id)
	if err != nil {
		return empty, err
	}
	if a == nil {
		return empty, fmt.Errorf("appointment %s not found right after create", id)
	}
	staff, err := s.repository.StaffOf(ctx, []string{id})
	if err != nil {
		return empty, err
	}
	return toResponse(*a, staff[id]), nil
}

// validateCreate ตรวจรูปแบบ body (ยังไม่แตะ DB) แล้วแปลงเป็น NewAppointment (ยังไม่มี BranchID)
func (s *service) validateCreate(req CreateAppointmentRequest) (NewAppointment, error) {
	var in NewAppointment

	in.CustomerID = strings.TrimSpace(req.CustomerID)
	if in.CustomerID == "" {
		return in, invalid("customer_id is required")
	}
	if !uuidPattern.MatchString(in.CustomerID) {
		return in, invalid("customer_id must be a valid UUID")
	}
	in.RoomID = strings.TrimSpace(req.RoomID)
	if in.RoomID == "" {
		return in, invalid("room_id is required")
	}
	if !uuidPattern.MatchString(in.RoomID) {
		return in, invalid("room_id must be a valid UUID")
	}

	start, err := parseTime("start_at", req.StartAt)
	if err != nil {
		return in, err
	}
	end, err := parseTime("end_at", req.EndAt)
	if err != nil {
		return in, err
	}
	if !end.After(start) {
		return in, invalid("end_at must be after start_at")
	}
	if end.Sub(start) > maxDuration {
		return in, invalid("an appointment can be at most %d hours long", int(maxDuration.Hours()))
	}
	// คิวที่จบไปแล้วจองไม่ได้ · คิวที่เริ่มไปแล้วแต่ยังไม่จบ (ลูกค้า walk-in) จองได้
	if !end.After(s.now()) {
		return in, invalid("end_at must be in the future")
	}
	in.StartAt, in.EndAt = start, end

	if len(req.StaffIDs) > maxStaff {
		return in, invalid("staff_ids can have at most %d employees", maxStaff)
	}
	seen := make(map[string]bool, len(req.StaffIDs))
	in.StaffIDs = make([]string, 0, len(req.StaffIDs))
	for i, raw := range req.StaffIDs {
		id := strings.TrimSpace(raw)
		if !uuidPattern.MatchString(id) {
			return in, invalid("staff_ids[%d] must be a valid UUID", i)
		}
		key := strings.ToLower(id)
		if seen[key] {
			return in, invalid("staff_ids[%d] is a duplicate", i)
		}
		seen[key] = true
		in.StaffIDs = append(in.StaffIDs, id)
	}

	in.Note = strings.TrimSpace(req.Note)
	if utf8.RuneCountInString(in.Note) > maxNoteChars {
		return in, invalid("note must be at most %d characters", maxNoteChars)
	}
	return in, nil
}

// parseTime RFC 3339 ที่ต้องมีโซนเวลา (Z หรือ +07:00) · ไม่มีโซน = 400 เพราะเดาไม่ได้ว่าเวลาไหน
func parseTime(field, raw string) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, invalid("%s is required", field)
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}, invalid("%s must be an RFC 3339 time with a timezone, e.g. 2026-12-24T10:00:00+07:00", field)
	}
	return t, nil
}

// parseDate YYYY-MM-DD → เที่ยงคืนเวลาไทยของวันนั้น · ว่าง = วันนี้ (เวลาไทย)
func (s *service) parseDate(raw string) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		y, m, d := s.now().In(bangkok).Date()
		return time.Date(y, m, d, 0, 0, 0, 0, bangkok), nil
	}
	day, err := time.ParseInLocation(dateLayout, raw, bangkok)
	if err != nil {
		return time.Time{}, invalid("date must be in YYYY-MM-DD format")
	}
	return day, nil
}

func toResponse(a models.Appointment, staff []models.Employee) AppointmentResponse {
	res := AppointmentResponse{
		ID:        a.ID,
		StartAt:   a.StartAt.In(bangkok),
		EndAt:     a.EndAt.In(bangkok),
		Status:    a.Status,
		Note:      a.Note,
		Staff:     make([]StaffInfo, 0, len(staff)),
		CreatedAt: a.CreatedAt.In(bangkok),
	}
	if a.Room != nil {
		res.Room = RoomInfo{ID: a.Room.ID, RoomName: a.Room.RoomName, IsActive: a.Room.IsActive}
		if a.Room.Branch != nil {
			res.Room.Branch = BranchInfo{ID: a.Room.Branch.ID, Code: a.Room.Branch.Code, Name: a.Room.Branch.Name}
		}
	}
	if a.Customer != nil {
		c := a.Customer
		res.Customer = CustomerInfo{ID: c.ID, HnNo: c.HnNo, Fname: c.Fname, Lname: c.Lname, Nickname: c.Nickname, Tel: c.Tel}
	}
	for _, e := range staff {
		res.Staff = append(res.Staff, StaffInfo{ID: e.ID, Name: e.Name, Role: e.Role, IsActive: e.IsActive})
	}
	return res
}
