package appointment

import (
	"context"
	"errors"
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
	rows     []models.Appointment
	staff    map[string][]models.Employee
	gotRange ListFilter
	gotIDs   []string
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
