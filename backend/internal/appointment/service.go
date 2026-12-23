package appointment

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"backend/internal/currentuser"
	"backend/internal/models"
	_package "backend/package"
)

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// bangkok วันของคิวนับตามเวลาไทย (UTC+7 ไม่มี DST) FixedZone ไม่ต้องพึ่ง tzdata ของเครื่อง
var bangkok = time.FixedZone("Asia/Bangkok", 7*60*60)

const dateLayout = "2006-01-02"

type Service interface {
	ListByDay(ctx context.Context, user *currentuser.CurrentUser, q ListAppointmentsQuery) (DayAppointments, error)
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
