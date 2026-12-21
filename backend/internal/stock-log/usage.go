package stocklog

import "gorm.io/gorm"

// UsageDeduction = การใช้คอร์ส 1 ครั้งที่ต้องตัดสต็อก
type UsageDeduction struct {
	UsageID    string // service_usages.id ต้องบันทึกแถวนี้ใน tx เดียวกันก่อนเรียก (stock_logs.usage_id มี FK)
	CourseID   string // คอร์สที่ใช้จริง: ปกติ = order_items.course_id · VIP = service_usages.course_id
	BranchID   string // สาขาที่ใช้บริการ ตัดสต็อกจากสาขานี้
	EmployeeID string // พนักงานคนแรกที่ถูกเลือก ผู้เรียกต้องตรวจแล้วว่า active และอยู่สาขานี้
}

// ContainerWarning = ของแบบกระปุก (uses_per_unit > 1) ที่คอร์สใช้ แต่สาขานี้ไม่มีใบที่เปิดอยู่
// ไม่ใช่ error การใช้คอร์สสำเร็จแล้ว หน้าเว็บควรเตือนให้พนักงานเปิดกระปุก
type ContainerWarning struct {
	StockID   string `json:"stock_id"`
	StockName string `json:"stock_name"`
}

// UsageDeductor ตัดสต็อกตามสูตรของคอร์ส (course_items) เมื่อมีการใช้คอร์ส
// เป็น interface เพื่อให้ฝั่งใช้คอร์สใส่ตัวปลอมตอนทดสอบได้
//
// ลำดับที่ผู้เรียกต้องทำใน tx เดียวกัน ห้ามสลับ (ล็อกกลับลำดับกันอาจ deadlock):
//  1. ล็อก order_items ของลูกค้า (FOR UPDATE)
//  2. บันทึก service_usages
//  3. เรียก DeductForUsage ซึ่งล็อกแถวสินค้าเรียงตาม stock_id
type UsageDeductor interface {
	// DeductForUsage ทำงานใน tx ของผู้เรียก ไม่ commit หรือ rollback เอง
	// ได้ error = ผู้เรียกต้อง rollback ทั้ง tx
	//   - ของชิ้นเดียว (uses_per_unit = 1): ลง stock_logs ชนิด use จำนวน -use_qty
	//   - ของแบบกระปุก (uses_per_unit > 1): ไม่ตัด คืน ContainerWarning ถ้าสาขาไม่มีใบที่เปิดอยู่
	//   - คอร์สไม่ได้ผูกของไว้: สำเร็จ ไม่มีอะไรต้องตัด
	//   - สินค้าที่ถูกลบหรือปิดใช้งานแล้ว: ตัดตามปกติถ้ายอดพอ เพราะลูกค้าซื้อคอร์สไปแล้ว
	//   - ไม่มีคอร์สนี้ในระบบ: error
	//   - ของไม่พอ: ไม่ตัดเลยสักชิ้น คืน AppError (CodeValidation) ที่ Detail บอกครบทุกชิ้นที่ขาด เช่น
	//     "insufficient stock: แผ่นมาส์ก available 0, requested 1; สำลี available 1, requested 2"
	DeductForUsage(tx *gorm.DB, in UsageDeduction) ([]ContainerWarning, error)
}
