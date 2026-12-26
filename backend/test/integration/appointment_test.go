//go:build integration

package integration

import (
	"testing"
	"time"

	"backend/database"
	"backend/internal/appointment"
	"backend/internal/currentuser"
	"backend/internal/models"
	"backend/internal/room"
	_package "backend/package"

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

// ---------- POST /api/appointments ----------

type bookingFixture struct {
	branch         models.Branch
	room, room2    models.Room
	customer       models.Customer
	staff1, staff2 models.Employee
	user           *currentuser.CurrentUser
	base           time.Time // พรุ่งนี้ 00:00 เวลาไทย
}

func newBookingFixture(t *testing.T, tx *gorm.DB) bookingFixture {
	t.Helper()
	b := mkBranch(t, tx)
	y, mo, d := time.Now().In(bangkokTZ).AddDate(0, 0, 1).Date()
	return bookingFixture{
		branch: b,
		room:   mkRoom(t, tx, b.ID, "ห้อง 1"), room2: mkRoom(t, tx, b.ID, "ห้อง 2"),
		customer: mkCustomer(t, tx),
		staff1:   mkEmployee(t, tx, b.ID, "TP"), staff2: mkEmployee(t, tx, b.ID, "consult"),
		user: &currentuser.CurrentUser{ID: "itest-branch", Role: "branch", BranchID: &b.ID},
		base: time.Date(y, mo, d, 0, 0, 0, 0, bangkokTZ),
	}
}

// req คิวในห้อง room เวลา from–to (ชั่วโมงของพรุ่งนี้ เวลาไทย)
func (f bookingFixture) req(roomID string, from, to float64, staff ...string) appointment.CreateAppointmentRequest {
	at := func(h float64) string { return f.base.Add(time.Duration(h * float64(time.Hour))).Format(time.RFC3339) }
	return appointment.CreateAppointmentRequest{
		CustomerID: f.customer.ID, RoomID: roomID, StartAt: at(from), EndAt: at(to), StaffIDs: staff,
	}
}

func countAppointments(t *testing.T, tx *gorm.DB, roomIDs ...string) (appointments, staff int64) {
	t.Helper()
	require.NoError(t, tx.Model(&models.Appointment{}).Where("room_id IN ?", roomIDs).Count(&appointments).Error)
	require.NoError(t, tx.Model(&models.AppointmentStaff{}).
		Joins("JOIN appointments a ON a.id = appointment_staff.appointment_id").
		Where("a.room_id IN ?", roomIDs).Count(&staff).Error)
	return appointments, staff
}

func TestAppointmentCreate_SavesRowAndStaff(t *testing.T) {
	tx := newTx(t)
	f := newBookingFixture(t, tx)
	req := f.req(f.room.ID, 10, 11.5, f.staff1.ID, f.staff2.ID)
	req.Note = "  แพ้น้ำหอม "

	got, err := appointmentService(tx).Create(ctx, f.user, req)
	require.NoError(t, err)

	var row models.Appointment
	require.NoError(t, tx.First(&row, "id = ?", got.ID).Error)
	assert.Equal(t, "booked", row.Status)
	assert.Equal(t, "แพ้น้ำหอม", row.Note)
	assert.True(t, row.StartAt.Equal(f.base.Add(10*time.Hour)))
	assert.True(t, row.EndAt.Equal(f.base.Add(11*time.Hour+30*time.Minute)))

	var staffIDs []string
	require.NoError(t, tx.Model(&models.AppointmentStaff{}).Where("appointment_id = ?", got.ID).Pluck("employee_id", &staffIDs).Error)
	assert.ElementsMatch(t, []string{f.staff1.ID, f.staff2.ID}, staffIDs)

	// คำตอบหน้าตาเดียวกับ GET และคิวขึ้นในคิวรายวันของพรุ่งนี้
	assert.Equal(t, f.room.ID, got.Room.ID)
	assert.Equal(t, f.branch.Code, got.Room.Branch.Code)
	assert.Equal(t, f.customer.HnNo, got.Customer.HnNo)
	assert.Len(t, got.Staff, 2)
	assert.Equal(t, f.base.Add(10*time.Hour).Format(time.RFC3339), got.StartAt.Format(time.RFC3339))
	day, err := appointmentService(tx).ListByDay(ctx, f.user, appointment.ListAppointmentsQuery{Date: f.base.Format("2006-01-02")})
	require.NoError(t, err)
	assert.Equal(t, []string{got.ID}, apptIDs(day.Appointments))
}

// กฎกันจองทับของฐานข้อมูล: ทับ = 409 · ต่อกันพอดี / คนละห้อง / ทับคิวที่ยกเลิกหรือไม่มา = ได้
// พนักงานคนเดียวอยู่สองห้องเวลาเดียวกันได้ (ยังไม่ได้ข้อสรุปจากร้าน ใช้ค่าตั้งต้น = ได้)
func TestAppointmentCreate_Overlap(t *testing.T) {
	tx := newTx(t)
	f := newBookingFixture(t, tx)
	svc := appointmentService(tx)
	_, err := svc.Create(ctx, f.user, f.req(f.room.ID, 10, 11, f.staff1.ID))
	require.NoError(t, err)

	for _, r := range map[string][2]float64{
		"ทับทั้งช่วง": {10, 11},
		"ทับหัว":      {9.5, 10.5},
		"ทับท้าย":     {10.5, 12},
		"อยู่ข้างใน":  {10.25, 10.75},
		"คลุมทั้งคิว": {9, 12},
	} {
		_, err := svc.Create(ctx, f.user, f.req(f.room.ID, r[0], r[1]))
		requireRoomError(t, err, _package.CodeConflict, "room is already booked for this time")
	}

	_, err = svc.Create(ctx, f.user, f.req(f.room.ID, 11, 12)) // ต่อท้ายพอดี
	require.NoError(t, err)
	_, err = svc.Create(ctx, f.user, f.req(f.room.ID, 9, 10)) // ต่อหน้าพอดี
	require.NoError(t, err)
	_, err = svc.Create(ctx, f.user, f.req(f.room2.ID, 10, 11, f.staff1.ID)) // คนละห้อง + พนักงานคนเดิม
	require.NoError(t, err)

	cancelled := mkAppointmentAt(t, tx, f.room.ID, f.base.Add(14*time.Hour), f.base.Add(15*time.Hour), "cancelled")
	noShow := mkAppointmentAt(t, tx, f.room.ID, f.base.Add(16*time.Hour), f.base.Add(17*time.Hour), "no-show")
	_, err = svc.Create(ctx, f.user, f.req(f.room.ID, 14, 15))
	require.NoError(t, err, "ช่วงที่คิวยกเลิกต้องจองได้ (%s)", cancelled.ID)
	_, err = svc.Create(ctx, f.user, f.req(f.room.ID, 16, 17))
	require.NoError(t, err, "ช่วงที่คิวไม่มาต้องจองได้ (%s)", noShow.ID)

	// คิว "มาแล้ว" ยังกันเวลาอยู่
	mkAppointmentAt(t, tx, f.room2.ID, f.base.Add(13*time.Hour), f.base.Add(14*time.Hour), "done")
	_, err = svc.Create(ctx, f.user, f.req(f.room2.ID, 13.5, 14.5))
	requireRoomError(t, err, _package.CodeConflict, "room is already booked")
}

// ข้อมูลอ้างอิงไม่ถูกต้อง → 400 และไม่มีอะไรถูกบันทึก (ทั้งคิวและพนักงาน)
func TestAppointmentCreate_Rejections(t *testing.T) {
	tx := newTx(t)
	f := newBookingFixture(t, tx)
	svc := appointmentService(tx)

	other := mkBranch(t, tx)
	otherRoom := mkRoom(t, tx, other.ID, "ห้อง 1")
	otherStaff := mkEmployee(t, tx, other.ID, "TP")
	closedRoom := mkRoom(t, tx, f.branch.ID, "ห้องปิด")
	require.NoError(t, tx.Model(&closedRoom).Update("is_active", false).Error)
	resigned := mkEmployee(t, tx, f.branch.ID, "TP")
	require.NoError(t, tx.Model(&resigned).Update("is_active", false).Error)
	missing := "00000000-0000-4000-8000-000000000000"

	cases := []struct {
		name   string
		req    appointment.CreateAppointmentRequest
		detail string
	}{
		{"ห้องสาขาอื่น", f.req(otherRoom.ID, 10, 11), "room not found in your branch"},
		{"ห้องไม่มีจริง", f.req(missing, 10, 11), "room not found in your branch"},
		{"ห้องปิดใช้แล้ว", f.req(closedRoom.ID, 10, 11), "room is not active"},
		{"พนักงานสาขาอื่น", f.req(f.room.ID, 10, 11, f.staff1.ID, otherStaff.ID), "staff_ids[1]: employee is not in your branch"},
		{"พนักงานลาออก", f.req(f.room.ID, 10, 11, resigned.ID), "staff_ids[0]: employee is not active"},
		{"พนักงานไม่มีจริง", f.req(f.room.ID, 10, 11, missing), "staff_ids[0]: employee not found"},
	}
	noCustomer := f.req(f.room.ID, 10, 11)
	noCustomer.CustomerID = missing
	cases = append(cases, struct {
		name   string
		req    appointment.CreateAppointmentRequest
		detail string
	}{"ลูกค้าไม่มีจริง", noCustomer, "customer not found"})

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.Create(ctx, f.user, tc.req)
			requireRoomError(t, err, _package.CodeValidation, tc.detail)
		})
	}
	appts, staff := countAppointments(t, tx, f.room.ID, otherRoom.ID, closedRoom.ID)
	assert.Equal(t, int64(0), appts)
	assert.Equal(t, int64(0), staff)

	// admin จองไม่ได้ (ไม่รู้ว่าจองให้สาขาไหน)
	_, err := svc.Create(ctx, roomAdmin, f.req(f.room.ID, 10, 11))
	requireRoomError(t, err, _package.CodeForbidden, "Only branch accounts")
}

