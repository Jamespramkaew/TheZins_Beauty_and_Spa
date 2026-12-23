package appointment

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"backend/internal/currentuser"
	"backend/internal/models"
	_package "backend/package"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	ownBranchID   = "11111111-1111-1111-1111-111111111111"
	otherBranchID = "22222222-2222-2222-2222-222222222222"
)

// fakeStore จำตัวกรองที่ service ส่งมา แล้วคืนแถวที่เตรียมไว้
type fakeStore struct {
	rows      []models.Appointment
	staff     map[string][]models.Employee
	gotRange  ListFilter
	gotIDs    []string
	created   *NewAppointment // ค่าที่ service ส่งมาบันทึก (nil = ไม่ได้เรียก)
	createErr error
}

func (s *fakeStore) Create(_ context.Context, in NewAppointment) (string, error) {
	s.created = &in
	if s.createErr != nil {
		return "", s.createErr
	}
	return "new-id", nil
}

func (s *fakeStore) FindByID(_ context.Context, id string) (*models.Appointment, error) {
	in := s.created
	return &models.Appointment{
		ID: id, RoomID: in.RoomID, CustomerID: in.CustomerID, StartAt: in.StartAt, EndAt: in.EndAt,
		Status: "booked", Note: in.Note,
		Room:     &models.Room{ID: in.RoomID, RoomName: "ห้อง 1", IsActive: true, Branch: &models.Branch{ID: in.BranchID, Code: "S1"}},
		Customer: &models.Customer{ID: in.CustomerID, HnNo: "HN1"},
	}, nil
}

func (s *fakeStore) ListByRange(_ context.Context, f ListFilter) ([]models.Appointment, error) {
	s.gotRange = f
	return s.rows, nil
}

func (s *fakeStore) StaffOf(_ context.Context, ids []string) (map[string][]models.Employee, error) {
	s.gotIDs = ids
	if s.staff == nil {
		return map[string][]models.Employee{}, nil
	}
	return s.staff, nil
}

func newService(store *fakeStore, now time.Time) Service {
	return &service{repository: store, now: func() time.Time { return now }}
}

func ptr[T any](v T) *T { return &v }

var (
	admin       = &currentuser.CurrentUser{ID: "admin", Role: "admin"}
	branchUser  = &currentuser.CurrentUser{ID: "s1", Role: "branch", BranchID: ptr(ownBranchID)}
	someMoment  = time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	bangkokTime = func(y int, m time.Month, d, h, min int) time.Time { return time.Date(y, m, d, h, min, 0, 0, bangkok) }
)

func requireAppError(t *testing.T, err error, code, detail string) {
	t.Helper()
	var appErr *_package.AppError
	require.True(t, errors.As(err, &appErr), "ต้องเป็น AppError: %v", err)
	assert.Equal(t, code, appErr.Code)
	assert.Contains(t, appErr.Detail, detail)
}

// วันตามเวลาไทย: 2026-12-24 = [2026-12-23 17:00 UTC, 2026-12-24 17:00 UTC)
func TestListByDay_RangeIsThaiDay(t *testing.T) {
	store := &fakeStore{}
	got, err := newService(store, someMoment).ListByDay(context.Background(), admin, ListAppointmentsQuery{Date: "2026-12-24"})
	require.NoError(t, err)

	assert.Equal(t, "2026-12-24", got.Date)
	assert.True(t, store.gotRange.From.Equal(time.Date(2026, 12, 23, 17, 0, 0, 0, time.UTC)), store.gotRange.From)
	assert.True(t, store.gotRange.To.Equal(time.Date(2026, 12, 24, 17, 0, 0, 0, time.UTC)), store.gotRange.To)
}

// ไม่ส่ง date = วันนี้ตามเวลาไทย: 23 ธ.ค. 20:00 UTC คือ 24 ธ.ค. 03:00 ที่ไทยแล้ว
func TestListByDay_DefaultsToThaiToday(t *testing.T) {
	store := &fakeStore{}
	lateUTC := time.Date(2026, 12, 23, 20, 0, 0, 0, time.UTC)
	got, err := newService(store, lateUTC).ListByDay(context.Background(), admin, ListAppointmentsQuery{Date: " "})
	require.NoError(t, err)
	assert.Equal(t, "2026-12-24", got.Date)
	assert.True(t, store.gotRange.From.Equal(bangkokTime(2026, 12, 24, 0, 0)))
}

