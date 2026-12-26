package employee

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"backend/internal/branch"
	"backend/internal/currentuser"
	"backend/internal/models"
	_package "backend/package"
)

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

const maxNameChars = 100 // employees.name varchar(100) นับเป็นตัวอักษร ไม่ใช่ byte

// validRoles ต้องตรงกับ chk_employees_role ในฐานข้อมูล (ไม่ตรวจ = ชน CHECK แล้วได้ 500)
var validRoles = map[string]bool{"consult": true, "manager": true, "TP": true}

type Service interface {
	ListEmployees(ctx context.Context, user *currentuser.CurrentUser, q ListEmployeesQuery) ([]EmployeeResponse, error)
	CreateEmployee(ctx context.Context, req CreateEmployeeRequest) (EmployeeResponse, error)
	UpdateEmployee(ctx context.Context, id string, req UpdateEmployeeRequest) (EmployeeResponse, error)
}

type service struct {
	repository       Repository
	branchRepository branch.Repository
}

func NewService(repository Repository, branchRepository branch.Repository) Service {
	return &service{repository: repository, branchRepository: branchRepository}
}

func invalid(format string, args ...any) error {
	return _package.NewAppError("Invalid request", _package.CodeValidation, fmt.Sprintf(format, args...))
}

func notFound(id string) error {
	return _package.NewAppError("Employee not found", _package.CodeNotFound,
		fmt.Sprintf("Employee with id '%s' not found", id))
}

func duplicateName(name string) error {
	return _package.NewAppError("Employee name already exists", _package.CodeConflict,
		fmt.Sprintf("An active employee named '%s' already exists in this branch", name))
}

// ListEmployees พนักงานเรียงตามชื่อ
// admin: เลือกสาขา (q.BranchID ว่าง = ทุกสาขา) และสถานะ (q.Active ว่าง = เฉพาะที่ใช้งาน) ได้
// บัญชีสาขา: ถูกบังคับเป็นพนักงาน active ของสาขาตัวเองเสมอ (ไม่สนค่าที่ส่งมา กันดูข้ามสาขา
// และกันพนักงานที่ปิดแล้วโผล่ในช่องเลือก)
func (s *service) ListEmployees(ctx context.Context, user *currentuser.CurrentUser, q ListEmployeesQuery) ([]EmployeeResponse, error) {
	activeOnly := true
	f := ListFilter{Active: &activeOnly}

	if user.Role == "admin" {
		f.BranchID = strings.TrimSpace(q.BranchID)
		if f.BranchID != "" && !uuidPattern.MatchString(f.BranchID) {
			return nil, invalid("branch_id must be a valid UUID")
		}
		active, err := parseActive(q.Active)
		if err != nil {
			return nil, err
		}
		f.Active = active
	} else {
		if user.BranchID == nil || *user.BranchID == "" {
			return nil, _package.NewAppError("Branch is required", _package.CodeForbidden, "Your account is not linked to a branch")
		}
		f.BranchID = *user.BranchID
	}

	employees, err := s.repository.ListEmployees(ctx, f)
	if err != nil {
		return nil, err
	}

	items := make([]EmployeeResponse, 0, len(employees))
	for _, e := range employees {
		items = append(items, toResponse(e))
	}
	return items, nil
}

// CreateEmployee เพิ่มพนักงาน (admin เท่านั้น ด่านอยู่ที่ route) · พนักงานใหม่ active เสมอ
func (s *service) CreateEmployee(ctx context.Context, req CreateEmployeeRequest) (EmployeeResponse, error) {
	var empty EmployeeResponse

	name, err := parseName(req.Name)
	if err != nil {
		return empty, err
	}
	role, err := parseRole(req.Role)
	if err != nil {
		return empty, err
	}
	b, err := s.openBranch(ctx, req.BranchID)
	if err != nil {
		return empty, err
	}

	exists, err := s.repository.ExistsActiveName(ctx, b.ID, name, "")
	if err != nil {
		return empty, err
	}
	if exists {
		return empty, duplicateName(name)
	}

	e := models.Employee{Name: name, Role: role, BranchID: b.ID, IsActive: true}
	if err := s.repository.CreateEmployee(ctx, &e); err != nil {
		return empty, err
	}
	e.Branch = b
	return toResponse(e), nil
}

