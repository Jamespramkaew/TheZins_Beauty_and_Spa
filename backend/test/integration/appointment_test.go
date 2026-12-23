//go:build integration

package integration

import (
	"testing"
	"time"

	"backend/database"
	"backend/internal/appointment"
	"backend/internal/currentuser"
	"backend/internal/models"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// วันที่ไกลออกไป กันชนกับข้อมูลอื่นในฐานข้อมูลทดสอบ
const apptDay = "2031-03-15"

func appointmentService(tx *gorm.DB) appointment.Service {
	return appointment.NewService(appointment.NewRepository(tx))
}

// thai เวลาไทยของวัน apptDay บวก offset (ติดลบ = วันก่อนหน้า)
func thai(t *testing.T, offset time.Duration) time.Time {
	t.Helper()
	day, err := time.ParseInLocation("2006-01-02", apptDay, bangkokTZ)
	require.NoError(t, err)
	return day.Add(offset)
}

// mkAppointmentAt คิวเวลาที่ระบุ ของลูกค้าใหม่ พร้อมพนักงาน (ถ้ามี)
func mkAppointmentAt(t *testing.T, tx *gorm.DB, roomID string, start, end time.Time, status string, staff ...models.Employee) models.Appointment {
	t.Helper()
	a := models.Appointment{RoomID: roomID, CustomerID: mkCustomer(t, tx).ID, StartAt: start, EndAt: end, Status: status}
	require.NoError(t, tx.Create(&a).Error)
	for _, e := range staff {
		require.NoError(t, tx.Create(&models.AppointmentStaff{AppointmentID: a.ID, EmployeeID: e.ID}).Error)
	}
	return a
}

func apptIDs(list []appointment.AppointmentResponse) []string {
	ids := make([]string, 0, len(list))
	for _, a := range list {
		ids = append(ids, a.ID)
	}
	return ids
}

// วันนับตามเวลาไทย: คิว 00:30 ไทย (= 17:30 UTC ของวันก่อน) ต้องอยู่วันนั้น
// คิวคร่อมเที่ยงคืนขึ้นทั้งสองวัน · คิวที่จบพอดีเที่ยงคืนไม่ขึ้นวันถัดไป
func TestAppointmentList_ThaiDayBoundaries(t *testing.T) {
	tx := newTx(t)
	b := mkBranch(t, tx)
	r1, r2 := mkRoom(t, tx, b.ID, "ห้อง 1"), mkRoom(t, tx, b.ID, "ห้อง 2")
	user := &currentuser.CurrentUser{ID: "itest-branch", Role: "branch", BranchID: &b.ID}

	earlyMorning := mkAppointmentAt(t, tx, r1.ID, thai(t, 30*time.Minute), thai(t, 90*time.Minute), "booked")
	crossMidnight := mkAppointmentAt(t, tx, r2.ID, thai(t, -30*time.Minute), thai(t, 30*time.Minute), "booked")
	endsAtMidnight := mkAppointmentAt(t, tx, r1.ID, thai(t, -time.Hour), thai(t, 0), "booked")
	lastOfDay := mkAppointmentAt(t, tx, r1.ID, thai(t, 23*time.Hour), thai(t, 24*time.Hour), "booked")
	nextDay := mkAppointmentAt(t, tx, r2.ID, thai(t, 24*time.Hour), thai(t, 25*time.Hour), "booked")

	svc := appointmentService(tx)
	got, err := svc.ListByDay(ctx, user, appointment.ListAppointmentsQuery{Date: apptDay})
	require.NoError(t, err)
	assert.Equal(t, apptDay, got.Date)
	assert.Equal(t, []string{crossMidnight.ID, earlyMorning.ID, lastOfDay.ID}, apptIDs(got.Appointments))
	assert.Equal(t, "2031-03-15T00:30:00+07:00", got.Appointments[1].StartAt.Format(time.RFC3339))

	prev, err := svc.ListByDay(ctx, user, appointment.ListAppointmentsQuery{Date: "2031-03-14"})
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{endsAtMidnight.ID, crossMidnight.ID}, apptIDs(prev.Appointments))

	next, err := svc.ListByDay(ctx, user, appointment.ListAppointmentsQuery{Date: "2031-03-16"})
	require.NoError(t, err)
	assert.Equal(t, []string{nextDay.ID}, apptIDs(next.Appointments))
}

