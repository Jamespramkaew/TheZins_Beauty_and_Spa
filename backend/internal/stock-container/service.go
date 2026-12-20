package stockcontainer

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"backend/internal/branch"
	"backend/internal/currentuser"
	"backend/internal/employee"
	"backend/internal/models"
	"backend/internal/stock"
	_package "backend/package"
)

var errBranchRequired = _package.NewAppError(
	"Branch is required",
	_package.CodeForbidden,
	"Your account is not linked to a branch",
)

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// เหตุผลที่ปิดได้ ตรงกับ CHECK constraint ของ stock_containers
var validCloseReasons = map[string]bool{"finished": true, "damaged": true, "expired": true}

type Service interface {
	OpenContainer(ctx context.Context, user *currentuser.CurrentUser, stockId string, data OpenContainerRequest) (OpenContainerResponse, error)
	CloseContainer(ctx context.Context, user *currentuser.CurrentUser, containerId string, data CloseContainerRequest) (models.StockContainer, error)
}

type service struct {
	repository         Repository
	stockRepository    stock.Repository
	branchRepository   branch.Repository
	employeeRepository employee.Repository
}

func NewService(repository Repository, stockRepository stock.Repository, branchRepository branch.Repository, employeeRepository employee.Repository) Service {
	return &service{
		repository:         repository,
		stockRepository:    stockRepository,
		branchRepository:   branchRepository,
		employeeRepository: employeeRepository,
	}
}

// OpenContainer เปิดกระปุกใหม่ 1 ใบ ตัดของที่ยังไม่เปิดออก 1 ชิ้น
// admin: ต้องส่ง branch_id · บัญชีอื่น: ถูกบังคับเป็นสาขาของตัวเองเสมอ (ไม่สนค่า branch_id ที่ส่งมา)
func (s *service) OpenContainer(ctx context.Context, user *currentuser.CurrentUser, stockId string, data OpenContainerRequest) (OpenContainerResponse, error) {
	var empty OpenContainerResponse

	if err := checkRequiredUUID("stock_id", stockId); err != nil {
		return empty, err
	}
	employeeId := strings.TrimSpace(data.EmployeeID)
	if err := checkRequiredUUID("employee_id", employeeId); err != nil {
		return empty, err
	}

	var branchId string
	if user.Role == "admin" {
		branchId = strings.TrimSpace(data.BranchID)
		if err := checkRequiredUUID("branch_id", branchId); err != nil {
			return empty, err
		}
	} else {
		if user.BranchID == nil || *user.BranchID == "" {
			return empty, errBranchRequired
		}
		branchId = *user.BranchID
	}

	foundStock, err := s.stockRepository.FindStockById(ctx, stockId) // ไม่รวมสินค้าที่ถูก soft delete
	if err != nil {
		return empty, err
	}
	if foundStock == nil {
		return empty, invalid("stock_id not found")
	}
	if !foundStock.IsActive {
		return empty, invalid("stock is not active")
	}
	// ของที่ใช้ได้ครั้งเดียวตัดสต็อกแบบ use ตอนใช้บริการ ไม่มีการเปิดกระปุก
	if foundStock.UsesPerUnit <= 1 {
		return empty, invalid("stock is single-use and cannot be opened as a container")
	}

	foundBranch, err := s.branchRepository.FindBranchById(ctx, branchId)
	if err != nil {
		return empty, err
	}
	if foundBranch == nil {
		return empty, invalid("branch_id not found")
	}
	if !foundBranch.IsActive {
		return empty, invalid("branch is not active")
	}

	foundEmployee, err := s.employeeRepository.FindEmployeeById(ctx, employeeId)
	if err != nil {
		return empty, err
	}
	if foundEmployee == nil {
		return empty, invalid("employee_id not found")
	}
	if !foundEmployee.IsActive {
		return empty, invalid("employee is not active")
	}
	if foundEmployee.BranchID != branchId {
		return empty, invalid("employee does not belong to this branch")
	}

	container, otherOpen, err := s.repository.OpenContainer(ctx, stockId, branchId, employeeId)
	if err != nil {
		return empty, err
	}
	return OpenContainerResponse{Container: container, OtherOpenCount: otherOpen}, nil
}

// CloseContainer ปิดกระปุกที่เปิดอยู่
// admin: ปิดได้ทุกสาขา · บัญชีอื่น: เฉพาะกระปุกของสาขาตัวเอง
func (s *service) CloseContainer(ctx context.Context, user *currentuser.CurrentUser, containerId string, data CloseContainerRequest) (models.StockContainer, error) {
	var empty models.StockContainer

	if err := checkRequiredUUID("container_id", containerId); err != nil {
		return empty, err
	}
	reason := strings.ToLower(strings.TrimSpace(data.CloseReason))
	if !validCloseReasons[reason] {
		return empty, invalid("close_reason must be one of: finished, damaged, expired")
	}

	var branchId string // ว่าง = ทุกสาขา
	if user.Role != "admin" {
		if user.BranchID == nil || *user.BranchID == "" {
			return empty, errBranchRequired
		}
		branchId = *user.BranchID
	}

	return s.repository.CloseContainer(ctx, containerId, branchId, reason)
}

func invalid(format string, args ...any) error {
	return _package.NewAppError("Invalid request", _package.CodeValidation, fmt.Sprintf(format, args...))
}

func checkRequiredUUID(name, v string) error {
	if v == "" {
		return invalid("%s is required", name)
	}
	if !uuidPattern.MatchString(v) {
		return invalid("%s must be a valid UUID", name)
	}
	return nil
}
