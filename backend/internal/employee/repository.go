package employee

import (
	"context"
	"errors"

	"backend/internal/models"

	"gorm.io/gorm"
)

type Repository interface {
	FindEmployeeById(ctx context.Context, id string) (*models.Employee, error)
	ListEmployees(ctx context.Context, f ListFilter) ([]models.Employee, error)
	CreateEmployee(ctx context.Context, e *models.Employee) error
	UpdateEmployee(ctx context.Context, id string, fields map[string]any) error
	ExistsActiveName(ctx context.Context, branchId, name, excludeId string) (bool, error)
}

type repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) Repository {
	return &repository{db: db}
}

// FindEmployeeById ค้นหาพนักงานตาม ID
// ไม่เจอ = (nil, nil) เหมือน stock.FindStockById ผู้เรียกต้องเช็ค nil เอง
// คืนพนักงานที่ไม่ active ด้วย ผู้เรียกต้องเช็ค IsActive และ BranchID เอง
// (เช่น stock-log ต้องเป็นพนักงาน active ของสาขาเดียวกับแถว log)
func (r *repository) FindEmployeeById(ctx context.Context, id string) (*models.Employee, error) {
	var employee models.Employee
	err := r.db.WithContext(ctx).Where("id = ?", id).First(&employee).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &employee, nil
}

// ListFilter ตัวกรองของ ListEmployees (service เป็นคนตัดสินว่าใครกรองอะไรได้)
type ListFilter struct {
	BranchID string // ว่าง = ทุกสาขา
	Active   *bool  // nil = ทั้งที่ใช้งานและปิดใช้งาน
}

// ListEmployees คืนพนักงานตามตัวกรอง พร้อมสาขา (รวมสาขาที่ปิดแล้ว) เรียงตามชื่อ
func (r *repository) ListEmployees(ctx context.Context, f ListFilter) ([]models.Employee, error) {
	employees := []models.Employee{}
	q := r.db.WithContext(ctx).Preload("Branch")
	if f.Active != nil {
		q = q.Where("is_active = ?", *f.Active)
	}
	if f.BranchID != "" {
		q = q.Where("branch_id = ?", f.BranchID)
	}
	if err := q.Order("name ASC, id ASC").Find(&employees).Error; err != nil {
		return nil, err
	}
	return employees, nil
}

// CreateEmployee บันทึกพนักงานใหม่ (e.ID / e.CreatedAt ถูกเติมหลังบันทึก)
func (r *repository) CreateEmployee(ctx context.Context, e *models.Employee) error {
	return r.db.WithContext(ctx).Create(e).Error
}

// UpdateEmployee แก้เฉพาะคอลัมน์ใน fields (ใช้ map เพื่อให้ตั้ง is_active = false ได้ struct จะข้ามค่า false)
func (r *repository) UpdateEmployee(ctx context.Context, id string, fields map[string]any) error {
	return r.db.WithContext(ctx).Model(&models.Employee{}).Where("id = ?", id).Updates(fields).Error
}

// ExistsActiveName มีพนักงาน active ชื่อนี้ในสาขานี้แล้วหรือยัง (ไม่สนตัวพิมพ์เล็ก/ใหญ่)
// excludeId = ไม่นับตัวเอง (ตอนแก้) · ว่าง = นับทุกคน (ตอนเพิ่ม)
func (r *repository) ExistsActiveName(ctx context.Context, branchId, name, excludeId string) (bool, error) {
	q := r.db.WithContext(ctx).Model(&models.Employee{}).
		Where("branch_id = ? AND is_active = TRUE AND LOWER(name) = LOWER(?)", branchId, name)
	if excludeId != "" {
		q = q.Where("id <> ?", excludeId)
	}
	var count int64
	if err := q.Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}
