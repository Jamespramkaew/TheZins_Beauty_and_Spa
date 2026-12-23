package appointment

import (
	"context"
	"fmt"
	"regexp"
	"slices"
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
	Update(ctx context.Context, user *currentuser.CurrentUser, id string, req UpdateAppointmentRequest) (AppointmentResponse, error)
	UpdateStatus(ctx context.Context, user *currentuser.CurrentUser, id string, req UpdateStatusRequest) (AppointmentResponse, error)
	Delete(ctx context.Context, user *currentuser.CurrentUser, id string) error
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

// ErrBranchOnlyChange แก้ / เปลี่ยนสถานะ / ลบคิว ได้เฉพาะบัญชีสาขาเจ้าของคิว (admin ดูได้อย่างเดียว)
var ErrBranchOnlyChange = _package.NewAppError("Branch account required", _package.CodeForbidden,
	"Only branch accounts can change appointments")

// roomTaken ห้องนี้มีคิว (จองไว้ / มาแล้ว) เวลาทับอยู่
func roomTaken() error {
	return _package.NewAppError("Room is already booked", _package.CodeConflict,
		"room is already booked for this time")
}

// notFound ไม่มีคิวนี้ หรือเป็นคิวของสาขาอื่น (ตอบเหมือนกัน ไม่บอกว่าคิวของสาขาอื่นมีอยู่จริง)
func notFound(id string) error {
	return _package.NewAppError("Appointment not found", _package.CodeNotFound,
		fmt.Sprintf("appointment not found: %s", id))
}

// notBooked คิวจบไปแล้ว (มาแล้ว / ไม่มา / ยกเลิก) เป็นประวัติ แก้หรือลบไม่ได้
func notBooked(status string) error {
	return _package.NewAppError("Appointment is closed", _package.CodeConflict,
		fmt.Sprintf("only booked appointments can be changed (current status: %s)", status))
}

func endInPast() error { return invalid("end_at must be in the future") }

// branchOf สาขาของบัญชีสาขา · admin หรือบัญชีที่ไม่ผูกสาขา = false
func branchOf(user *currentuser.CurrentUser) (string, bool) {
	if user == nil || user.Role != "branch" || user.BranchID == nil || *user.BranchID == "" {
		return "", false
	}
	return *user.BranchID, true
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
	branchID, ok := branchOf(user)
	if !ok {
		return empty, ErrBranchOnly
	}
	in, err := s.validateCreate(req)
	if err != nil {
		return empty, err
	}
	in.BranchID = branchID

	id, err := s.repository.Create(ctx, in)
	if err != nil {
		return empty, err
	}
	return s.load(ctx, id)
}

// Update แก้คิวที่ยัง booked เฉพาะช่องที่ส่งมา (เลื่อนเวลา ย้ายห้อง เปลี่ยนลูกค้า/พนักงาน แก้หมายเหตุ)
// คืนคิวหลังแก้ หน้าตาเดียวกับ GET
func (s *service) Update(ctx context.Context, user *currentuser.CurrentUser, id string, req UpdateAppointmentRequest) (AppointmentResponse, error) {
	var empty AppointmentResponse
	branchID, id, err := authorizeChange(user, id)
	if err != nil {
		return empty, err
	}
	ch, err := s.validateUpdate(req)
	if err != nil {
		return empty, err
	}
	if err := s.repository.Update(ctx, id, branchID, ch); err != nil {
		return empty, err
	}
	return s.load(ctx, id)
}

// UpdateStatus booked → done / cancelled / no-show · เปลี่ยนแล้วย้อนกลับไม่ได้ (ต้องจองใหม่)
func (s *service) UpdateStatus(ctx context.Context, user *currentuser.CurrentUser, id string, req UpdateStatusRequest) (AppointmentResponse, error) {
	var empty AppointmentResponse
	branchID, id, err := authorizeChange(user, id)
	if err != nil {
		return empty, err
	}
	status := strings.TrimSpace(req.Status)
	switch status {
	case "done", "cancelled", "no-show":
	case "":
		return empty, invalid("status is required")
	default:
		return empty, invalid("status must be one of: done, cancelled, no-show")
	}
	if err := s.repository.SetStatus(ctx, id, branchID, status); err != nil {
		return empty, err
	}
	return s.load(ctx, id)
}

// Delete ลบคิวที่กรอกผิดออกจริง เฉพาะคิวที่ยัง booked · ลูกค้ายกเลิกให้ใช้ UpdateStatus (เก็บประวัติ)
func (s *service) Delete(ctx context.Context, user *currentuser.CurrentUser, id string) error {
	branchID, id, err := authorizeChange(user, id)
	if err != nil {
		return err
	}
	return s.repository.Delete(ctx, id, branchID)
}

// authorizeChange สิทธิ์ + รูปแบบ id ของเส้นที่แก้คิวเดิม · คืนสาขาของผู้ใช้กับ id ที่พร้อมใช้
// คิวเป็นของสาขานี้จริงไหม repository เช็คตอนล็อกแถว
func authorizeChange(user *currentuser.CurrentUser, rawID string) (branchID, id string, err error) {
	branchID, ok := branchOf(user)
	if !ok {
		return "", "", ErrBranchOnlyChange
	}
	id, err = parseUUID("id", rawID)
	return branchID, id, err
}

// load คิวที่เพิ่งบันทึก หน้าตาเดียวกับ GET
func (s *service) load(ctx context.Context, id string) (AppointmentResponse, error) {
	var empty AppointmentResponse
	a, err := s.repository.FindByID(ctx, id)
	if err != nil {
		return empty, err
	}
	if a == nil {
		return empty, fmt.Errorf("appointment %s not found right after saving", id)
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
	var err error
	if in.CustomerID, err = parseUUID("customer_id", req.CustomerID); err != nil {
		return in, err
	}
	if in.RoomID, err = parseUUID("room_id", req.RoomID); err != nil {
		return in, err
	}
	if in.StartAt, in.EndAt, err = parsePeriod(req.StartAt, req.EndAt); err != nil {
		return in, err
	}
	// คิวที่จบไปแล้วจองไม่ได้ · คิวที่เริ่มไปแล้วแต่ยังไม่จบ (ลูกค้า walk-in) จองได้
	if !in.EndAt.After(s.now()) {
		return in, endInPast()
	}
	if in.StaffIDs, err = parseStaff(req.StaffIDs); err != nil {
		return in, err
	}
	in.Note, err = parseNote(req.Note)
	return in, err
}

// validateUpdate ตรวจเฉพาะช่องที่ส่งมา ด้วยกติกาเดียวกับตอนจอง
// เวลาที่ผ่านไปแล้ว repository เช็คเอง เพราะต้องรู้ก่อนว่าเวลาเปลี่ยนจากเดิมจริงไหม
func (s *service) validateUpdate(req UpdateAppointmentRequest) (Changes, error) {
	ch := Changes{Now: s.now()}
	if req.CustomerID == nil && req.RoomID == nil && req.StartAt == nil && req.EndAt == nil &&
		req.StaffIDs == nil && req.Note == nil {
		return ch, invalid("at least one of customer_id, room_id, start_at, end_at, staff_ids, note is required")
	}
	if req.CustomerID != nil {
		id, err := parseUUID("customer_id", *req.CustomerID)
		if err != nil {
			return ch, err
		}
		ch.CustomerID = &id
	}
	if req.RoomID != nil {
		id, err := parseUUID("room_id", *req.RoomID)
		if err != nil {
			return ch, err
		}
		ch.RoomID = &id
	}
	// ส่งมาข้างเดียวเดาไม่ได้ว่าจะเลื่อนทั้งคิวหรือย่อ/ขยายเวลา
	if (req.StartAt == nil) != (req.EndAt == nil) {
		return ch, invalid("start_at and end_at must be sent together")
	}
	if req.StartAt != nil {
		start, end, err := parsePeriod(*req.StartAt, *req.EndAt)
		if err != nil {
			return ch, err
		}
		ch.StartAt, ch.EndAt = &start, &end
	}
	if req.StaffIDs != nil {
		ids, err := parseStaff(*req.StaffIDs)
		if err != nil {
			return ch, err
		}
		ch.StaffIDs = &ids
	}
	if req.Note != nil {
		note, err := parseNote(*req.Note)
		if err != nil {
			return ch, err
		}
		ch.Note = &note
	}
	return ch, nil
}

// parseUUID คืนเป็นตัวพิมพ์เล็กเหมือนที่ Postgres คืนมา จะได้เทียบกับค่าในฐานข้อมูลตรง ๆ ได้
func parseUUID(field, raw string) (string, error) {
	id := strings.ToLower(strings.TrimSpace(raw))
	if id == "" {
		return "", invalid("%s is required", field)
	}
	if !uuidPattern.MatchString(id) {
		return "", invalid("%s must be a valid UUID", field)
	}
	return id, nil
}

// parsePeriod ช่วงเวลาของคิว: จบหลังเริ่ม และยาวไม่เกิน maxDuration
func parsePeriod(rawStart, rawEnd string) (start, end time.Time, err error) {
	if start, err = parseTime("start_at", rawStart); err != nil {
		return start, end, err
	}
	if end, err = parseTime("end_at", rawEnd); err != nil {
		return start, end, err
	}
	if !end.After(start) {
		return start, end, invalid("end_at must be after start_at")
	}
	if end.Sub(start) > maxDuration {
		return start, end, invalid("an appointment can be at most %d hours long", int(maxDuration.Hours()))
	}
	return start, end, nil
}

// parseStaff รายชื่อพนักงาน: ไม่เกิน maxStaff ไม่ซ้ำ (ไม่สนตัวพิมพ์เล็ก/ใหญ่)
func parseStaff(raw []string) ([]string, error) {
	if len(raw) > maxStaff {
		return nil, invalid("staff_ids can have at most %d employees", maxStaff)
	}
	ids := make([]string, 0, len(raw))
	for i, r := range raw {
		id := strings.ToLower(strings.TrimSpace(r))
		if !uuidPattern.MatchString(id) {
			return nil, invalid("staff_ids[%d] must be a valid UUID", i)
		}
		if slices.Contains(ids, id) {
			return nil, invalid("staff_ids[%d] is a duplicate", i)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func parseNote(raw string) (string, error) {
	note := strings.TrimSpace(raw)
	if utf8.RuneCountInString(note) > maxNoteChars {
		return "", invalid("note must be at most %d characters", maxNoteChars)
	}
	return note, nil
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
