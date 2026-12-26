package appointment

import (
	"context"
	"errors"
	"slices"
	"time"

	"backend/internal/models"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Repository interface {
	ListByRange(ctx context.Context, f ListFilter) ([]models.Appointment, error)
	StaffOf(ctx context.Context, appointmentIDs []string) (map[string][]models.Employee, error)
	FindByID(ctx context.Context, id string) (*models.Appointment, error)
	Create(ctx context.Context, in NewAppointment) (string, error)
	Update(ctx context.Context, id, branchID string, ch Changes) error
	SetStatus(ctx context.Context, id, branchID, status string) error
	Delete(ctx context.Context, id, branchID string) error
}

type repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) Repository {
	return &repository{db: db}
}

// ListFilter ช่วงเวลา [From, To) และสาขา (service เป็นคนตัดสินว่าใครดูสาขาไหนได้)
type ListFilter struct {
	From, To time.Time
	BranchID string // ว่าง = ทุกสาขา
}

// ListByRange คิวที่เวลาคาบเกี่ยวช่วง [From, To) ทุกสถานะ พร้อมห้อง สาขา และลูกค้า
// คาบเกี่ยว = start_at < To AND end_at > From: คิวข้ามเที่ยงคืนจึงขึ้นทั้งสองวัน
// เรียงตามเวลาเริ่ม แล้วรหัสสาขา ชื่อห้อง
func (r *repository) ListByRange(ctx context.Context, f ListFilter) ([]models.Appointment, error) {
	rows := []models.Appointment{}
	q := r.db.WithContext(ctx).
		Joins("JOIN rooms AS r ON r.id = appointments.room_id").
		Joins("JOIN branches AS b ON b.id = r.branch_id").
		Preload("Room.Branch").
		Preload("Customer").
		Where("appointments.start_at < ? AND appointments.end_at > ?", f.To, f.From)
	if f.BranchID != "" {
		q = q.Where("r.branch_id = ?", f.BranchID)
	}
	if err := q.Order("appointments.start_at, b.code, r.room_name, appointments.id").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// StaffOf พนักงานของแต่ละคิว (key = appointment id) เรียงตามชื่อ · รวมพนักงานที่ลาออกแล้ว (ประวัติ)
func (r *repository) StaffOf(ctx context.Context, appointmentIDs []string) (map[string][]models.Employee, error) {
	out := map[string][]models.Employee{}
	if len(appointmentIDs) == 0 {
		return out, nil
	}
	rows := []models.AppointmentStaff{}
	err := r.db.WithContext(ctx).
		Joins("Employee").
		Where("appointment_staff.appointment_id IN ?", appointmentIDs).
		Order(`"Employee".name, appointment_staff.employee_id`).
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row.Employee != nil {
			out[row.AppointmentID] = append(out[row.AppointmentID], *row.Employee)
		}
	}
	return out, nil
}

// FindByID คิวพร้อมห้อง สาขา และลูกค้า · ไม่เจอ = (nil, nil)
func (r *repository) FindByID(ctx context.Context, id string) (*models.Appointment, error) {
	var a models.Appointment
	err := r.db.WithContext(ctx).Preload("Room.Branch").Preload("Customer").Where("id = ?", id).First(&a).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// NewAppointment ข้อมูลที่ผ่านการตรวจรูปแบบแล้ว (service ตรวจ) · BranchID มาจากบัญชีที่ login
type NewAppointment struct {
	BranchID   string
	RoomID     string
	CustomerID string
	StartAt    time.Time
	EndAt      time.Time
	StaffIDs   []string
	Note       string
}

// excludeViolation = SQLSTATE 23P01: ชนกฎ excl_appointments_room_time (ห้องเดียวกันเวลาทับคิว booked/done)
// GORM ไม่แปลง error นี้ให้ จึงดูรหัสจาก pgconn เอง
func excludeViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23P01"
}

// Create บันทึกคิว + พนักงาน ใน transaction เดียว คืน id ของคิวใหม่
//
// ลำดับ:
//  1. ล็อกแถวห้อง แล้วเช็คว่าเป็นห้องของสาขานี้และยังเปิดใช้ (ดู lockRooms)
//  2. ลูกค้ามีจริง
//  3. พนักงานทุกคนมีจริง ทำงานอยู่ และอยู่สาขานี้
//  4. INSERT คิว · ห้องเวลาทับ ฐานข้อมูลกันให้ (23P01 → 409) รวมกรณีกดจองพร้อมกันสองคน
//  5. INSERT appointment_staff
func (r *repository) Create(ctx context.Context, in NewAppointment) (string, error) {
	var id string
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		rooms, err := lockRooms(tx, in.RoomID)
		if err != nil {
			return err
		}
		if err := checkRoom(rooms[in.RoomID], in.BranchID); err != nil {
			return err
		}
		if err := checkCustomer(tx, in.CustomerID); err != nil {
			return err
		}
		if err := checkStaff(tx, in.StaffIDs, in.BranchID, nil); err != nil {
			return err
		}

		a := models.Appointment{
			RoomID: in.RoomID, CustomerID: in.CustomerID,
			StartAt: in.StartAt, EndAt: in.EndAt, Status: "booked", Note: in.Note,
		}
		if err := tx.Create(&a).Error; err != nil {
			if excludeViolation(err) {
				return roomTaken()
			}
			return err
		}
		id = a.ID
		return addStaff(tx, a.ID, in.StaffIDs)
	})
	return id, err
}