func TestListByDay_InvalidDate(t *testing.T) {
	for _, date := range []string{"24-12-2026", "2026-13-01", "2026-02-30", "today", "2026-12-24T00:00:00Z"} {
		t.Run(date, func(t *testing.T) {
			_, err := newService(&fakeStore{}, someMoment).ListByDay(context.Background(), admin, ListAppointmentsQuery{Date: date})
			requireAppError(t, err, _package.CodeValidation, "date must be in YYYY-MM-DD format")
		})
	}
}

// บัญชีสาขาถูกบังคับเป็นสาขาตัวเอง แม้จะส่ง branch_id ของสาขาอื่น (หรือค่าที่ผิดรูปแบบ) มา
func TestListByDay_BranchAccountForcedToOwnBranch(t *testing.T) {
	for _, asked := range []string{"", otherBranchID, "not-a-uuid"} {
		store := &fakeStore{}
		_, err := newService(store, someMoment).ListByDay(context.Background(), branchUser, ListAppointmentsQuery{BranchID: asked})
		require.NoError(t, err, asked)
		assert.Equal(t, ownBranchID, store.gotRange.BranchID, asked)
	}
}

func TestListByDay_BranchAccountWithoutBranchForbidden(t *testing.T) {
	for _, user := range []*currentuser.CurrentUser{
		{ID: "x", Role: "branch"},
		{ID: "y", Role: "branch", BranchID: ptr("")},
	} {
		_, err := newService(&fakeStore{}, someMoment).ListByDay(context.Background(), user, ListAppointmentsQuery{})
		requireAppError(t, err, _package.CodeForbidden, "not linked to a branch")
	}
}

func TestListByDay_AdminBranchFilter(t *testing.T) {
	store := &fakeStore{}
	svc := newService(store, someMoment)

	_, err := svc.ListByDay(context.Background(), admin, ListAppointmentsQuery{})
	require.NoError(t, err)
	assert.Equal(t, "", store.gotRange.BranchID, "ว่าง = ทุกสาขา")

	_, err = svc.ListByDay(context.Background(), admin, ListAppointmentsQuery{BranchID: " " + otherBranchID + " "})
	require.NoError(t, err)
	assert.Equal(t, otherBranchID, store.gotRange.BranchID)

	_, err = svc.ListByDay(context.Background(), admin, ListAppointmentsQuery{BranchID: "not-a-uuid"})
	requireAppError(t, err, _package.CodeValidation, "branch_id must be a valid UUID")
}

func TestListByDay_MapsRowsStaffAndThaiTime(t *testing.T) {
	start := time.Date(2026, 12, 24, 3, 0, 0, 0, time.UTC) // 10:00 ไทย
	store := &fakeStore{
		rows: []models.Appointment{
			{
				ID: "a1", StartAt: start, EndAt: start.Add(time.Hour), Status: "booked", Note: "แพ้ยา",
				Room:     &models.Room{ID: "r1", RoomName: "ห้อง 1", IsActive: true, Branch: &models.Branch{ID: ownBranchID, Code: "S1", Name: "สาขา 1"}},
				Customer: &models.Customer{ID: "c1", HnNo: "HN1", Fname: "สมใจ", Lname: "ใจดี", Nickname: "ใจ", Tel: "0800000000"},
			},
			{ID: "a2", StartAt: start, EndAt: start.Add(time.Hour), Status: "cancelled"},
		},
		staff: map[string][]models.Employee{
			"a1": {{ID: "e1", Name: "แอน", Role: "TP", IsActive: true}, {ID: "e2", Name: "บี", Role: "consult"}},
		},
	}
	got, err := newService(store, someMoment).ListByDay(context.Background(), branchUser, ListAppointmentsQuery{Date: "2026-12-24"})
	require.NoError(t, err)

	assert.Equal(t, []string{"a1", "a2"}, store.gotIDs)
	require.Len(t, got.Appointments, 2)
	a := got.Appointments[0]
	assert.Equal(t, "2026-12-24T10:00:00+07:00", a.StartAt.Format(time.RFC3339))
	assert.Equal(t, "2026-12-24T11:00:00+07:00", a.EndAt.Format(time.RFC3339))
	assert.Equal(t, RoomInfo{ID: "r1", RoomName: "ห้อง 1", IsActive: true, Branch: BranchInfo{ID: ownBranchID, Code: "S1", Name: "สาขา 1"}}, a.Room)
	assert.Equal(t, CustomerInfo{ID: "c1", HnNo: "HN1", Fname: "สมใจ", Lname: "ใจดี", Nickname: "ใจ", Tel: "0800000000"}, a.Customer)
	assert.Equal(t, []StaffInfo{{ID: "e1", Name: "แอน", Role: "TP", IsActive: true}, {ID: "e2", Name: "บี", Role: "consult"}}, a.Staff)
	assert.Equal(t, "แพ้ยา", a.Note)

	// คิวที่ไม่มีพนักงาน ต้องได้ [] ไม่ใช่ null (หน้าเว็บ map ได้เลย)
	assert.NotNil(t, got.Appointments[1].Staff)
	assert.Empty(t, got.Appointments[1].Staff)
	assert.Equal(t, "cancelled", got.Appointments[1].Status)
}

