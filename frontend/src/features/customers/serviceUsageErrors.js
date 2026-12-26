import { readApiError } from '../../utils/apiError'
import { formatBaht, formatNumber } from '../../utils/format'
import { toNumber } from '../../utils/number'

// Backend detail of POST /course-usages (record.go) → Thai text for the dialog
// staff[i] messages name the person, so the caller passes the selected names in order
const STAFF_RULES = [
  [/employee not found/, 'ไม่พบพนักงานคนนี้แล้ว'],
  [/employee is not active/, 'พนักงานคนนี้ถูกปิดใช้งานแล้ว'],
  [/employee is not in your branch/, 'พนักงานคนนี้ไม่ได้อยู่สาขานี้'],
  [/duplicate employee_id/, 'เลือกพนักงานซ้ำกัน'],
  [/employee_id must be a UUID/, 'พนักงานไม่ถูกต้อง — เลือกใหม่'],
  [/commission must be >= 0/, 'ค่ามือต้องไม่ติดลบ'],
  [/commission must have at most 2 decimal places/, 'ค่ามือมีทศนิยมได้ไม่เกิน 2 ตำแหน่ง'],
  [/commission is required/, 'กรุณากรอกค่ามือ'],
]

// No response at all (timeout / connection lost): the server may or may not have saved it
export const isUnknownResult = (error) => !error?.response

export const UNKNOWN_RESULT_MESSAGE = 'ไม่แน่ใจว่าบันทึกแล้วหรือยัง กด "ยืนยันซ้ำ" ได้ ระบบไม่ตัดซ้ำ'

// Returns a list of lines (insufficient stock can name several items)
export function mapRecordUsageError(error, staffNames = []) {
  if (isUnknownResult(error)) return [UNKNOWN_RESULT_MESSAGE]
  const { status, detail } = readApiError(error)

  if (status === 403) return ['บัญชีนี้บันทึกการใช้คอร์สไม่ได้ — ต้องใช้บัญชีสาขา']
  if (status === 404) return ['ไม่พบคอร์สนี้แล้ว — ปิดหน้าต่างแล้วโหลดใหม่']
  if (status === 409) return ['รหัสคำขอนี้ถูกใช้กับคอร์สอื่นแล้ว — ปิดหน้าต่างแล้วลองใหม่']

  if (/course expired/.test(detail)) return ['คอร์สนี้หมดอายุแล้ว']
  if (/no sessions left/.test(detail)) return ['คอร์สนี้ใช้ครบแล้ว']
  const unpaid = detail.match(/order not fully paid: outstanding ([\d.]+)/)
  if (unpaid) return [`บิลของคอร์สนี้ยังค้างชำระ ${formatBaht(toNumber(unpaid[1]))} — รับชำระให้ครบก่อน`]

  const total = detail.match(/commission total ([\d.]+) must equal course service_comm ([\d.]+)/)
  if (total) {
    return [`ค่ามือรวม ${formatBaht(toNumber(total[1]))} ต้องเท่ากับค่ามือของคอร์ส ${formatBaht(toNumber(total[2]))} — ค่ามือของคอร์สอาจถูกแก้ไป`]
  }

  const staff = detail.match(/staff\[(\d+)\]: (.+)/)
  if (staff) {
    const name = staffNames[Number(staff[1])] ?? `คนที่ ${Number(staff[1]) + 1}`
    const rule = STAFF_RULES.find(([pattern]) => pattern.test(staff[2]))
    return [`${name}: ${rule ? rule[1] : 'ข้อมูลไม่ถูกต้อง'}`]
  }
  if (/staff must have/.test(detail)) return ['เลือกพนักงาน 1–5 คน']

  // "insufficient stock: A available 0, requested 1; B available 1, requested 2"
  const short = detail.match(/insufficient stock: (.+)/)
  if (short) {
    const lines = short[1].split('; ').map((part) => {
      const item = part.match(/^(.+) available (-?\d+), requested (\d+)$/)
      return item
        ? `${item[1]} เหลือ ${formatNumber(Number(item[2]))} ต้องใช้ ${formatNumber(Number(item[3]))}`
        : part
    })
    return ['ของในสต็อกสาขานี้ไม่พอ:', ...lines]
  }
  if (/insufficient stock/.test(detail)) return ['ของในสต็อกสาขานี้ไม่พอ']

  return ['บันทึกไม่สำเร็จ กรุณาลองใหม่อีกครั้ง']
}