// คิวที่จองผ่าน API ทำให้ปิดห้องไม่ได้ (กติกาของ Phase 1 ยังทำงานกับคิวจริง)
func TestAppointmentCreate_BlocksClosingRoom(t *testing.T) {
	tx := newTx(t)
	f := newBookingFixture(t, tx)
	_, err := appointmentService(tx).Create(ctx, f.user, f.req(f.room.ID, 10, 11))
	require.NoError(t, err)

	closed := false
	_, err = roomService(tx).UpdateRoom(ctx, f.room.ID, room.UpdateRoomRequest{IsActive: &closed})
	requireRoomError(t, err, _package.CodeConflict, "room has 1 upcoming appointments")
}

// ---------- PATCH / DELETE /api/appointments/:id ----------

func ptrTo[T any](v T) *T { return &v }

// at เวลา h นาฬิกาของพรุ่งนี้ (เวลาไทย) สำหรับ body ของ PATCH
func (f bookingFixture) at(h float64) *string {
	return ptrTo(f.base.Add(time.Duration(h * float64(time.Hour))).Format(time.RFC3339))
}

// book จองผ่าน API แล้วคืนคิวที่ได้
func (f bookingFixture) book(t *testing.T, tx *gorm.DB, roomID string, from, to float64, staff ...string) appointment.AppointmentResponse {
	t.Helper()
	a, err := appointmentService(tx).Create(ctx, f.user, f.req(roomID, from, to, staff...))
	require.NoError(t, err)
	return a
}

