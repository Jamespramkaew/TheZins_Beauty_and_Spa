//go:build integration

package integration

import (
	"errors"
	"testing"
	"time"

	"backend/database"
	"backend/internal/branch"
	"backend/internal/currentuser"
	"backend/internal/models"
	"backend/internal/room"
	_package "backend/package"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func roomService(tx *gorm.DB) room.Service {
	return room.NewService(room.NewRepository(tx), branch.NewRepository(tx))
}

func mkRoom(t *testing.T, tx *gorm.DB, branchID, name string) models.Room {
	t.Helper()
	r := models.Room{BranchID: branchID, RoomName: name, IsActive: true}
	require.NoError(t, tx.Create(&r).Error)
	return r
}

// mkAppointment คิว 1 คิวของลูกค้าใหม่ · start/end นับจากตอนนี้
func mkAppointment(t *testing.T, tx *gorm.DB, roomID string, start, end time.Duration, status string) models.Appointment {
	t.Helper()
	now := time.Now()
	a := models.Appointment{
		RoomID: roomID, CustomerID: mkCustomer(t, tx).ID,
		StartAt: now.Add(start), EndAt: now.Add(end), Status: status,
	}
	require.NoError(t, tx.Create(&a).Error)
	return a
}

func roomNames(list []room.RoomResponse) []string {
	names := make([]string, 0, len(list))
	for _, r := range list {
		names = append(names, r.RoomName)
	}
	return names
}

func requireRoomError(t *testing.T, err error, code, detail string) {
	t.Helper()
	var appErr *_package.AppError
	require.True(t, errors.As(err, &appErr), "ต้องเป็น AppError: %v", err)
	assert.Equal(t, code, appErr.Code)
	assert.Contains(t, appErr.Detail, detail)
}

var roomAdmin = &currentuser.CurrentUser{ID: "itest-admin", Username: "itest-admin", Role: "admin"}

func TestRoomCreate_SavesRow(t *testing.T) {
	tx := newTx(t)
	b := mkBranch(t, tx)

	got, err := roomService(tx).CreateRoom(ctx, room.CreateRoomRequest{BranchID: b.ID, RoomName: " ห้อง VIP "})
	require.NoError(t, err)

	var row models.Room
	require.NoError(t, tx.First(&row, "id = ?", got.ID).Error)
	assert.Equal(t, "ห้อง VIP", row.RoomName)
	assert.Equal(t, b.ID, row.BranchID)
	assert.True(t, row.IsActive)
}

// admin เห็นทุกสถานะเมื่อขอ · บัญชีสาขาเห็นแค่ห้องที่เปิดของตัวเอง แม้จะขอสาขาอื่น
func TestRoomList_ScopeAndOrder(t *testing.T) {
	tx := newTx(t)
	svc := roomService(tx)
	own, other := mkBranch(t, tx), mkBranch(t, tx)
	mkRoom(t, tx, own.ID, "ห้อง 2")
	mkRoom(t, tx, own.ID, "ห้อง 1")
	closed := mkRoom(t, tx, own.ID, "ห้อง 3")
	require.NoError(t, tx.Model(&closed).Update("is_active", false).Error)
	mkRoom(t, tx, other.ID, "ห้องสาขาอื่น")

	list, err := svc.ListRooms(ctx, roomAdmin, room.ListRoomsQuery{BranchID: own.ID, Active: "all"})
	require.NoError(t, err)
	assert.Equal(t, []string{"ห้อง 1", "ห้อง 2", "ห้อง 3"}, roomNames(list))
	require.NotNil(t, list[0].Branch)
	assert.Equal(t, own.Code, list[0].Branch.Code)

	list, err = svc.ListRooms(ctx, roomAdmin, room.ListRoomsQuery{BranchID: own.ID, Active: "false"})
	require.NoError(t, err)
	assert.Equal(t, []string{"ห้อง 3"}, roomNames(list))

	branchUser := &currentuser.CurrentUser{ID: "itest-branch", Role: "branch", BranchID: &own.ID}
	list, err = svc.ListRooms(ctx, branchUser, room.ListRoomsQuery{BranchID: other.ID, Active: "all"})
	require.NoError(t, err)
	assert.Equal(t, []string{"ห้อง 1", "ห้อง 2"}, roomNames(list))
}

// ชื่อซ้ำในสาขาเดียวกัน ไม่สนตัวพิมพ์ และนับห้องที่ปิดแล้วด้วย · คนละสาขาใช้ชื่อเดียวกันได้
func TestRoom_DuplicateNameInDB(t *testing.T) {
	tx := newTx(t)
	svc := roomService(tx)
	b, other := mkBranch(t, tx), mkBranch(t, tx)
	roomA := mkRoom(t, tx, b.ID, "Room A")
	roomB := mkRoom(t, tx, b.ID, "Room B")

	_, err := svc.CreateRoom(ctx, room.CreateRoomRequest{BranchID: b.ID, RoomName: "room a"})
	requireRoomError(t, err, _package.CodeConflict, "already exists")

	require.NoError(t, tx.Model(&roomA).Update("is_active", false).Error)
	_, err = svc.CreateRoom(ctx, room.CreateRoomRequest{BranchID: b.ID, RoomName: "ROOM A"})
	requireRoomError(t, err, _package.CodeConflict, "already exists")

	name := "room a"
	_, err = svc.UpdateRoom(ctx, roomB.ID, room.UpdateRoomRequest{RoomName: &name})
	requireRoomError(t, err, _package.CodeConflict, "already exists")

	_, err = svc.CreateRoom(ctx, room.CreateRoomRequest{BranchID: other.ID, RoomName: "Room A"})
	require.NoError(t, err)
}

// ปิดห้องได้เมื่อไม่มีคิว booked ที่ยังไม่จบ · คิวที่จบแล้ว ยกเลิก หรือไม่มา ไม่กัน
func TestRoomClose_UpcomingBookings(t *testing.T) {
	off := false
	cases := []struct {
		name       string
		start, end time.Duration
		status     string
		blocked    bool
	}{
		{"booked later today", 2 * time.Hour, 3 * time.Hour, "booked", true},
		{"booked happening now", -30 * time.Minute, 30 * time.Minute, "booked", true},
		{"booked already ended", -3 * time.Hour, -2 * time.Hour, "booked", false},
		{"cancelled later", 2 * time.Hour, 3 * time.Hour, "cancelled", false},
		{"no-show earlier", -3 * time.Hour, -2 * time.Hour, "no-show", false},
		{"done earlier", -3 * time.Hour, -2 * time.Hour, "done", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tx := newTx(t)
			b := mkBranch(t, tx)
			r := mkRoom(t, tx, b.ID, "ห้อง 1")
			mkAppointment(t, tx, r.ID, c.start, c.end, c.status)

			_, err := roomService(tx).UpdateRoom(ctx, r.ID, room.UpdateRoomRequest{IsActive: &off})

			var row models.Room
			require.NoError(t, tx.First(&row, "id = ?", r.ID).Error)
			if c.blocked {
				requireRoomError(t, err, _package.CodeConflict, "room has 1 upcoming appointments")
				assert.True(t, row.IsActive, "ยังมีคิวอยู่ ห้องต้องยังเปิด")
			} else {
				require.NoError(t, err)
				assert.False(t, row.IsActive)
			}
		})
	}
}