// Changes ช่องที่จะแก้ของคิว ผ่านการตรวจรูปแบบแล้ว (service ตรวจ) · nil = ไม่แก้ช่องนั้น
type Changes struct {
	RoomID     *string
	CustomerID *string
	StartAt    *time.Time // StartAt กับ EndAt มาคู่กันเสมอ
	EndAt      *time.Time
	StaffIDs   *[]string // รายชื่อใหม่ทั้งชุด · ลิสต์ว่าง = เอาพนักงานออกหมด
	Note       *string
	Now        time.Time // ใช้เช็คว่าเวลาใหม่ยังไม่ผ่านไป
}

// Update แก้คิวที่ยัง booked ใน transaction เดียว · ผิดข้อไหนก็ไม่แก้อะไรเลย
//
// เทียบกับค่าเดิมก่อนเช็ค: หน้าเว็บส่งทุกช่องกลับมาได้ แม้คิวที่เวลาผ่านไปแล้วจะแก้แค่หมายเหตุ
//   - ห้องหรือเวลาเปลี่ยนจริง: เช็คห้องปลายทางเหมือนตอนจอง
//   - เวลาเปลี่ยนจริง: เวลาจบใหม่ต้องยังไม่ผ่านไป
//   - พนักงานที่อยู่ในคิวเดิมไม่ถูกเช็คซ้ำ (ลาออกไปแล้วก็ยังแก้ส่วนอื่นของคิวได้)
func (r *repository) Update(ctx context.Context, id, branchID string, ch Changes) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		a, err := lockBooked(tx, id, branchID)
		if err != nil {
			return err
		}

		fields := map[string]any{}
		roomID := a.RoomID
		if ch.RoomID != nil && *ch.RoomID != a.RoomID {
			roomID = *ch.RoomID
			fields["room_id"] = roomID
		}
		if ch.StartAt != nil && ch.EndAt != nil && !(ch.StartAt.Equal(a.StartAt) && ch.EndAt.Equal(a.EndAt)) {
			if !ch.EndAt.After(ch.Now) {
				return endInPast()
			}
			fields["start_at"], fields["end_at"] = *ch.StartAt, *ch.EndAt
		}
		rooms, err := lockRooms(tx, a.RoomID, roomID)
		if err != nil {
			return err
		}
		if len(fields) > 0 {
			if err := checkRoom(rooms[roomID], branchID); err != nil {
				return err
			}
		}
		if ch.CustomerID != nil && *ch.CustomerID != a.CustomerID {
			if err := checkCustomer(tx, *ch.CustomerID); err != nil {
				return err
			}
			fields["customer_id"] = *ch.CustomerID
		}
		if ch.Note != nil {
			fields["note"] = *ch.Note
		}

		if ch.StaffIDs != nil {
			var current []string
			if err := tx.Model(&models.AppointmentStaff{}).Where("appointment_id = ?", id).
				Pluck("employee_id", &current).Error; err != nil {
				return err
			}
			if err := checkStaff(tx, *ch.StaffIDs, branchID, current); err != nil {
				return err
			}
			if err := tx.Where("appointment_id = ?", id).Delete(&models.AppointmentStaff{}).Error; err != nil {
				return err
			}
			if err := addStaff(tx, id, *ch.StaffIDs); err != nil {
				return err
			}
		}

		if len(fields) == 0 {
			return nil
		}
		err = tx.Model(&models.Appointment{}).Where("id = ?", id).Updates(fields).Error
		if excludeViolation(err) {
			return roomTaken()
		}
		return err
	})
}

// SetStatus เปลี่ยนสถานะคิวที่ยัง booked (ล็อกแถวก่อน: กดพร้อมกันสองคน คนหลังได้ 409)
// ไม่มีทางชนกฎห้องเวลาทับ เพราะ booked กันเวลาอยู่แล้ว และ cancelled / no-show มีแต่ปล่อยเวลา
func (r *repository) SetStatus(ctx context.Context, id, branchID, status string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		a, err := lockBooked(tx, id, branchID)
		if err != nil {
			return err
		}
		if _, err := lockRooms(tx, a.RoomID); err != nil {
			return err
		}
		return tx.Model(&models.Appointment{}).Where("id = ?", id).Update("status", status).Error
	})
}

