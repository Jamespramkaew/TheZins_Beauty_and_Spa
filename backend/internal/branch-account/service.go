package branchaccount

import (
	"context"
	"fmt"
	"regexp"
	"unicode/utf8"

	_package "backend/package"

	"golang.org/x/crypto/bcrypt"
)

const (
	minPasswordChars = 8  // อย่างน้อย 8 ตัวอักษร (นับตัวอักษร ไม่ใช่ byte)
	maxPasswordBytes = 72 // bcrypt ใช้ได้สูงสุด 72 byte (ภาษาไทย 1 ตัว = 3 byte)
)

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

var ErrNotFound = _package.NewAppError("Branch account not found", _package.CodeNotFound, "")

type Service interface {
	List(ctx context.Context) ([]BranchAccount, error)
	ResetPassword(ctx context.Context, id, newPassword string) error
}

type service struct {
	repository Repository
}

func NewService(repository Repository) Service {
	return &service{repository: repository}
}

func invalid(format string, args ...any) error {
	return _package.NewAppError("Invalid request", _package.CodeValidation, fmt.Sprintf(format, args...))
}

func (s *service) List(ctx context.Context) ([]BranchAccount, error) {
	users, err := s.repository.ListBranchAccounts(ctx)
	if err != nil {
		return nil, err
	}
	accounts := make([]BranchAccount, 0, len(users))
	for _, u := range users {
		a := BranchAccount{ID: u.ID, Username: u.Username}
		if u.Branch != nil {
			a.Branch = BranchInfo{ID: u.Branch.ID, Code: u.Branch.Code, Name: u.Branch.Name, IsActive: u.Branch.IsActive}
		}
		accounts = append(accounts, a)
	}
	return accounts, nil
}

// ResetPassword ตั้งรหัสผ่านใหม่ให้บัญชีสาขา (admin เท่านั้น ด่านอยู่ที่ route)
// ไม่ต้องรู้รหัสเดิม · ไม่ trim (ช่องว่างหัวท้ายเป็นส่วนหนึ่งของรหัส)
func (s *service) ResetPassword(ctx context.Context, id, newPassword string) error {
	if !uuidPattern.MatchString(id) {
		return invalid("id must be a UUID")
	}
	if newPassword == "" {
		return invalid("new_password is required")
	}
	if utf8.RuneCountInString(newPassword) < minPasswordChars {
		return invalid("new_password must be at least %d characters", minPasswordChars)
	}
	if len(newPassword) > maxPasswordBytes {
		return invalid("new_password must be at most %d bytes", maxPasswordBytes)
	}

	user, err := s.repository.FindBranchAccount(ctx, id)
	if err != nil {
		return err
	}
	if user == nil {
		return ErrNotFound // ไม่มีบัญชีนี้ หรือเป็นบัญชี admin
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hash new password: %w", err)
	}
	return s.repository.UpdatePassword(ctx, user.ID, string(hash))
}