// ไม่มีคิว = [] ไม่ใช่ null
func TestListByDay_EmptyDay(t *testing.T) {
	got, err := newService(&fakeStore{}, someMoment).ListByDay(context.Background(), admin, ListAppointmentsQuery{Date: "2026-12-24"})
	require.NoError(t, err)
	assert.NotNil(t, got.Appointments)
	assert.Empty(t, got.Appointments)
}

// ---------- POST /api/appointments ----------

const (
	roomID     = "33333333-3333-3333-3333-333333333333"
	customerID = "44444444-4444-4444-4444-444444444444"
	staffA     = "55555555-5555-5555-5555-555555555555"
	staffB     = "66666666-6666-6666-6666-666666666666"
)

// someMoment = 2026-12-23 17:00 ไทย · คิวตัวอย่างอยู่วันถัดไป
func validCreate() CreateAppointmentRequest {
	return CreateAppointmentRequest{
		CustomerID: customerID, RoomID: roomID,
		StartAt: "2026-12-24T10:00:00+07:00", EndAt: "2026-12-24T11:30:00+07:00",
		StaffIDs: []string{staffA, staffB}, Note: "  แพ้น้ำหอม  ",
	}
}

func TestCreate_PassesCleanValuesAndBranchFromUser(t *testing.T) {
	store := &fakeStore{}
	got, err := newService(store, someMoment).Create(context.Background(), branchUser, validCreate())
	require.NoError(t, err)

	require.NotNil(t, store.created)
	in := *store.created
	assert.Equal(t, ownBranchID, in.BranchID)
	assert.Equal(t, roomID, in.RoomID)
	assert.Equal(t, customerID, in.CustomerID)
	assert.True(t, in.StartAt.Equal(time.Date(2026, 12, 24, 3, 0, 0, 0, time.UTC)))
	assert.True(t, in.EndAt.Equal(time.Date(2026, 12, 24, 4, 30, 0, 0, time.UTC)))
	assert.Equal(t, []string{staffA, staffB}, in.StaffIDs)
	assert.Equal(t, "แพ้น้ำหอม", in.Note)

	assert.Equal(t, "new-id", got.ID)
	assert.Equal(t, "booked", got.Status)
	assert.Equal(t, "2026-12-24T10:00:00+07:00", got.StartAt.Format(time.RFC3339))
}

// เวลา UTC (Z) ก็รับ · ไม่ส่งพนักงาน / หมายเหตุ ก็ได้
func TestCreate_OptionalFieldsAndUTC(t *testing.T) {
	store := &fakeStore{}
	req := validCreate()
	req.StartAt, req.EndAt, req.StaffIDs, req.Note = "2026-12-24T03:00:00Z", "2026-12-24T04:00:00Z", nil, ""
	_, err := newService(store, someMoment).Create(context.Background(), branchUser, req)
	require.NoError(t, err)
	assert.Empty(t, store.created.StaffIDs)
	assert.Equal(t, "", store.created.Note)
}

func TestCreate_BranchOnly(t *testing.T) {
	for name, user := range map[string]*currentuser.CurrentUser{
		"admin":             admin,
		"ไม่ผูกสาขา":        {ID: "x", Role: "branch"},
		"branch_id ว่าง":    {ID: "y", Role: "branch", BranchID: ptr("")},
		"ไม่มีผู้ใช้ (nil)": nil,
	} {
		t.Run(name, func(t *testing.T) {
			store := &fakeStore{}
			_, err := newService(store, someMoment).Create(context.Background(), user, validCreate())
			requireAppError(t, err, _package.CodeForbidden, "Only branch accounts")
			assert.Nil(t, store.created, "ต้องไม่ถึง repository")
		})
	}
}