// Delete ลบคิวที่ยัง booked ออกจริง พร้อมรายชื่อพนักงาน ใน transaction เดียว
// appointment_staff เป็นตารางเดียวที่อ้างถึงคิว จึงลบก่อนแล้วลบคิวได้เลย
func (r *repository) Delete(ctx context.Context, id, branchID string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := lockBooked(tx, id, branchID); err != nil {
			return err
		}
		if err := tx.Where("appointment_id = ?", id).Delete(&models.AppointmentStaff{}).Error; err != nil {
			return err
		}
		return tx.Where("id = ?", id).Delete(&models.Appointment{}).Error
	})
}

// ---------- ส่วนที่ใช้ร่วมกัน (เรียกใน transaction เท่านั้น) ----------

// lockBooked ล็อกแถวคิว (FOR UPDATE) แล้วเช็คว่าเป็นคิวของสาขานี้และยัง booked
// คิวของสาขาอื่นตอบ 404 เหมือนไม่มีคิวนี้ · สถานะอื่นเป็นประวัติแล้ว ตอบ 409
//
// ลำดับล็อก: คิวก่อน แล้วค่อยห้อง (การจองใหม่กับการปิดห้องล็อกแค่ห้อง)
func lockBooked(tx *gorm.DB, id, branchID string) (models.Appointment, error) {
	var a models.Appointment
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ? AND room_id IN (SELECT id FROM rooms WHERE branch_id = ?)", id, branchID).
		First(&a).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return a, notFound(id)
	}
	if err != nil {
		return a, err
	}
	if a.Status != "booked" {
		return a, notBooked(a.Status)
	}
	return a, nil
}

// lockRooms ล็อกแถวห้อง (FOR NO KEY UPDATE) คืนห้องตาม id · ห้องที่ไม่มีจริงไม่อยู่ใน map
//
// ทุกคำสั่งที่เขียนคิวต้องล็อกห้องก่อน ให้เขียนได้ทีละคนต่อห้อง:
//   - ถ้าเขียนพร้อมกัน ต่างฝ่ายต่างรอกฎห้องเวลาทับของอีกฝ่ายจนเป็น deadlock แล้วได้ 500 แทน 409
//     (FOR SHARE ไม่พอ เพราะถือพร้อมกันได้)
//   - การปิดห้องล็อก FOR UPDATE จึงต้องรอกันด้วย คิวไม่หลุดเข้าห้องที่ปิดแล้ว
//
// ย้ายห้องต้องล็อกทั้งห้องเดิมและห้องใหม่ · เรียงตาม id ให้คนที่สลับห้องกันไม่รอกันเอง
func lockRooms(tx *gorm.DB, ids ...string) (map[string]models.Room, error) {
	var rows []models.Room
	if err := tx.Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).
		Where("id IN ?", ids).Order("id").Find(&rows).Error; err != nil {
		return nil, err
	}
	rooms := make(map[string]models.Room, len(rows))
	for _, room := range rows {
		rooms[room.ID] = room
	}
	return rooms, nil
}

// checkRoom ห้องของสาขานี้ที่ยังเปิดใช้ · ห้องที่ไม่มีจริง (ค่าว่าง) ตอบเหมือนห้องของสาขาอื่น
func checkRoom(room models.Room, branchID string) error {
	if room.ID == "" || room.BranchID != branchID {
		return invalid("room not found in your branch")
	}
	if !room.IsActive {
		return invalid("room is not active")
	}
	return nil
}

func checkCustomer(tx *gorm.DB, id string) error {
	var count int64
	if err := tx.Model(&models.Customer{}).Where("id = ?", id).Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		return invalid("customer not found")
	}
	return nil
}

// checkStaff ทุกคนมีจริง อยู่สาขานี้ และยังทำงานอยู่ · already = คนที่อยู่ในคิวอยู่แล้ว ไม่ต้องเช็คซ้ำ
func checkStaff(tx *gorm.DB, ids []string, branchID string, already []string) error {
	if len(ids) == 0 {
		return nil
	}
	var emps []models.Employee
	if err := tx.Where("id IN ?", ids).Find(&emps).Error; err != nil {
		return err
	}
	byID := make(map[string]models.Employee, len(emps))
	for _, e := range emps {
		byID[e.ID] = e
	}
	for i, id := range ids {
		if slices.Contains(already, id) {
			continue
		}
		e, ok := byID[id]
		switch {
		case !ok:
			return invalid("staff_ids[%d]: employee not found", i)
		case e.BranchID != branchID:
			return invalid("staff_ids[%d]: employee is not in your branch", i)
		case !e.IsActive:
			return invalid("staff_ids[%d]: employee is not active", i)
		}
	}
	return nil
}

func addStaff(tx *gorm.DB, appointmentID string, ids []string) error {
	for _, id := range ids {
		if err := tx.Create(&models.AppointmentStaff{AppointmentID: appointmentID, EmployeeID: id}).Error; err != nil {
			return err
		}
	}
	return nil
}
