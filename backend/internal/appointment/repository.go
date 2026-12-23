package appointment

import (
	"context"
	"time"

	"backend/internal/models"

	"gorm.io/gorm"
)

type Repository interface {
	ListByRange(ctx context.Context, f ListFilter) ([]models.Appointment, error)
	StaffOf(ctx context.Context, appointmentIDs []string) (map[string][]models.Employee, error)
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
