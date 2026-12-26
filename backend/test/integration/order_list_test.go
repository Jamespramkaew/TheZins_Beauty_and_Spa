//go:build integration

package integration

import (
	"sort"
	"testing"
	"time"

	"backend/internal/models"
	"backend/internal/order"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// ---------- List กรองก่อนรวมยอด (#54) ----------

// listFixture บิลที่เทสต์สร้างเอง พร้อมยอดที่คาดไว้
type listFixture struct {
	id, branchID, customerID string
	date                     time.Time
	total, paid              decimal.Decimal
	hasItems                 bool
}

func (o listFixture) status() string {
	switch {
	case o.paid.GreaterThanOrEqual(o.total):
		return "paid"
	case o.paid.IsPositive():
		return "partial"
	default:
		return "unpaid"
	}
}

// mkListOrder บิล 1 ใบ: lines = ราคาต่อบรรทัด (qty 2 ทุกบรรทัด) · pays = ยอดจ่ายแต่ละงวด
func mkListOrder(t *testing.T, tx *gorm.DB, branchID, customerID, stockID string, date time.Time, lines []int64, pays []int64) listFixture {
	t.Helper()
	o := models.Order{OrderNo: "T" + tag(), CustomerID: customerID, BranchID: branchID, OrderDate: date}
	require.NoError(t, tx.Create(&o).Error)
	f := listFixture{id: o.ID, branchID: branchID, customerID: customerID, date: date, hasItems: len(lines) > 0}
	for i, price := range lines {
		item := models.OrderItem{OrderID: o.ID, LineNo: i + 1, ItemType: "stock", StockID: &stockID, Qty: 2, UnitPrice: decimal.NewFromInt(price)}
		require.NoError(t, tx.Create(&item).Error)
		f.total = f.total.Add(decimal.NewFromInt(price * 2))
	}
	for _, amount := range pays {
		p := models.Payment{OrderID: o.ID, Amount: decimal.NewFromInt(amount), Method: "cash"}
		require.NoError(t, tx.Create(&p).Error)
		f.paid = f.paid.Add(decimal.NewFromInt(amount))
	}
	return f
}

// บิล 2 สาขา × 2 ลูกค้า หลายวัน หลายสถานะ (รวมบิลไม่จ่าย บิลหลายบรรทัด บิลจ่ายหลายงวด และบิลไม่มีรายการ)
// ทุกตัวกรอง ทั้งมีและไม่มี status ต้องได้บิล ยอด ลำดับ และ total ตรงกับที่คำนวณเอง
func TestOrderRepo_List_FiltersBeforeTotals(t *testing.T) {
	tx := newTx(t)
	repo := order.NewRepository(tx)
	b1, b2 := mkBranch(t, tx), mkBranch(t, tx)
	c1, c2 := mkCustomer(t, tx), mkCustomer(t, tx)
	stock := mkStock(t, tx, uniqueName("itest-list-stock"))
	day := func(d int) time.Time { return time.Date(2001, 3, d, 0, 0, 0, 0, time.UTC) }

	var all []listFixture
	add := func(b, c string, d int, lines, pays []int64) {
		all = append(all, mkListOrder(t, tx, b, c, stock.ID, day(d), lines, pays))
	}
	add(b1.ID, c1.ID, 1, []int64{100}, []int64{200})             // paid
	add(b1.ID, c1.ID, 2, []int64{100, 50, 25}, nil)              // unpaid · 3 บรรทัด
	add(b1.ID, c2.ID, 2, []int64{300, 200}, []int64{100, 150})   // partial · จ่าย 2 งวด
	add(b1.ID, c2.ID, 3, []int64{100}, []int64{100, 100})        // paid พอดี 2 งวด
	add(b1.ID, c1.ID, 4, nil, nil)                               // ไม่มีรายการ: ไม่อยู่ในผลเลย (เหมือนของเดิม)
	add(b2.ID, c1.ID, 1, []int64{500, 500}, []int64{1})          // partial
	add(b2.ID, c2.ID, 3, []int64{80}, nil)                       // unpaid
	add(b2.ID, c1.ID, 3, []int64{40, 40, 40, 40}, []int64{1000}) // จ่ายเกิน = paid
	add(b2.ID, c2.ID, 5, []int64{10}, nil)                       // unpaid

	ptr := func(s string) *string { return &s }
	tptr := func(v time.Time) *time.Time { return &v }
	from, to := day(2), day(3)
	filters := map[string]order.ListFilter{
		"branch":          {BranchID: &b1.ID},
		"branch2":         {BranchID: &b2.ID},
		"customer":        {CustomerID: &c1.ID},
		"branch+customer": {BranchID: &b2.ID, CustomerID: &c2.ID},
		"from-to":         {From: &from, To: &to},
		"branch+from":     {BranchID: &b1.ID, From: &from},
		"to":              {To: tptr(day(2))},
		"none":            {},
	}
	statuses := []*string{nil, ptr("paid"), ptr("partial"), ptr("unpaid")}

	for name, base := range filters {
		for _, st := range statuses {
			f := base
			f.Status = st
			label := name + " status=" + map[bool]string{true: "-", false: ""}[st == nil]
			if st != nil {
				label += *st
			}

			var want []listFixture
			for _, o := range all {
				if !o.hasItems ||
					(f.BranchID != nil && o.branchID != *f.BranchID) ||
					(f.CustomerID != nil && o.customerID != *f.CustomerID) ||
					(f.From != nil && o.date.Before(*f.From)) ||
					(f.To != nil && o.date.After(*f.To)) ||
					(st != nil && o.status() != *st) {
					continue
				}
				want = append(want, o)
			}

			// "none" ไม่มีตัวกรองเลย (มี status อย่างเดียว = ใช้ query แบบเดิม) DB test มีบิลอื่นปนอยู่
			// จึงไล่ทุกหน้าแล้วตรวจเฉพาะบิลของเทสต์นี้ ส่วน total ตรวจกับจำนวนแถวทั้งหมดที่ได้
			t.Run(label, func(t *testing.T) {
				f.Page, f.PageSize = 1, 50
				var got []order.OrderRow
				var total int64
				for {
					rows, n, err := repo.List(ctx, f)
					require.NoError(t, err)
					total = n
					got = append(got, rows...)
					if len(rows) < f.PageSize {
						break
					}
					f.Page++
				}
				mine := map[string]listFixture{}
				for _, o := range all {
					mine[o.id] = o
				}
				var gotMine []order.OrderRow
				for _, r := range got {
					if _, ok := mine[r.ID]; ok {
						gotMine = append(gotMine, r)
					}
				}
				if len(gotMine) == len(got) {
					assert.EqualValues(t, len(want), total, "meta.total")
				}
				assert.EqualValues(t, len(got), total, "total ต้องเท่ากับจำนวนแถวที่ได้จากทุกหน้า")

				sort.SliceStable(want, func(i, j int) bool { return want[i].date.After(want[j].date) })
				require.Len(t, gotMine, len(want), "จำนวนบิล")
				for i, r := range gotMine {
					w := mine[r.ID]
					assert.True(t, w.total.Equal(r.Total), "total ของบิล %d: want %s got %s", i, w.total, r.Total)
					assert.True(t, w.paid.Equal(r.Paid), "paid ของบิล %d: want %s got %s", i, w.paid, r.Paid)
					assert.True(t, want[i].date.Equal(r.OrderDate.UTC()), "ลำดับวันของแถว %d", i)
					assert.Contains(t, idsOf(want), r.ID)
				}
				for i := 1; i < len(got); i++ {
					a, b := got[i-1], got[i]
					ordered := a.OrderDate.After(b.OrderDate) || (a.OrderDate.Equal(b.OrderDate) && a.OrderNo > b.OrderNo)
					assert.True(t, ordered, "ต้องเรียง order_date DESC, order_no DESC")
				}
			})
		}
	}
}

func idsOf(os []listFixture) []string {
	ids := make([]string, len(os))
	for i, o := range os {
		ids[i] = o.id
	}
	return ids
}
