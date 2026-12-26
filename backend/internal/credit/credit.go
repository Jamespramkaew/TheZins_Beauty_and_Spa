// Package credit คิดตัวเลขของวงเงิน 1 ก้อน (สูตรเดียวใช้ทุกกรณี · #61)
// ไม่แตะ DB: รับตัวเลขที่รวมมาแล้ว คืนสถานะและยอดที่ใช้ได้ · ทุกตัวเลขคิดสดจากประวัติ ไม่เก็บยอดคงเหลือ
package credit

import "github.com/shopspring/decimal"

// สถานะของวงเงิน
const (
	StatusBelowDeposit = 1 // ① จ่ายรวมยังไม่ถึงมัดจำ → ยังใช้ไม่ได้
	StatusPartial      = 2 // ② ถึงมัดจำแล้ว ยังไม่ครบยอดตั้งต้น → ใช้ได้ไม่เกินยอดที่จ่าย
	StatusFull         = 3 // ③ ครบยอดตั้งต้น → ใช้ได้เต็มวงเงิน
)

// Terms = เงื่อนไขที่ตกลงกัน
type Terms struct {
	DepositMin   decimal.Decimal // มัดจำขั้นต่ำ (ยอดจ่ายรวม)
	PackagePrice decimal.Decimal // ยอดตั้งต้น
	CreditAmount decimal.Decimal // วงเงินเมื่อจ่ายครบ
}

// Summary = ตัวเลขที่คำนวณได้ (ส่งให้หน้าเว็บตรง ๆ)
type Summary struct {
	CarryOver   decimal.Decimal `json:"carry_over"` // ยกมาจากบิลเดิม
	Payments    decimal.Decimal `json:"payments"`   // เงินที่จ่ายเข้าบิลวงเงิน
	Paid        decimal.Decimal `json:"paid"`       // จ่ายจริงรวม = ยกมา + จ่ายเข้า
	Used        decimal.Decimal `json:"used"`       // ใช้ไปแล้ว
	Status      int             `json:"status"`     // 1 / 2 / 3
	Limit       decimal.Decimal `json:"limit"`      // เพดานตอนนี้
	Available   decimal.Decimal `json:"available"`  // ใช้ได้อีก
	Over        decimal.Decimal `json:"over"`       // ใช้เกินเพดานอยู่ (> 0 = ระงับใช้)
	Surplus     decimal.Decimal `json:"surplus"`    // จ่ายเกินยอดตั้งต้น (เลขสีส้ม)
	ToDeposit   decimal.Decimal `json:"to_deposit"` // ต้องจ่ายอีกเท่าไหร่ถึงมัดจำ
	ToPackage   decimal.Decimal `json:"to_package"` // ต้องจ่ายอีกเท่าไหร่ถึงยอดตั้งต้น
	DepositMin  decimal.Decimal `json:"deposit_min"`
	Package     decimal.Decimal `json:"package_price"`
	CreditLimit decimal.Decimal `json:"credit_amount"`
}

// Compute สูตรเดียว:
//
//	paid = carry_over + payments
//	limit: paid < มัดจำ → 0 · paid < ยอดตั้งต้น → paid · ไม่งั้น → วงเงิน
//	available = max(0, limit − used) · over = max(0, used − limit) · surplus = max(0, paid − ยอดตั้งต้น)
func Compute(t Terms, carryOver, payments, used decimal.Decimal) Summary {
	paid := carryOver.Add(payments)
	s := Summary{
		CarryOver: carryOver, Payments: payments, Paid: paid, Used: used,
		DepositMin: t.DepositMin, Package: t.PackagePrice, CreditLimit: t.CreditAmount,
	}
	switch {
	case paid.LessThan(t.DepositMin):
		s.Status, s.Limit = StatusBelowDeposit, decimal.Zero
	case paid.LessThan(t.PackagePrice):
		s.Status, s.Limit = StatusPartial, paid
	default:
		s.Status, s.Limit = StatusFull, t.CreditAmount
	}
	s.Available = positive(s.Limit.Sub(used))
	s.Over = positive(used.Sub(s.Limit))
	s.Surplus = positive(paid.Sub(t.PackagePrice))
	s.ToDeposit = positive(t.DepositMin.Sub(paid))
	s.ToPackage = positive(t.PackagePrice.Sub(paid))
	return s
}

// ValidateTerms กติกาเงื่อนไข: มัดจำ > 0 · มัดจำ ≤ ยอดตั้งต้น · ยอดตั้งต้น ≤ วงเงิน · ยอดตั้งต้น ≥ ยกมา
// (ยอดตั้งต้นต่ำกว่ายอดที่จ่ายจริงได้ → ส่วนเกินเป็น surplus แต่ต่ำกว่ายกมาไม่ได้ ยอดบิลจะติดลบ)
// คืนข้อความภาษาอังกฤษแบบ error อื่นของระบบ · "" = ผ่าน
func ValidateTerms(t Terms, carryOver decimal.Decimal) string {
	switch {
	case !isMoney(t.DepositMin) || !isMoney(t.PackagePrice) || !isMoney(t.CreditAmount):
		return "amounts must have at most 2 decimals"
	case !t.DepositMin.IsPositive():
		return "deposit_min must be more than 0"
	case t.DepositMin.GreaterThan(t.PackagePrice):
		return "deposit_min must not exceed package_price"
	case t.PackagePrice.GreaterThan(t.CreditAmount):
		return "package_price must not exceed credit_amount"
	case t.PackagePrice.LessThan(carryOver):
		return "package_price must not be less than carry_over " + carryOver.StringFixed(2)
	}
	return ""
}

func positive(d decimal.Decimal) decimal.Decimal {
	if d.IsNegative() {
		return decimal.Zero
	}
	return d
}

func isMoney(d decimal.Decimal) bool { return d.Equal(d.Round(2)) }
