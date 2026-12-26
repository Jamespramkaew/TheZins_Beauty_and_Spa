package serviceusage

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"time"

	"backend/internal/currentuser"
	_package "backend/package"
)

var (
	errInvalidCustomerID = _package.NewAppError("Invalid request", _package.CodeValidation, "id must be a UUID")
	errCustomerNotFound  = _package.NewAppError("Customer not found", _package.CodeNotFound, "")
)

// bangkok = เวลาไทย แบบเดียวกับ internal/order/service.go ใช้หา "วันนี้"
var bangkok = time.FixedZone("Asia/Bangkok", 7*60*60)

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

type Service interface {
	ListCustomerCourses(ctx context.Context, customerID string) ([]CustomerCourse, error)
	ListCustomerUsages(ctx context.Context, customerID string, q ListUsagesQuery) ([]CourseUsage, _package.PageMeta, error)
	RecordUsage(ctx context.Context, user *currentuser.CurrentUser, req RecordUsageRequest) (UsageResult, error)
}

type service struct {
	repo Repository
}

func NewService(repo Repository) Service {
	return &service{repo: repo}
}

func (s *service) checkCustomer(ctx context.Context, customerID string) error {
	if !uuidPattern.MatchString(customerID) {
		return errInvalidCustomerID
	}
	ok, err := s.repo.CustomerExists(ctx, customerID)
	if err != nil {
		return fmt.Errorf("check customer: %w", err)
	}
	if !ok {
		return errCustomerNotFound
	}
	return nil
}

func (s *service) ListCustomerCourses(ctx context.Context, customerID string) ([]CustomerCourse, error) {
	if err := s.checkCustomer(ctx, customerID); err != nil {
		return nil, err
	}
	rows, err := s.repo.ListCustomerCourses(ctx, customerID)
	if err != nil {
		return nil, fmt.Errorf("list customer courses: %w", err)
	}

	today := time.Now().In(bangkok).Format(time.DateOnly)
	courses := make([]CustomerCourse, 0, len(rows))
	for _, r := range rows {
		courses = append(courses, buildCourse(r, today))
	}
	// ใช้ได้ก่อน ส่วนภายในกลุ่มคงลำดับจาก query (order_date ใหม่ก่อน)
	sort.SliceStable(courses, func(i, j int) bool { return courses[i].Usable && !courses[j].Usable })
	return courses, nil
}

// buildCourse คิดสถานะจากแถวดิบ today = "YYYY-MM-DD" ตามเวลาไทย
func buildCourse(r courseRow, today string) CustomerCourse {
	c := CustomerCourse{
		OrderItemID:       r.OrderItemID,
		OrderID:           r.OrderID,
		OrderNo:           r.OrderNo,
		OrderBranchID:     r.OrderBranchID,
		OrderDate:         r.OrderDate,
		CourseID:          r.CourseID,
		CourseName:        r.CourseName,
		TotalSession:      r.TotalSession,
		Used:              r.Used,
		Remaining:         r.TotalSession - r.Used,
		ExpiresAt:         r.ExpiresAt,
		Outstanding:       r.Outstanding,
		UpgradedToOrderID: r.UpgradedTo,
	}
	// expires_at เป็น DATE ไม่มีเวลา: เทียบเป็นวันที่ วันที่ expires_at เองยังใช้ได้
	c.Expired = r.ExpiresAt != nil && r.ExpiresAt.Format(time.DateOnly) < today

	switch {
	case r.UpgradedTo != nil:
		c.Reason = ReasonUpgraded
	case c.Expired:
		c.Reason = ReasonExpired
	case c.Remaining <= 0:
		c.Reason = ReasonUsedUp
	case c.Outstanding.IsPositive():
		c.Reason = ReasonUnpaid
	}
	c.Usable = c.Reason == ""
	return c
}

func (s *service) ListCustomerUsages(ctx context.Context, customerID string, q ListUsagesQuery) ([]CourseUsage, _package.PageMeta, error) {
	if !uuidPattern.MatchString(customerID) {
		return nil, _package.PageMeta{}, errInvalidCustomerID
	}
	page, pageSize, err := _package.ParsePaging(q.Page, q.PageSize)
	if err != nil {
		return nil, _package.PageMeta{}, err
	}
	if err := s.checkCustomer(ctx, customerID); err != nil {
		return nil, _package.PageMeta{}, err
	}

	rows, total, err := s.repo.ListCustomerUsages(ctx, customerID, page, pageSize)
	if err != nil {
		return nil, _package.PageMeta{}, fmt.Errorf("list customer usages: %w", err)
	}

	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.UsageID
	}
	staffRows, err := s.repo.ListUsageStaff(ctx, ids)
	if err != nil {
		return nil, _package.PageMeta{}, fmt.Errorf("list usage staff: %w", err)
	}
	staffByUsage := map[string][]UsageStaff{}
	for _, st := range staffRows {
		staffByUsage[st.UsageID] = append(staffByUsage[st.UsageID],
			UsageStaff{EmployeeID: st.EmployeeID, Name: st.Name, Commission: st.Commission})
	}

	usages := make([]CourseUsage, 0, len(rows))
	for _, r := range rows {
		staff := staffByUsage[r.UsageID]
		if staff == nil {
			staff = []UsageStaff{} // ส่ง [] ไม่ใช่ null
		}
		usages = append(usages, CourseUsage{
			UsageID:     r.UsageID,
			UsedAt:      r.UsedAt,
			OrderItemID: r.OrderItemID,
			CourseName:  r.CourseName,
			BranchID:    r.BranchID,
			BranchName:  r.BranchName,
			Staff:       staff,
			Note:        r.Note,
		})
	}
	return usages, _package.NewPageMeta(page, pageSize, total), nil
}