// บัญชีสาขาเห็นแค่สาขาตัวเอง แม้ส่ง branch_id สาขาอื่น · admin เห็นทุกสาขา หรือเลือกสาขาได้
func TestAppointmentList_BranchScope(t *testing.T) {
	tx := newTx(t)
	own, other := mkBranch(t, tx), mkBranch(t, tx)
	ownRoom, otherRoom := mkRoom(t, tx, own.ID, "ห้อง 1"), mkRoom(t, tx, other.ID, "ห้อง 1")
	mine := mkAppointmentAt(t, tx, ownRoom.ID, thai(t, 10*time.Hour), thai(t, 11*time.Hour), "booked")
	theirs := mkAppointmentAt(t, tx, otherRoom.ID, thai(t, 10*time.Hour), thai(t, 11*time.Hour), "booked")
	svc := appointmentService(tx)

	user := &currentuser.CurrentUser{ID: "itest-branch", Role: "branch", BranchID: &own.ID}
	got, err := svc.ListByDay(ctx, user, appointment.ListAppointmentsQuery{Date: apptDay, BranchID: other.ID})
	require.NoError(t, err)
	assert.Equal(t, []string{mine.ID}, apptIDs(got.Appointments))

	got, err = svc.ListByDay(ctx, roomAdmin, appointment.ListAppointmentsQuery{Date: apptDay})
	require.NoError(t, err)
	assert.Subset(t, apptIDs(got.Appointments), []string{mine.ID, theirs.ID})

	got, err = svc.ListByDay(ctx, roomAdmin, appointment.ListAppointmentsQuery{Date: apptDay, BranchID: other.ID})
	require.NoError(t, err)
	assert.Equal(t, []string{theirs.ID}, apptIDs(got.Appointments))
	assert.Equal(t, other.Code, got.Appointments[0].Room.Branch.Code)
}

// คืนทุกสถานะ · เวลาเท่ากันเรียงตามชื่อห้อง ("ห้อง A" ก่อน "ห้อง B") · พนักงานเรียงตามชื่อ รวมคนที่ลาออกแล้ว
// ห้องที่ปิดใช้ไปแล้วยังเห็นคิวเก่า
func TestAppointmentList_StatusesStaffAndOrder(t *testing.T) {
	tx := newTx(t)
	b := mkBranch(t, tx)
	roomB, roomA := mkRoom(t, tx, b.ID, "ห้อง B"), mkRoom(t, tx, b.ID, "ห้อง A")
	require.NoError(t, tx.Model(&roomB).Update("is_active", false).Error)

	zed := models.Employee{Name: "zz-" + tag(), Role: "TP", BranchID: b.ID, IsActive: true}
	ann := models.Employee{Name: "aa-" + tag(), Role: "consult", BranchID: b.ID, IsActive: true}
	require.NoError(t, tx.Create(&zed).Error)
	require.NoError(t, tx.Create(&ann).Error)
	// ตั้งลาออกหลังสร้าง: Create ข้ามค่า false เพราะคอลัมน์มี default true
	require.NoError(t, tx.Model(&ann).Update("is_active", false).Error)

	ten, eleven := thai(t, 10*time.Hour), thai(t, 11*time.Hour)
	inB := mkAppointmentAt(t, tx, roomB.ID, ten, eleven, "done", zed, ann)
	inA := mkAppointmentAt(t, tx, roomA.ID, ten, eleven, "booked")
	// ยกเลิก / ไม่มา ไม่ติดกฎกันจองทับ จึงอยู่ห้องเดียวกันเวลาเดียวกันได้
	cancelled := mkAppointmentAt(t, tx, roomA.ID, thai(t, 9*time.Hour), ten, "cancelled")
	noShow := mkAppointmentAt(t, tx, roomA.ID, thai(t, 9*time.Hour), ten, "no-show")

	user := &currentuser.CurrentUser{ID: "itest-branch", Role: "branch", BranchID: &b.ID}
	got, err := appointmentService(tx).ListByDay(ctx, user, appointment.ListAppointmentsQuery{Date: apptDay})
	require.NoError(t, err)

	require.Len(t, got.Appointments, 4)
	assert.ElementsMatch(t, []string{cancelled.ID, noShow.ID}, apptIDs(got.Appointments[:2]))
	assert.Equal(t, []string{inA.ID, inB.ID}, apptIDs(got.Appointments[2:]))

	done := got.Appointments[3]
	assert.Equal(t, "done", done.Status)
	assert.False(t, done.Room.IsActive)
	require.Len(t, done.Staff, 2)
	assert.Equal(t, []string{ann.ID, zed.ID}, []string{done.Staff[0].ID, done.Staff[1].ID})
	assert.False(t, done.Staff[0].IsActive)
	assert.NotEmpty(t, done.Customer.HnNo)
	assert.Empty(t, got.Appointments[2].Staff)
}