func appointmentRow(t *testing.T, tx *gorm.DB, id string) models.Appointment {
	t.Helper()
	var row models.Appointment
	require.NoError(t, tx.First(&row, "id = ?", id).Error)
	return row
}

// แก้ทุกช่องพร้อมกัน แล้วแก้ทีละช่อง: ช่องที่ไม่ส่งต้องคงเดิม
func TestAppointmentUpdate_ChangesFields(t *testing.T) {
	tx := newTx(t)
	f := newBookingFixture(t, tx)
	svc := appointmentService(tx)
	a := f.book(t, tx, f.room.ID, 10, 11, f.staff1.ID)
	newCustomer := mkCustomer(t, tx)

	got, err := svc.Update(ctx, f.user, a.ID, appointment.UpdateAppointmentRequest{
		CustomerID: &newCustomer.ID, RoomID: &f.room2.ID, StartAt: f.at(13), EndAt: f.at(14.5),
		StaffIDs: &[]string{f.staff2.ID}, Note: ptrTo(" เลื่อนแล้ว "),
	})
	require.NoError(t, err)
	assert.Equal(t, a.ID, got.ID)
	assert.Equal(t, "booked", got.Status)
	assert.Equal(t, newCustomer.ID, got.Customer.ID)
	assert.Equal(t, f.room2.ID, got.Room.ID)
	assert.Equal(t, *f.at(13), got.StartAt.Format(time.RFC3339))
	assert.Equal(t, *f.at(14.5), got.EndAt.Format(time.RFC3339))
	assert.Equal(t, "เลื่อนแล้ว", got.Note)
	require.Len(t, got.Staff, 1)
	assert.Equal(t, f.staff2.ID, got.Staff[0].ID)

	// แก้แค่หมายเหตุ: อย่างอื่นคงเดิม
	got, err = svc.Update(ctx, f.user, a.ID, appointment.UpdateAppointmentRequest{Note: ptrTo("")})
	require.NoError(t, err)
	assert.Equal(t, "", got.Note)
	assert.Equal(t, f.room2.ID, got.Room.ID)
	assert.Equal(t, newCustomer.ID, got.Customer.ID)
	assert.Equal(t, *f.at(13), got.StartAt.Format(time.RFC3339))
	assert.Len(t, got.Staff, 1)

	// [] = เอาพนักงานออกหมด
	got, err = svc.Update(ctx, f.user, a.ID, appointment.UpdateAppointmentRequest{StaffIDs: &[]string{}})
	require.NoError(t, err)
	assert.Empty(t, got.Staff)
}

