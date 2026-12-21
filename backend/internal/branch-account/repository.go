package branchaccount

import (
	"context"
	"errors"

	"backend/internal/models"

	"gorm.io/gorm"
)

type Repository interface {
	ListBranchAccounts(ctx context.Context) ([]models.User, error)
	FindBranchAccount(ctx context.Context, id string) (*models.User, error)
	UpdatePassword(ctx context.Context, id, hash string) error
}

type repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) Repository {
	return &repository{db: db}
}

// ListBranchAccounts บัญชี role = branch ทุกบัญชี (รวมสาขาที่ปิดใช้งาน) พร้อมสาขา เรียงตามรหัสสาขา
func (r *repository) ListBranchAccounts(ctx context.Context) ([]models.User, error) {
	users := []models.User{}
	err := r.db.WithContext(ctx).
		Joins("JOIN branches AS b ON b.id = users.branch_id").
		Where("users.role = ?", "branch").
		Order("b.code, users.username").
		Preload("Branch").
		Find(&users).Error
	return users, err
}

// FindBranchAccount บัญชีสาขาตาม id ไม่เจอ หรือไม่ใช่ role branch (เช่น admin) = (nil, nil)
func (r *repository) FindBranchAccount(ctx context.Context, id string) (*models.User, error) {
	var user models.User
	err := r.db.WithContext(ctx).Where("id = ? AND role = ?", id, "branch").First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &user, nil
}

// UpdatePassword เปลี่ยนเฉพาะช่อง password ของแถวนั้น (ช่องอื่นไม่แตะ)
func (r *repository) UpdatePassword(ctx context.Context, id, hash string) error {
	return r.db.WithContext(ctx).Model(&models.User{}).Where("id = ?", id).Update("password", hash).Error
}
