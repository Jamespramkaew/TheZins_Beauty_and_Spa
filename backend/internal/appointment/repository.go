package appointment

import (
	"context"
	"errors"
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
//  1. ล็อกแถวห้องแบบ FOR SHARE แล้วเช็คว่าเป็นห้องของสาขานี้และยังเปิดใช้
//     (คู่กับการปิดห้องที่ล็อก FOR UPDATE: จองกับปิดห้องพร้อมกัน อีกฝ่ายต้องรอ คิวจึงไม่หลุดเข้าห้องที่ปิดแล้ว)
//  2. ลูกค้ามีจริง
//  3. พนักงานทุกคนมีจริง ทำงานอยู่ และอยู่สาขานี้
//  4. INSERT คิว · ห้องเวลาทับ ฐานข้อมูลกันให้ (23P01 → 409) รวมกรณีกดจองพร้อมกันสองคน
//  5. INSERT appointment_staff
func (r *repository) Create(ctx context.Context, in NewAppointment) (string, error) {
	var id string
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var room models.Room
		err := tx.Clauses(clause.Locking{Strength: "SHARE"}).Where("id = ?", in.RoomID).First(&room).Error
		if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && room.BranchID != in.BranchID) {
			return invalid("room not found in your branch")
		}
		if err != nil {
			return err
		}
		if !room.IsActive {
			return invalid("room is not active")
		}

		var customers int64
		if err := tx.Model(&models.Customer{}).Where("id = ?", in.CustomerID).Count(&customers).Error; err != nil {
			return err
		}
		if customers == 0 {
			return invalid("customer not found")
		}

		if len(in.StaffIDs) > 0 {
			var emps []models.Employee
			if err := tx.Where("id IN ?", in.StaffIDs).Find(&emps).Error; err != nil {
				return err
			}
			byID := make(map[string]models.Employee, len(emps))
			for _, e := range emps {
				byID[e.ID] = e
			}
			for i, staffID := range in.StaffIDs {
				e, ok := byID[staffID]
				switch {
				case !ok:
					return invalid("staff_ids[%d]: employee not found", i)
				case e.BranchID != in.BranchID:
					return invalid("staff_ids[%d]: employee is not in your branch", i)
				case !e.IsActive:
					return invalid("staff_ids[%d]: employee is not active", i)
				}
			}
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
		for _, staffID := range in.StaffIDs {
			if err := tx.Create(&models.AppointmentStaff{AppointmentID: a.ID, EmployeeID: staffID}).Error; err != nil {
				return err
			}
		}
		id = a.ID
		return nil
	})
	return id, err
}