// เลื่อนไปทับคิวอื่น = 409 และคิวเดิมไม่เปลี่ยนเลย · ขยับทับเวลาเดิมของตัวเอง / ต่อกันพอดี = ได้
func TestAppointmentUpdate_Overlap(t *testing.T) {
	tx := newTx(t)
	f := newBookingFixture(t, tx)
	svc := appointmentService(tx)
	a := f.book(t, tx, f.room.ID, 10, 11, f.staff1.ID)
	f.book(t, tx, f.room.ID, 13, 14)
	f.book(t, tx, f.room2.ID, 10, 11)

	for name, req := range map[string]appointment.UpdateAppointmentRequest{
		"เลื่อนเวลาไปทับ": {StartAt: f.at(13.5), EndAt: f.at(14.5)},
		"ยืดเวลาไปทับ":    {StartAt: f.at(10), EndAt: f.at(13.25)},
		"ย้ายห้องไปทับ":   {RoomID: &f.room2.ID, StaffIDs: &[]string{f.staff2.ID}, Note: ptrTo("ต้องไม่ถูกบันทึก")},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := svc.Update(ctx, f.user, a.ID, req)
			requireRoomError(t, err, _package.CodeConflict, "room is already booked for this time")
			row := appointmentRow(t, tx, a.ID)
			assert.Equal(t, f.room.ID, row.RoomID)
			assert.True(t, row.StartAt.Equal(f.base.Add(10*time.Hour)))
			assert.True(t, row.EndAt.Equal(f.base.Add(11*time.Hour)))
			assert.Equal(t, "", row.Note)
			var staff []string
			require.NoError(t, tx.Model(&models.AppointmentStaff{}).Where("appointment_id = ?", a.ID).Pluck("employee_id", &staff).Error)
			assert.Equal(t, []string{f.staff1.ID}, staff, "พนักงานต้องกลับเป็นชุดเดิม")
		})
	}

	_, err := svc.Update(ctx, f.user, a.ID, appointment.UpdateAppointmentRequest{StartAt: f.at(10.5), EndAt: f.at(11.5)})
	require.NoError(t, err, "ทับเวลาเดิมของตัวเองต้องได้")
	_, err = svc.Update(ctx, f.user, a.ID, appointment.UpdateAppointmentRequest{StartAt: f.at(12), EndAt: f.at(13)})
	require.NoError(t, err, "ต่อกันพอดีต้องได้")
	f.book(t, tx, f.room.ID, 10, 11) // ช่องเดิมว่างแล้ว
}

