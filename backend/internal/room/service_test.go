package room

import (
	"context"
	"errors"
	"strings"
	"testing"

	"backend/internal/branch"
	"backend/internal/currentuser"
	"backend/internal/models"
	_package "backend/package"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------- ของปลอม (ไม่แตะ DB) ----------

const (
	openBranchID   = "aaaaaaaa-0000-0000-0000-000000000001"
	openBranch2ID  = "aaaaaaaa-0000-0000-0000-000000000002"
	closedBranchID = "aaaaaaaa-0000-0000-0000-000000000003"
	room1ID        = "bbbbbbbb-0000-0000-0000-000000000001"
	room2ID        = "bbbbbbbb-0000-0000-0000-000000000002"
	missingID      = "ffffffff-ffff-ffff-ffff-ffffffffffff"
)

// fakeStore = ตาราง rooms ใน memory
// upcoming = จำนวนคิวที่ยังไม่จบของแต่ละห้อง (ปิดห้องที่มีคิวไม่ได้) · updates = UpdateRoom ถูกเรียกกี่ครั้ง
type fakeStore struct {
	Repository
	rows     map[string]models.Room
	upcoming map[string]int64
	created  int
	updates  int
	lastList ListFilter
}

func newFakeStore(rows ...models.Room) *fakeStore {
	s := &fakeStore{rows: map[string]models.Room{}, upcoming: map[string]int64{}}
	for _, r := range rows {
		s.rows[r.ID] = r
	}
	return s
}

func (s *fakeStore) FindRoomById(_ context.Context, id string) (*models.Room, error) {
	r, ok := s.rows[id]
	if !ok {
		return nil, nil
	}
	return &r, nil
}

func (s *fakeStore) ListRooms(_ context.Context, f ListFilter) ([]models.Room, error) {
	s.lastList = f
	return []models.Room{}, nil
}

func (s *fakeStore) CreateRoom(_ context.Context, r *models.Room) error {
	s.created++
	r.ID = "new-room"
	s.rows[r.ID] = *r
	return nil
}

func (s *fakeStore) UpdateRoom(_ context.Context, id string, fields map[string]any) (int64, error) {
	s.updates++
	if active, ok := fields["is_active"].(bool); ok && !active && s.upcoming[id] > 0 {
		return s.upcoming[id], nil // repository ตัวจริงไม่แก้อะไรเลยเมื่อยังมีคิว
	}
	r := s.rows[id]
	if v, ok := fields["room_name"]; ok {
		r.RoomName = v.(string)
	}
	if v, ok := fields["is_active"]; ok {
		r.IsActive = v.(bool)
	}
	s.rows[id] = r
	return 0, nil
}

func (s *fakeStore) ExistsName(_ context.Context, branchId, name, excludeId string) (bool, error) {
	for _, r := range s.rows {
		if r.ID != excludeId && r.BranchID == branchId && strings.EqualFold(r.RoomName, name) {
			return true, nil
		}
	}
	return false, nil
}

type fakeBranches struct{ branch.Repository }

func (fakeBranches) FindBranchById(_ context.Context, id string) (*models.Branch, error) {
	switch id {
	case openBranchID:
		return &models.Branch{ID: id, Code: "S1", Name: "สาขา 1", IsActive: true}, nil
	case openBranch2ID:
		return &models.Branch{ID: id, Code: "S2", Name: "สาขา 2", IsActive: true}, nil
	case closedBranchID:
		return &models.Branch{ID: id, Code: "S9", Name: "สาขาที่ปิด", IsActive: false}, nil
	}
	return nil, nil
}

// newService ห้อง 1 อยู่สาขา 1 (เปิดใช้) · ห้อง 2 อยู่สาขา 1 (ปิดใช้แล้ว)
func newService() (Service, *fakeStore) {
	store := newFakeStore(
		models.Room{ID: room1ID, BranchID: openBranchID, RoomName: "ห้อง 1", IsActive: true,
			Branch: &models.Branch{ID: openBranchID, Code: "S1", Name: "สาขา 1", IsActive: true}},
		models.Room{ID: room2ID, BranchID: openBranchID, RoomName: "ห้อง 2", IsActive: false},
	)
	return NewService(store, fakeBranches{}), store
}

func ptr[T any](v T) *T { return &v }

// requireAppError error ต้องเป็น AppError รหัสนี้ และ Detail มีข้อความนี้
func requireAppError(t *testing.T, err error, code, detail string) {
	t.Helper()
	var appErr *_package.AppError
	require.True(t, errors.As(err, &appErr), "ต้องเป็น AppError: %v", err)
	assert.Equal(t, code, appErr.Code)
	assert.Contains(t, appErr.Detail, detail)
}

// ---------- ListRooms ----------

// บัญชีสาขาเห็นแค่ห้องที่เปิดใช้ของสาขาตัวเอง ไม่ว่าจะส่ง query อะไรมา
func TestListRooms_BranchAccountForcedToOwnActive(t *testing.T) {
	svc, store := newService()
	own := openBranchID
	user := &currentuser.CurrentUser{ID: "u1", Role: "branch", BranchID: &own}

	_, err := svc.ListRooms(context.Background(), user, ListRoomsQuery{BranchID: openBranch2ID, Active: "all"})
	require.NoError(t, err)

	assert.Equal(t, openBranchID, store.lastList.BranchID)
	require.NotNil(t, store.lastList.Active)
	assert.True(t, *store.lastList.Active)
}

func TestListRooms_BranchAccountWithoutBranchForbidden(t *testing.T) {
	svc, _ := newService()
	_, err := svc.ListRooms(context.Background(), &currentuser.CurrentUser{ID: "u1", Role: "branch"}, ListRoomsQuery{})
	requireAppError(t, err, _package.CodeForbidden, "not linked to a branch")
}

func TestListRooms_AdminFilters(t *testing.T) {
	admin := &currentuser.CurrentUser{ID: "a1", Role: "admin"}
	cases := []struct {
		active     string
		wantActive *bool
	}{
		{"", ptr(true)},
		{"true", ptr(true)},
		{"false", ptr(false)},
		{"ALL", nil},
	}
	for _, c := range cases {
		t.Run("active="+c.active, func(t *testing.T) {
			svc, store := newService()
			_, err := svc.ListRooms(context.Background(), admin, ListRoomsQuery{BranchID: " " + openBranch2ID + " ", Active: c.active})
			require.NoError(t, err)
			assert.Equal(t, openBranch2ID, store.lastList.BranchID)
			assert.Equal(t, c.wantActive, store.lastList.Active)
		})
	}
}

func TestListRooms_AdminInvalidQuery(t *testing.T) {
	admin := &currentuser.CurrentUser{ID: "a1", Role: "admin"}
	svc, _ := newService()

	_, err := svc.ListRooms(context.Background(), admin, ListRoomsQuery{BranchID: "S1"})
	requireAppError(t, err, _package.CodeValidation, "branch_id must be a valid UUID")

	_, err = svc.ListRooms(context.Background(), admin, ListRoomsQuery{Active: "yes"})
	requireAppError(t, err, _package.CodeValidation, "active must be one of")
}

// ---------- CreateRoom ----------

func TestCreateRoom_TrimsNameAndStartsActive(t *testing.T) {
	svc, store := newService()

	got, err := svc.CreateRoom(context.Background(), CreateRoomRequest{BranchID: openBranchID, RoomName: "  ห้อง VIP  "})
	require.NoError(t, err)

	assert.Equal(t, "ห้อง VIP", got.RoomName)
	assert.True(t, got.IsActive)
	assert.Equal(t, openBranchID, got.BranchID)
	require.NotNil(t, got.Branch)
	assert.Equal(t, "S1", got.Branch.Code)
	assert.Equal(t, 1, store.created)
}

// ชื่อยาว 50 ตัวอักษรไทย (150 byte) ต้องผ่าน · 51 ตัวไม่ผ่าน
func TestCreateRoom_NameLengthCountsCharacters(t *testing.T) {
	svc, _ := newService()

	_, err := svc.CreateRoom(context.Background(), CreateRoomRequest{BranchID: openBranchID, RoomName: strings.Repeat("ก", 50)})
	require.NoError(t, err)

	_, err = svc.CreateRoom(context.Background(), CreateRoomRequest{BranchID: openBranchID, RoomName: strings.Repeat("ข", 51)})
	requireAppError(t, err, _package.CodeValidation, "at most 50 characters")
}

func TestCreateRoom_Invalid(t *testing.T) {
	cases := []struct {
		name   string
		req    CreateRoomRequest
		detail string
	}{
		{"name empty", CreateRoomRequest{BranchID: openBranchID, RoomName: "   "}, "room_name is required"},
		{"branch empty", CreateRoomRequest{RoomName: "ห้อง 9"}, "branch_id is required"},
		{"branch not uuid", CreateRoomRequest{BranchID: "S1", RoomName: "ห้อง 9"}, "branch_id must be a valid UUID"},
		{"branch missing", CreateRoomRequest{BranchID: missingID, RoomName: "ห้อง 9"}, "branch not found"},
		{"branch closed", CreateRoomRequest{BranchID: closedBranchID, RoomName: "ห้อง 9"}, "branch is not active"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc, store := newService()
			_, err := svc.CreateRoom(context.Background(), c.req)
			requireAppError(t, err, _package.CodeValidation, c.detail)
			assert.Zero(t, store.created)
		})
	}
}