// UpdateEmployee แก้ชื่อ / ตำแหน่ง / สาขา / สถานะ เฉพาะช่องที่ส่งมา (admin เท่านั้น ด่านอยู่ที่ route)
// ปิดใช้งาน = is_active false (ไม่ลบจริง ประวัติการขาย/สต็อกยังผูกกับพนักงานคนนี้)
func (s *service) UpdateEmployee(ctx context.Context, id string, req UpdateEmployeeRequest) (EmployeeResponse, error) {
	var empty EmployeeResponse

	if !uuidPattern.MatchString(id) {
		return empty, invalid("id must be a valid UUID")
	}
	if req.Name == nil && req.Role == nil && req.BranchID == nil && req.IsActive == nil {
		return empty, invalid("at least one of name, role, branch_id, is_active is required")
	}

	current, err := s.repository.FindEmployeeById(ctx, id)
	if err != nil {
		return empty, err
	}
	if current == nil {
		return empty, notFound(id)
	}

	// ค่าหลังแก้ (เริ่มจากค่าเดิม แล้วทับด้วยช่องที่ส่งมา) · fields = เฉพาะคอลัมน์ที่เปลี่ยนจริง
	next := *current
	fields := map[string]any{}

	if req.Name != nil {
		name, err := parseName(*req.Name)
		if err != nil {
			return empty, err
		}
		if name != current.Name {
			next.Name = name
			fields["name"] = name
		}
	}
	if req.Role != nil {
		role, err := parseRole(*req.Role)
		if err != nil {
			return empty, err
		}
		if role != current.Role {
			next.Role = role
			fields["role"] = role
		}
	}
	if req.BranchID != nil && !strings.EqualFold(strings.TrimSpace(*req.BranchID), current.BranchID) {
		// ย้ายสาขา: ปลายทางต้องเปิดใช้งาน · ส่งสาขาเดิมมา (ฟอร์มส่งทุกช่อง) = ไม่ตรวจ
		// พนักงานในสาขาที่ปิดไปแล้วจึงยังแก้ชื่อ/ตำแหน่ง/ปิดใช้งานได้
		b, err := s.openBranch(ctx, *req.BranchID)
		if err != nil {
			return empty, err
		}
		next.BranchID = b.ID
		fields["branch_id"] = b.ID
	}
	if req.IsActive != nil && *req.IsActive != current.IsActive {
		next.IsActive = *req.IsActive
		fields["is_active"] = *req.IsActive
	}

	// ชื่อซ้ำ: เช็กเฉพาะตอนที่ผลลัพธ์ active และชื่อ/สาขา/สถานะเปลี่ยน
	// ถ้า DB มีชื่อซ้ำอยู่ก่อนแล้ว การแก้แค่ตำแหน่งหรือปิดใช้งานต้องไม่โดน 409
	_, nameChanged := fields["name"]
	_, branchChanged := fields["branch_id"]
	reactivated := next.IsActive && !current.IsActive
	if next.IsActive && (nameChanged || branchChanged || reactivated) {
		exists, err := s.repository.ExistsActiveName(ctx, next.BranchID, next.Name, id)
		if err != nil {
			return empty, err
		}
		if exists {
			return empty, duplicateName(next.Name)
		}
	}

	if len(fields) > 0 {
		if err := s.repository.UpdateEmployee(ctx, id, fields); err != nil {
			return empty, err
		}
	}

	b, err := s.branchRepository.FindBranchById(ctx, next.BranchID)
	if err != nil {
		return empty, err
	}
	next.Branch = b
	return toResponse(next), nil
}

// openBranch ตรวจ branch_id: UUID + มีจริง + เปิดใช้งาน (ไม่ตรวจ = ชน FK แล้วได้ 500)
func (s *service) openBranch(ctx context.Context, raw string) (*models.Branch, error) {
	id := strings.TrimSpace(raw)
	if id == "" {
		return nil, invalid("branch_id is required")
	}
	if !uuidPattern.MatchString(id) {
		return nil, invalid("branch_id must be a valid UUID")
	}
	b, err := s.branchRepository.FindBranchById(ctx, id)
	if err != nil {
		return nil, err
	}
	if b == nil {
		return nil, invalid("branch not found")
	}
	if !b.IsActive {
		return nil, invalid("branch is not active")
	}
	return b, nil
}

// parseName ตัดช่องว่างหัวท้าย · ห้ามว่าง · ไม่เกิน 100 ตัวอักษร
func parseName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", invalid("name is required")
	}
	if utf8.RuneCountInString(name) > maxNameChars {
		return "", invalid("name must be at most %d characters", maxNameChars)
	}
	return name, nil
}

// parseRole ต้องเป็น consult / manager / TP ตรงตัว (ตัวพิมพ์ต้องตรงกับ CHECK ในฐานข้อมูล)
func parseRole(raw string) (string, error) {
	role := strings.TrimSpace(raw)
	if role == "" {
		return "", invalid("role is required")
	}
	if !validRoles[role] {
		return "", invalid("role must be one of: consult, manager, TP")
	}
	return role, nil
}

// parseActive แปลง ?active= เป็นตัวกรอง: ว่าง/true = ใช้งาน · false = ปิดใช้งาน · all = nil (ทั้งหมด)
// แบบเดียวกับ ?active= ของ GET /api/stock-logs/quantities
func parseActive(raw string) (*bool, error) {
	var active bool
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "true":
		active = true
	case "false":
		active = false
	case "all":
		return nil, nil
	default:
		return nil, invalid("active must be one of: true, false, all")
	}
	return &active, nil
}

func toResponse(e models.Employee) EmployeeResponse {
	r := EmployeeResponse{ID: e.ID, Name: e.Name, Role: e.Role, BranchID: e.BranchID, IsActive: e.IsActive}
	if e.Branch != nil {
		r.Branch = &BranchInfo{ID: e.Branch.ID, Code: e.Branch.Code, Name: e.Branch.Name, IsActive: e.Branch.IsActive}
	}
	return r
}