func TestAppointmentUpdate_Rejections(t *testing.T) {
	tx := newTx(t)
	f := newBookingFixture(t, tx)
	svc := appointmentService(tx)
	a := f.book(t, tx, f.room.ID, 10, 11)

	other := mkBranch(t, tx)
	otherRoom := mkRoom(t, tx, other.ID, "ห้อง 1")
	otherStaff := mkEmployee(t, tx, other.ID, "TP")
	closedRoom := mkRoom(t, tx, f.branch.ID, "ห้องปิด")
	require.NoError(t, tx.Model(&closedRoom).Update("is_active", false).Error)
	missing := "00000000-0000-4000-8000-000000000000"

	for _, tc := range []struct {
		name   string
		req    appointment.UpdateAppointmentRequest
		detail string
	}{
		{"ห้องสาขาอื่น", appointment.UpdateAppointmentRequest{RoomID: &otherRoom.ID}, "room not found in your branch"},
		{"ห้องไม่มีจริง", appointment.UpdateAppointmentRequest{RoomID: &missing}, "room not found in your branch"},
		{"ห้องปิดใช้แล้ว", appointment.UpdateAppointmentRequest{RoomID: &closedRoom.ID}, "room is not active"},
		{"ลูกค้าไม่มีจริง", appointment.UpdateAppointmentRequest{CustomerID: &missing}, "customer not found"},
		{"พนักงานสาขาอื่น", appointment.UpdateAppointmentRequest{StaffIDs: &[]string{f.staff1.ID, otherStaff.ID}}, "staff_ids[1]: employee is not in your branch"},
		{"เลื่อนไปเวลาที่ผ่านไปแล้ว", appointment.UpdateAppointmentRequest{StartAt: f.at(-48), EndAt: f.at(-47)}, "end_at must be in the future"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.Update(ctx, f.user, a.ID, tc.req)
			requireRoomError(t, err, _package.CodeValidation, tc.detail)
		})
	}
	row := appointmentRow(t, tx, a.ID)
	assert.Equal(t, f.room.ID, row.RoomID)
	assert.Equal(t, f.customer.ID, row.CustomerID)
}

// คิวที่เวลาผ่านไปแล้วแต่ยังไม่ปิดสถานะ และพนักงานในคิวลาออกแล้ว: ยังแก้หมายเหตุได้
// แม้หน้าเว็บส่งทุกช่องกลับมา (ค่าเดิมไม่ถูกเช็คซ้ำ) · แต่เพิ่มพนักงานที่ลาออกแล้วเข้าคิวใหม่ไม่ได้
func TestAppointmentUpdate_UnchangedValuesNotRechecked(t *testing.T) {
	tx := newTx(t)
	f := newBookingFixture(t, tx)
	svc := appointmentService(tx)
	start, end := f.base.Add(-38*time.Hour), f.base.Add(-37*time.Hour) // เมื่อวาน 10:00–11:00
	a := mkAppointmentAt(t, tx, f.room.ID, start, end, "booked", f.staff1)
	require.NoError(t, tx.Model(&f.staff1).Update("is_active", false).Error)
	require.NoError(t, tx.Model(&f.room).Update("is_active", false).Error)

	got, err := svc.Update(ctx, f.user, a.ID, appointment.UpdateAppointmentRequest{
		CustomerID: &a.CustomerID, RoomID: &f.room.ID, StaffIDs: &[]string{f.staff1.ID, f.staff2.ID}, Note: ptrTo("ลูกค้าโทรมา"),
		StartAt: ptrTo(start.UTC().Format(time.RFC3339)), EndAt: ptrTo(end.UTC().Format(time.RFC3339)),
	})
	require.NoError(t, err)
	assert.Equal(t, "ลูกค้าโทรมา", got.Note)
	assert.Len(t, got.Staff, 2)

	b := f.book(t, tx, f.room2.ID, 10, 11)
	_, err = svc.Update(ctx, f.user, b.ID, appointment.UpdateAppointmentRequest{StaffIDs: &[]string{f.staff1.ID}})
	requireRoomError(t, err, _package.CodeValidation, "staff_ids[0]: employee is not active")
}