// ชื่อซ้ำในสาขาเดียวกัน (ไม่สนตัวพิมพ์ และนับห้องที่ปิดแล้ว) = 409 · คนละสาขาได้
func TestCreateRoom_DuplicateName(t *testing.T) {
	svc, store := newService()
	store.rows["eng"] = models.Room{ID: "eng", BranchID: openBranchID, RoomName: "Room A", IsActive: true}

	for _, name := range []string{"ห้อง 1", "room a", "ห้อง 2"} { // ห้อง 2 ปิดใช้อยู่ก็ยังนับ
		_, err := svc.CreateRoom(context.Background(), CreateRoomRequest{BranchID: openBranchID, RoomName: name})
		requireAppError(t, err, _package.CodeConflict, "already exists")
	}
	assert.Zero(t, store.created)

	_, err := svc.CreateRoom(context.Background(), CreateRoomRequest{BranchID: openBranch2ID, RoomName: "ห้อง 1"})
	require.NoError(t, err)
}

// ---------- UpdateRoom ----------

func TestUpdateRoom_Invalid(t *testing.T) {
	cases := []struct {
		name   string
		id     string
		req    UpdateRoomRequest
		code   string
		detail string
	}{
		{"id not uuid", "room-1", UpdateRoomRequest{RoomName: ptr("x")}, _package.CodeValidation, "id must be a valid UUID"},
		{"no fields", room1ID, UpdateRoomRequest{}, _package.CodeValidation, "at least one of"},
		{"not found", missingID, UpdateRoomRequest{RoomName: ptr("x")}, _package.CodeNotFound, missingID},
		{"name empty", room1ID, UpdateRoomRequest{RoomName: ptr(" ")}, _package.CodeValidation, "room_name is required"},
		{"name taken", room1ID, UpdateRoomRequest{RoomName: ptr("ห้อง 2")}, _package.CodeConflict, "already exists"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc, store := newService()
			_, err := svc.UpdateRoom(context.Background(), c.id, c.req)
			requireAppError(t, err, c.code, c.detail)
			assert.Zero(t, store.updates)
		})
	}
}

