package room

import (
	"context"
	"errors"

	"backend/internal/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Repository interface {
	FindRoomById(ctx context.Context, id string) (*models.Room, error)
	ListRooms(ctx context.Context, f ListFilter) ([]models.Room, error)
	CreateRoom(ctx context.Context, r *models.Room) error
	UpdateRoom(ctx context.Context, id string, fields map[string]any) (upcoming int64, err error)
	ExistsName(ctx context.Context, branchId, name, excludeId string) (bool, error)
}

type repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) Repository {
	return &repository{db: db}
}

// ListFilter ตัวกรองของ ListRooms (service เป็นคนตัดสินว่าใครกรองอะไรได้)
type ListFilter struct {
	BranchID string // ว่าง = ทุกสาขา
	Active   *bool  // nil = ทั้งที่เปิดและปิดใช้
}

// FindRoomById ห้องตาม id พร้อมสาขา · ไม่เจอ = (nil, nil) ผู้เรียกต้องเช็ค nil เอง
// คืนห้องที่ปิดใช้แล้วด้วย ผู้เรียกต้องเช็ค IsActive เอง
func (r *repository) FindRoomById(ctx context.Context, id string) (*models.Room, error) {
	var room models.Room
	err := r.db.WithContext(ctx).Preload("Branch").Where("id = ?", id).First(&room).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &room, nil
}

// ListRooms ห้องตามตัวกรอง พร้อมสาขา (รวมสาขาที่ปิดแล้ว) เรียงตามรหัสสาขา แล้วตามชื่อห้อง
func (r *repository) ListRooms(ctx context.Context, f ListFilter) ([]models.Room, error) {
	rooms := []models.Room{}
	q := r.db.WithContext(ctx).
		Joins("JOIN branches AS b ON b.id = rooms.branch_id").
		Preload("Branch")
	if f.Active != nil {
		q = q.Where("rooms.is_active = ?", *f.Active)
	}
	if f.BranchID != "" {
		q = q.Where("rooms.branch_id = ?", f.BranchID)
	}
	if err := q.Order("b.code, rooms.room_name, rooms.id").Find(&rooms).Error; err != nil {
		return nil, err
	}
	return rooms, nil
}

// CreateRoom บันทึกห้องใหม่ (r.ID ถูกเติมหลังบันทึก)
func (r *repository) CreateRoom(ctx context.Context, room *models.Room) error {
	return r.db.WithContext(ctx).Create(room).Error
}

// UpdateRoom แก้เฉพาะคอลัมน์ใน fields (map เพื่อให้ตั้ง is_active = false ได้ struct จะข้ามค่า false)
//
// ปิดห้อง (is_active = false): ล็อกแถวห้อง (FOR UPDATE) แล้วนับคิว booked ที่ยังไม่จบ
// มีคิว = ไม่แก้อะไรเลย คืนจำนวนคิว (upcoming > 0) ให้ service ตอบ 409
// การจอง / แก้คิวล็อกแถวห้องเดียวกัน (appointment.lockRooms) แล้วค่อยเช็ค is_active
// ถ้าจองกับปิดห้องพร้อมกัน อีกฝ่ายจะรอจนฝ่ายแรก commit คิวจึงไม่หลุดเข้าห้องที่ปิดแล้ว
func (r *repository) UpdateRoom(ctx context.Context, id string, fields map[string]any) (int64, error) {
	var upcoming int64
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if active, ok := fields["is_active"].(bool); ok && !active {
			var room models.Room
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").First(&room, "id = ?", id).Error; err != nil {
				return err
			}
			// now() ของฐานข้อมูล: เวลาเดียวกับที่บันทึกคิว ไม่ขึ้นกับนาฬิกาของเครื่อง backend
			if err := tx.Model(&models.Appointment{}).
				Where("room_id = ? AND status = ? AND end_at > now()", id, "booked").
				Count(&upcoming).Error; err != nil {
				return err
			}
			if upcoming > 0 {
				return nil
			}
		}
		return tx.Model(&models.Room{}).Where("id = ?", id).Updates(fields).Error
	})
	return upcoming, err
}

// ExistsName มีห้องชื่อนี้ในสาขานี้แล้วหรือยัง (ไม่สนตัวพิมพ์เล็ก/ใหญ่ · นับห้องที่ปิดแล้วด้วย
// เพราะประวัติคิวจะมีสองห้องชื่อเดียวกันจนแยกไม่ออก ให้เปิดห้องเดิมกลับมาแทน)
// excludeId = ไม่นับตัวเอง (ตอนแก้ชื่อ) · ว่าง = นับทุกห้อง (ตอนเพิ่ม)
// เช็คในโค้ด ไม่มี unique index: admin เพิ่มห้องชื่อเดียวกันพร้อมกันพอดีจะได้ซ้ำ ซึ่งแทบไม่เกิด
func (r *repository) ExistsName(ctx context.Context, branchId, name, excludeId string) (bool, error) {
	q := r.db.WithContext(ctx).Model(&models.Room{}).
		Where("branch_id = ? AND LOWER(room_name) = LOWER(?)", branchId, name)
	if excludeId != "" {
		q = q.Where("id <> ?", excludeId)
	}
	var count int64
	if err := q.Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}