// ยกเลิก / ไม่มา = ปล่อยช่องให้คนอื่นจอง · มาแล้ว = ยังกันช่อง
func TestAppointmentStatus_FreesSlot(t *testing.T) {
	for status, free := range map[string]bool{"cancelled": true, "no-show": true, "done": false} {
		t.Run(status, func(t *testing.T) {
			tx := newTx(t)
			f := newBookingFixture(t, tx)
			svc := appointmentService(tx)
			a := f.book(t, tx, f.room.ID, 10, 11, f.staff1.ID)

			got, err := svc.UpdateStatus(ctx, f.user, a.ID, appointment.UpdateStatusRequest{Status: status})
			require.NoError(t, err)
			assert.Equal(t, status, got.Status)
			assert.Len(t, got.Staff, 1)

			_, err = svc.Create(ctx, f.user, f.req(f.room.ID, 10, 11))
			if free {
				require.NoError(t, err)
			} else {
				requireRoomError(t, err, _package.CodeConflict, "room is already booked")
			}
		})
	}
}

// ลบคิว booked: หายจริงทั้งคิวและพนักงาน แล้วช่องว่าง
func TestAppointmentDelete_RemovesRowAndFreesSlot(t *testing.T) {
	tx := newTx(t)
	f := newBookingFixture(t, tx)
	svc := appointmentService(tx)
	a := f.book(t, tx, f.room.ID, 10, 11, f.staff1.ID, f.staff2.ID)
	keep := f.book(t, tx, f.room.ID, 12, 13, f.staff1.ID)

	require.NoError(t, svc.Delete(ctx, f.user, a.ID))
	appts, staff := countAppointments(t, tx, f.room.ID)
	assert.Equal(t, int64(1), appts)
	assert.Equal(t, int64(1), staff, "พนักงานของคิวอื่นต้องไม่หาย")
	assert.Equal(t, "booked", appointmentRow(t, tx, keep.ID).Status)
	var orphans int64
	require.NoError(t, tx.Model(&models.AppointmentStaff{}).Where("appointment_id = ?", a.ID).Count(&orphans).Error)
	assert.Equal(t, int64(0), orphans)

	f.book(t, tx, f.room.ID, 10, 11)
	requireRoomError(t, svc.Delete(ctx, f.user, a.ID), _package.CodeNotFound, "appointment not found")
}

// คิวที่จบไปแล้วเป็นประวัติ: แก้ เปลี่ยนสถานะ ลบ ได้ 409 และข้อมูลไม่หาย
// คิวของสาขาอื่น: ได้ 404 ทั้งสามเส้น
func TestAppointmentChange_ClosedOrOtherBranch(t *testing.T) {
	tx := newTx(t)
	f := newBookingFixture(t, tx)
	svc := appointmentService(tx)
	ops := map[string]func(user *currentuser.CurrentUser, id string) error{
		"แก้": func(u *currentuser.CurrentUser, id string) error {
			_, err := svc.Update(ctx, u, id, appointment.UpdateAppointmentRequest{Note: ptrTo("x")})
			return err
		},
		"เปลี่ยนสถานะ": func(u *currentuser.CurrentUser, id string) error {
			_, err := svc.UpdateStatus(ctx, u, id, appointment.UpdateStatusRequest{Status: "cancelled"})
			return err
		},
		"ลบ": func(u *currentuser.CurrentUser, id string) error { return svc.Delete(ctx, u, id) },
	}

	for i, status := range []string{"done", "no-show", "cancelled"} {
		from := f.base.Add(time.Duration(10+2*i) * time.Hour)
		a := mkAppointmentAt(t, tx, f.room.ID, from, from.Add(time.Hour), status, f.staff1)
		for name, op := range ops {
			t.Run(status+"/"+name, func(t *testing.T) {
				requireRoomError(t, op(f.user, a.ID), _package.CodeConflict, "current status: "+status)
				row := appointmentRow(t, tx, a.ID)
				assert.Equal(t, status, row.Status)
				assert.Equal(t, "", row.Note)
			})
		}
	}
	appts, staff := countAppointments(t, tx, f.room.ID)
	assert.Equal(t, int64(3), appts)
	assert.Equal(t, int64(3), staff)

	mine := f.book(t, tx, f.room2.ID, 10, 11)
	other := mkBranch(t, tx)
	stranger := &currentuser.CurrentUser{ID: "itest-other", Role: "branch", BranchID: &other.ID}
	for name, op := range ops {
		t.Run("สาขาอื่น/"+name, func(t *testing.T) {
			requireRoomError(t, op(stranger, mine.ID), _package.CodeNotFound, "appointment not found")
			assert.Equal(t, "booked", appointmentRow(t, tx, mine.ID).Status)
		})
	}
}

