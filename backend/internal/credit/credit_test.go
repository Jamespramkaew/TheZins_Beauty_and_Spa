package credit

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
)

func d(v int64) decimal.Decimal { return decimal.NewFromInt(v) }

func terms(dep, pkg, cr int64) Terms {
	return Terms{DepositMin: d(dep), PackagePrice: d(pkg), CreditAmount: d(cr)}
}

// ทุกแถวจากตาราง "ตรวจสูตร" ใน งาน-11 ส่วนที่ 2 (ตัวอย่างที่ตกลงกับร้าน)
func TestCompute_AgreedExamples(t *testing.T) {
	cases := []struct {
		name                          string
		t                             Terms
		carry, payments, used         int64
		status                        int
		available, over, surplus, toD int64
	}{
		{"บิลเดิมยังไม่จ่าย ยกมา 0 จ่าย 20,000", terms(20000, 50000, 100000), 0, 20000, 0, StatusPartial, 20000, 0, 0, 0},
		{"จ่าย 10,000 ยังไม่ใช้ จ่ายเพิ่ม 10,000", terms(20000, 50000, 100000), 10000, 10000, 0, StatusPartial, 20000, 0, 0, 0},
		{"ใช้ 3 ครั้ง ยกมา 7,000 จ่าย 13,000", terms(20000, 50000, 100000), 7000, 13000, 0, StatusPartial, 20000, 0, 0, 0},
		{"ยกมา 7,000 ยังไม่จ่าย → ต้องจ่าย 13,000", terms(20000, 50000, 100000), 7000, 0, 0, StatusBelowDeposit, 0, 0, 0, 13000},
		{"ใช้ 2,500 แล้วผ่อน 10,000", terms(20000, 50000, 100000), 7000, 23000, 2500, StatusPartial, 27500, 0, 0, 0},
		{"ผ่อนครบ 50,000", terms(20000, 50000, 100000), 7000, 43000, 2500, StatusFull, 97500, 0, 0, 0},
		{"ใช้ 70,000 แล้วแก้เป็น 60k/120k", terms(20000, 60000, 120000), 0, 50000, 70000, StatusPartial, 0, 20000, 0, 0},
		{"…จ่ายเพิ่ม 10,000 ครบ 60,000", terms(20000, 60000, 120000), 0, 60000, 70000, StatusFull, 50000, 0, 0, 0},
		{"จ่าย 30,000 ลดตั้งต้นเป็น 25,000 → ส้ม +5,000", terms(20000, 25000, 100000), 0, 30000, 0, StatusFull, 100000, 0, 5000, 0},
		{"แก้มัดจำเป็น 30,000 จ่ายมา 25,000", terms(30000, 50000, 100000), 0, 25000, 0, StatusBelowDeposit, 0, 0, 0, 5000},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := Compute(c.t, d(c.carry), d(c.payments), d(c.used))
			assert.Equal(t, c.status, s.Status)
			assert.True(t, s.Available.Equal(d(c.available)), "available %s", s.Available)
			assert.True(t, s.Over.Equal(d(c.over)), "over %s", s.Over)
			assert.True(t, s.Surplus.Equal(d(c.surplus)), "surplus %s", s.Surplus)
			assert.True(t, s.ToDeposit.Equal(d(c.toD)), "to_deposit %s", s.ToDeposit)
			assert.True(t, s.Paid.Equal(d(c.carry+c.payments)))
		})
	}
}

func TestValidateTerms(t *testing.T) {
	assert.Empty(t, ValidateTerms(terms(20000, 50000, 100000), d(7000)))
	assert.Empty(t, ValidateTerms(terms(50000, 50000, 50000), d(0)), "เท่ากันได้")
	assert.Contains(t, ValidateTerms(terms(0, 50000, 100000), d(0)), "deposit_min must be more than 0")
	assert.Contains(t, ValidateTerms(terms(60000, 50000, 100000), d(0)), "deposit_min must not exceed")
	assert.Contains(t, ValidateTerms(terms(20000, 150000, 100000), d(0)), "package_price must not exceed")
	assert.Contains(t, ValidateTerms(terms(1000, 5000, 100000), d(7000)), "carry_over")
	bad := terms(20000, 50000, 100000)
	bad.DepositMin = decimal.RequireFromString("20000.001")
	assert.Contains(t, ValidateTerms(bad, d(0)), "2 decimals")
}