// วันที่ไม่มีคิว ได้ [] (ไม่ใช่ nil)
func TestAppointmentList_EmptyDay(t *testing.T) {
	tx := newTx(t)
	b := mkBranch(t, tx)
	user := &currentuser.CurrentUser{ID: "itest-branch", Role: "branch", BranchID: &b.ID}
	got, err := appointmentService(tx).ListByDay(ctx, user, appointment.ListAppointmentsQuery{Date: apptDay})
	require.NoError(t, err)
	assert.NotNil(t, got.Appointments)
	assert.Empty(t, got.Appointments)
}

// seedAppointmentDeps ข้อมูลตั้งต้นที่คิวตัวอย่างต้องใช้ (สาขา พนักงาน ห้อง ลูกค้า)
func seedAppointmentDeps(t *testing.T, tx *gorm.DB) {
	t.Helper()
	require.NoError(t, database.SeedBranches(tx))
	require.NoError(t, database.SeedEmployees(tx))
	require.NoError(t, database.SeedRooms(tx))
	require.NoError(t, database.SeedCustomers(tx))
	require.NoError(t, database.SeedCustomers(tx))
}

func demoAppointmentCount(t *testing.T, tx *gorm.DB) (appointments, staff int64) {
	t.Helper()
	demo := tx.Model(&models.Appointment{}).
		Joins("JOIN customers c ON c.id = appointments.customer_id").Where("c.hn_no LIKE 'DEMO-%'")
	require.NoError(t, demo.Count(&appointments).Error)
	require.NoError(t, tx.Model(&models.AppointmentStaff{}).
		Joins("JOIN appointments a ON a.id = appointment_staff.appointment_id").
		Joins("JOIN customers c ON c.id = a.customer_id").Where("c.hn_no LIKE 'DEMO-%'").
		Count(&staff).Error)
	return appointments, staff
}

// รัน seed ซ้ำไม่ได้คิวซ้ำ · บัญชี S1 เห็นคิววันนี้ 6 คิว ครบทุกสถานะ
func TestSeedAppointments_RunTwiceNoDuplicates(t *testing.T) {
	tx := newTx(t)
	seedAppointmentDeps(t, tx)
	require.NoError(t, database.SeedAppointments(tx))
	require.NoError(t, database.SeedAppointments(tx))

	appts, staff := demoAppointmentCount(t, tx)
	assert.Equal(t, int64(9), appts)
	assert.Equal(t, int64(9), staff)

	var s1 models.Branch
	require.NoError(t, tx.First(&s1, "code = ?", "S1").Error)
	user := &currentuser.CurrentUser{ID: "itest-s1", Role: "branch", BranchID: &s1.ID}
	got, err := appointmentService(tx).ListByDay(ctx, user, appointment.ListAppointmentsQuery{})
	require.NoError(t, err)

	statuses := map[string]int{}
	for _, a := range got.Appointments {
		if len(a.Customer.HnNo) > 5 && a.Customer.HnNo[:5] == "DEMO-" {
			statuses[a.Status]++
		}
	}
	assert.Equal(t, map[string]int{"booked": 3, "cancelled": 1, "done": 1, "no-show": 1}, statuses)
}

// มีคิวที่ลองจองเองทับช่วงเวลาของคิวตัวอย่าง: seed ต้องไม่ล้ม แค่ข้ามคิวที่ทับ
func TestSeedAppointments_SkipsClashWithExistingBooking(t *testing.T) {
	tx := newTx(t)
	seedAppointmentDeps(t, tx)

	var room models.Room
	require.NoError(t, tx.Joins("JOIN branches b ON b.id = rooms.branch_id").
		Where("b.code = ? AND rooms.room_name = ?", "S1", "ห้อง 1").First(&room).Error)
	y, mo, d := time.Now().In(bangkokTZ).Date()
	today := time.Date(y, mo, d, 0, 0, 0, 0, bangkokTZ)
	// 10:30–11:30 ทับทั้งคิว 10:00–11:00 และ 11:00–12:30 ของห้อง 1
	mine := mkAppointmentAt(t, tx, room.ID, today.Add(10*time.Hour+30*time.Minute), today.Add(11*time.Hour+30*time.Minute), "booked")

	require.NoError(t, database.SeedAppointments(tx))

	appts, _ := demoAppointmentCount(t, tx)
	assert.Equal(t, int64(7), appts)
	var still models.Appointment
	require.NoError(t, tx.First(&still, "id = ?", mine.ID).Error)
	assert.Equal(t, "booked", still.Status)
}