func TestUpdateRoom_Rename(t *testing.T) {
	svc, store := newService()

	got, err := svc.UpdateRoom(context.Background(), room1ID, UpdateRoomRequest{RoomName: ptr(" ห้องนวด ")})
	require.NoError(t, err)

	assert.Equal(t, "ห้องนวด", got.RoomName)
	assert.Equal(t, "ห้องนวด", store.rows[room1ID].RoomName)
	require.NotNil(t, got.Branch, "response ต้องมีสาขาเหมือนตอน list")
}

// เปลี่ยนแค่ตัวพิมพ์ของชื่อตัวเองได้ (ไม่นับตัวเองว่าซ้ำ)
func TestUpdateRoom_ChangeCaseOfOwnName(t *testing.T) {
	svc, store := newService()
	store.rows[room1ID] = models.Room{ID: room1ID, BranchID: openBranchID, RoomName: "room a", IsActive: true}

	got, err := svc.UpdateRoom(context.Background(), room1ID, UpdateRoomRequest{RoomName: ptr("Room A")})
	require.NoError(t, err)
	assert.Equal(t, "Room A", got.RoomName)
}

// ส่งค่าเดิมมา (ฟอร์มส่งทุกช่อง) = ไม่แตะฐานข้อมูล
func TestUpdateRoom_SameValuesNoWrite(t *testing.T) {
	svc, store := newService()

	got, err := svc.UpdateRoom(context.Background(), room1ID, UpdateRoomRequest{RoomName: ptr("ห้อง 1"), IsActive: ptr(true)})
	require.NoError(t, err)
	assert.Equal(t, "ห้อง 1", got.RoomName)
	assert.Zero(t, store.updates)
}

func TestUpdateRoom_CloseAndReopen(t *testing.T) {
	svc, store := newService()

	got, err := svc.UpdateRoom(context.Background(), room1ID, UpdateRoomRequest{IsActive: ptr(false)})
	require.NoError(t, err)
	assert.False(t, got.IsActive)
	assert.False(t, store.rows[room1ID].IsActive)

	got, err = svc.UpdateRoom(context.Background(), room1ID, UpdateRoomRequest{IsActive: ptr(true)})
	require.NoError(t, err)
	assert.True(t, got.IsActive)
}

// ปิดห้องที่ยังมีคิวไม่ได้ และชื่อที่ส่งมาพร้อมกันก็ต้องไม่ถูกแก้
func TestUpdateRoom_CloseBlockedByUpcoming(t *testing.T) {
	svc, store := newService()
	store.upcoming[room1ID] = 2

	_, err := svc.UpdateRoom(context.Background(), room1ID, UpdateRoomRequest{RoomName: ptr("ห้องใหม่"), IsActive: ptr(false)})
	requireAppError(t, err, _package.CodeConflict, "room has 2 upcoming appointments")

	assert.True(t, store.rows[room1ID].IsActive)
	assert.Equal(t, "ห้อง 1", store.rows[room1ID].RoomName)
}