// เขียนคิวห้องเดียวกันพร้อมกัน ต้องได้ผลปกติหรือ 409 เท่านั้น ห้ามเป็น deadlock (500)
// ใช้ db จริงหลาย connection (transaction เดียวทดสอบการล็อกไม่ได้) จึงลบข้อมูลเองตอนจบ
func TestAppointment_ConcurrentWritesNoDeadlock(t *testing.T) {
	f := newBookingFixture(t, db)
	t.Cleanup(func() {
		rooms := []string{f.room.ID, f.room2.ID}
		for _, err := range []error{
			db.Exec("DELETE FROM appointment_staff WHERE appointment_id IN (SELECT id FROM appointments WHERE room_id IN ?)", rooms).Error,
			db.Exec("DELETE FROM appointments WHERE room_id IN ?", rooms).Error,
			db.Exec("DELETE FROM rooms WHERE branch_id = ?", f.branch.ID).Error,
			db.Exec("DELETE FROM employees WHERE branch_id = ?", f.branch.ID).Error,
			db.Exec("DELETE FROM customers WHERE id = ?", f.customer.ID).Error,
			db.Exec("DELETE FROM branches WHERE id = ?", f.branch.ID).Error,
		} {
			assert.NoError(t, err)
		}
	})
	svc := appointmentService(db)

	// together รันพร้อมกันทุกตัว คืนจำนวนที่สำเร็จ · error อื่นนอกจาก 409 = เทสต์พัง
	together := func(ops ...func() error) int {
		gate, errs := make(chan struct{}), make(chan error, len(ops))
		for _, op := range ops {
			go func() { <-gate; errs <- op() }()
		}
		close(gate)
		ok := 0
		for range ops {
			err := <-errs
			if err == nil {
				ok++
				continue
			}
			requireRoomError(t, err, _package.CodeConflict, "")
		}
		return ok
	}
	create := func(roomID string, from, to float64) func() error {
		return func() error { _, err := svc.Create(ctx, f.user, f.req(roomID, from, to)); return err }
	}
	move := func(id, roomID string) func() error {
		return func() error {
			_, err := svc.Update(ctx, f.user, id, appointment.UpdateAppointmentRequest{RoomID: &roomID})
			return err
		}
	}

	for round := range 15 {
		from := float64(round) // ชั่วโมงละรอบ ไม่ทับรอบอื่น

		// 8 คนจองช่องเดียวกัน: ได้คนเดียว
		same := create(f.room.ID, from, from+1)
		assert.Equal(t, 1, together(same, same, same, same, same, same, same, same))

		// สลับห้องกัน + มีคนจองทับทั้งสองห้อง: ช่องเต็มอยู่แล้ว ทุกคำสั่งได้ 409
		var a models.Appointment
		require.NoError(t, db.First(&a, "room_id = ? AND start_at = ?", f.room.ID, f.base.Add(time.Duration(round)*time.Hour)).Error)
		b := f.book(t, db, f.room2.ID, from, from+1)
		assert.Equal(t, 0, together(move(a.ID, f.room2.ID), move(b.ID, f.room.ID),
			create(f.room.ID, from, from+1), create(f.room2.ID, from, from+1)))

		// กด "มาแล้ว" พร้อมกันสองคน และมีคนจองทับ: มาแล้วสำเร็จคนเดียว
		done := func() error {
			_, err := svc.UpdateStatus(ctx, f.user, a.ID, appointment.UpdateStatusRequest{Status: "done"})
			return err
		}
		assert.Equal(t, 1, together(done, done, same, same))
	}
}
