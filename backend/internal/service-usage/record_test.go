package serviceusage

import (
	"context"
	"testing"

	"backend/internal/currentuser"
	_package "backend/package"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ด่านในฐานข้อมูลทดสอบใน test/integration/service_usage_test.go

const (
	uuidA = "00000000-0000-0000-0000-00000000000a"
	uuidB = "00000000-0000-0000-0000-00000000000b"
	uuidC = "00000000-0000-0000-0000-00000000000c"
)

func dec(s string) *decimal.Decimal {
	d := decimal.RequireFromString(s)
	return &d
}

func validReq() RecordUsageRequest {
	return RecordUsageRequest{OrderItemID: uuidA, RequestID: uuidB, CommissionMode: ModeEach,
		Staff: []RecordStaffInput{{EmployeeID: uuidC}}}
}

func appCode(t *testing.T, err error) string {
	t.Helper()
	require.Error(t, err)
	appErr, ok := err.(*_package.AppError)
	require.True(t, ok, "ต้องเป็น AppError: %v", err)
	return appErr.Code
}

// admin → 403 ก่อนแตะ repository (repo = nil ถ้าแตะจะ panic)
func TestRecordUsage_AdminForbidden(t *testing.T) {
	svc := NewService(nil)
	_, err := svc.RecordUsage(context.Background(), &currentuser.CurrentUser{ID: "a", Role: "admin"}, validReq())
	assert.Equal(t, _package.CodeForbidden, appCode(t, err))
}

func TestValidateRecord(t *testing.T) {
	staff := func(ids ...string) []RecordStaffInput {
		out := []RecordStaffInput{}
		for _, id := range ids {
			out = append(out, RecordStaffInput{EmployeeID: id})
		}
		return out
	}
	cases := map[string]func(r *RecordUsageRequest){
		"order_item_id ผิด": func(r *RecordUsageRequest) { r.OrderItemID = "x" },
		"request_id ผิด":    func(r *RecordUsageRequest) { r.RequestID = "" },
		"mode ผิด":          func(r *RecordUsageRequest) { r.CommissionMode = "half" },
		"ไม่มี staff":       func(r *RecordUsageRequest) { r.Staff = nil },
		"staff เกิน 5": func(r *RecordUsageRequest) {
			r.Staff = staff(uuidA, uuidB, uuidC, "00000000-0000-0000-0000-000000000001", "00000000-0000-0000-0000-000000000002", "00000000-0000-0000-0000-000000000003")
		},
		"staff ซ้ำ":               func(r *RecordUsageRequest) { r.Staff = staff(uuidC, uuidC) },
		"employee_id ผิด":         func(r *RecordUsageRequest) { r.Staff = staff("nope") },
		"each ส่ง commission":     func(r *RecordUsageRequest) { r.Staff[0].Commission = dec("10") },
		"custom ไม่มี commission": func(r *RecordUsageRequest) { r.CommissionMode = ModeCustom },
		"custom ติดลบ": func(r *RecordUsageRequest) {
			r.CommissionMode = ModeCustom
			r.Staff[0].Commission = dec("-1")
		},
		"custom ทศนิยม 3 ตำแหน่ง": func(r *RecordUsageRequest) {
			r.CommissionMode = ModeCustom
			r.Staff[0].Commission = dec("1.005")
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			r := validReq()
			mutate(&r)
			assert.Equal(t, _package.CodeValidation, appCode(t, validateRecord(r)))
		})
	}
	require.NoError(t, validateRecord(validReq()))
}

func TestValidateRecord_StaffIndexInMessage(t *testing.T) {
	r := validReq()
	r.Staff = append(r.Staff, RecordStaffInput{EmployeeID: "bad"})
	err := validateRecord(r)
	require.Error(t, err)
	assert.Contains(t, err.(*_package.AppError).Detail, "staff[1]:")
}

func TestComputeCommissions(t *testing.T) {
	three := []RecordStaffInput{{}, {}, {}}
	got, err := computeCommissions(ModeSplit, three, decimal.NewFromInt(100))
	require.NoError(t, err)
	assert.Equal(t, []string{"33.34", "33.33", "33.33"}, []string{got[0].StringFixed(2), got[1].StringFixed(2), got[2].StringFixed(2)})

	got, err = computeCommissions(ModeEach, three[:2], decimal.NewFromInt(100))
	require.NoError(t, err)
	assert.True(t, got[0].Equal(decimal.NewFromInt(100)) && got[1].Equal(decimal.NewFromInt(100)))

	_, err = computeCommissions(ModeCustom, []RecordStaffInput{{Commission: dec("30")}, {Commission: dec("60")}}, decimal.NewFromInt(100))
	assert.Equal(t, _package.CodeValidation, appCode(t, err))
}