func TestCreate_Invalid(t *testing.T) {
	long := make([]rune, maxNoteChars+1)
	for i := range long {
		long[i] = 'ก'
	}
	tooMany := make([]string, maxStaff+1)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("00000000-0000-0000-0000-%012d", i)
	}
	cases := []struct {
		name   string
		edit   func(r *CreateAppointmentRequest)
		detail string
	}{
		{"ไม่มีลูกค้า", func(r *CreateAppointmentRequest) { r.CustomerID = " " }, "customer_id is required"},
		{"ลูกค้าไม่ใช่ UUID", func(r *CreateAppointmentRequest) { r.CustomerID = "abc" }, "customer_id must be a valid UUID"},
		{"ไม่มีห้อง", func(r *CreateAppointmentRequest) { r.RoomID = "" }, "room_id is required"},
		{"ห้องไม่ใช่ UUID", func(r *CreateAppointmentRequest) { r.RoomID = "room-1" }, "room_id must be a valid UUID"},
		{"ไม่มีเวลาเริ่ม", func(r *CreateAppointmentRequest) { r.StartAt = "" }, "start_at is required"},
		{"ไม่มีเวลาจบ", func(r *CreateAppointmentRequest) { r.EndAt = "" }, "end_at is required"},
		{"เวลาไม่มีโซน", func(r *CreateAppointmentRequest) { r.StartAt = "2026-12-24T10:00:00" }, "start_at must be an RFC 3339 time"},
		{"เวลาผิดรูปแบบ", func(r *CreateAppointmentRequest) { r.EndAt = "24/12/2026 11:00" }, "end_at must be an RFC 3339 time"},
		{"จบเท่ากับเริ่ม", func(r *CreateAppointmentRequest) { r.EndAt = r.StartAt }, "end_at must be after start_at"},
		{"จบก่อนเริ่ม", func(r *CreateAppointmentRequest) { r.EndAt = "2026-12-24T09:00:00+07:00" }, "end_at must be after start_at"},
		{"ยาวเกิน 12 ชม.", func(r *CreateAppointmentRequest) { r.EndAt = "2026-12-24T22:01:00+07:00" }, "at most 12 hours"},
		{"จบไปแล้ว", func(r *CreateAppointmentRequest) {
			r.StartAt, r.EndAt = "2026-12-23T15:00:00+07:00", "2026-12-23T17:00:00+07:00"
		}, "end_at must be in the future"},
		{"พนักงานไม่ใช่ UUID", func(r *CreateAppointmentRequest) { r.StaffIDs = []string{staffA, "x"} }, "staff_ids[1] must be a valid UUID"},
		{"พนักงานซ้ำ (ตัวพิมพ์ต่างกัน)", func(r *CreateAppointmentRequest) {
			r.StaffIDs = []string{"aaaaaaaa-5555-5555-5555-555555555555", "AAAAAAAA-5555-5555-5555-555555555555"}
		}, "staff_ids[1] is a duplicate"},
		{"พนักงานเกิน", func(r *CreateAppointmentRequest) { r.StaffIDs = tooMany }, "at most 10 employees"},
		{"หมายเหตุยาวเกิน", func(r *CreateAppointmentRequest) { r.Note = string(long) }, "note must be at most 500 characters"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{}
			req := validCreate()
			tc.edit(&req)
			_, err := newService(store, someMoment).Create(context.Background(), branchUser, req)
			requireAppError(t, err, _package.CodeValidation, tc.detail)
			assert.Nil(t, store.created, "ต้องไม่ถึง repository")
		})
	}
}

// เริ่มไปแล้วแต่ยังไม่จบ (walk-in) จองได้ · หมายเหตุ 500 ตัวอักษรพอดีได้
func TestCreate_Boundaries(t *testing.T) {
	store := &fakeStore{}
	req := validCreate()
	req.StartAt, req.EndAt = "2026-12-23T16:30:00+07:00", "2026-12-23T17:30:00+07:00" // now = 17:00 ไทย
	note := make([]rune, maxNoteChars)
	for i := range note {
		note[i] = 'ก'
	}
	req.Note = string(note)
	_, err := newService(store, someMoment).Create(context.Background(), branchUser, req)
	require.NoError(t, err)

	req = validCreate()
	req.EndAt = "2026-12-24T22:00:00+07:00" // 12 ชม. พอดี
	_, err = newService(&fakeStore{}, someMoment).Create(context.Background(), branchUser, req)
	require.NoError(t, err)
}

// error จาก repository (เช่น ห้องเวลาทับ 409) ส่งต่อไปตรง ๆ
func TestCreate_PassesRepositoryError(t *testing.T) {
	store := &fakeStore{createErr: roomTaken()}
	_, err := newService(store, someMoment).Create(context.Background(), branchUser, validCreate())
	requireAppError(t, err, _package.CodeConflict, "room is already booked for this time")
}