// ยกเลิกคิวที่ค้างแล้วปิดห้องได้ · เปิดกลับได้ · ชื่อที่ส่งมาพร้อมการปิดที่ไม่ผ่านต้องไม่ถูกแก้
func TestRoomClose_AfterCancellingThenReopen(t *testing.T) {
	tx := newTx(t)
	svc := roomService(tx)
	b := mkBranch(t, tx)
	r := mkRoom(t, tx, b.ID, "ห้อง 1")
	a := mkAppointment(t, tx, r.ID, time.Hour, 2*time.Hour, "booked")
	mkAppointment(t, tx, r.ID, 3*time.Hour, 4*time.Hour, "booked")

	off, on, rename := false, true, "ห้องใหม่"
	_, err := svc.UpdateRoom(ctx, r.ID, room.UpdateRoomRequest{RoomName: &rename, IsActive: &off})
	requireRoomError(t, err, _package.CodeConflict, "room has 2 upcoming appointments")
	var row models.Room
	require.NoError(t, tx.First(&row, "id = ?", r.ID).Error)
	assert.Equal(t, "ห้อง 1", row.RoomName)
	assert.True(t, row.IsActive)

	require.NoError(t, tx.Model(&models.Appointment{}).Where("room_id = ?", r.ID).Update("status", "cancelled").Error)
	got, err := svc.UpdateRoom(ctx, r.ID, room.UpdateRoomRequest{IsActive: &off})
	require.NoError(t, err)
	assert.False(t, got.IsActive)

	got, err = svc.UpdateRoom(ctx, r.ID, room.UpdateRoomRequest{IsActive: &on})
	require.NoError(t, err)
	assert.True(t, got.IsActive)

	var kept models.Appointment
	require.NoError(t, tx.First(&kept, "id = ?", a.ID).Error, "ปิดห้องต้องไม่ลบคิวเก่า")
}

// seed ห้องรันซ้ำได้: รอบสองไม่เพิ่มห้องซ้ำ · S1, S2 มี 3 ห้อง S3 มี 2 ห้อง
func TestSeedRooms_RunTwiceNoDuplicates(t *testing.T) {
	tx := newTx(t)
	require.NoError(t, database.SeedBranches(tx))
	require.NoError(t, database.SeedRooms(tx))
	require.NoError(t, database.SeedRooms(tx))

	var rows []struct {
		Code  string
		Count int
	}
	require.NoError(t, tx.Raw(`
		SELECT b.code, count(*) AS count FROM rooms r JOIN branches b ON b.id = r.branch_id
		WHERE b.code IN ('S1', 'S2', 'S3') AND r.room_name IN ('ห้อง 1', 'ห้อง 2', 'ห้อง 3')
		GROUP BY b.code ORDER BY b.code`).Scan(&rows).Error)

	got := map[string]int{}
	for _, r := range rows {
		got[r.Code] = r.Count
	}
	assert.Equal(t, map[string]int{"S1": 3, "S2": 3, "S3": 2}, got)
}
