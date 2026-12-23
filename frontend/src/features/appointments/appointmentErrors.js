import { readApiError } from '../../utils/apiError'

// Backend details (internal/appointment) → which part of the booking form + a Thai message
const FIELD_RULES = [
  [/^room is already booked/, 'time', 'ห้องนี้มีคิวในช่วงเวลานี้แล้ว — เลือกเวลาอื่นหรือห้องอื่น'],
  [/^end_at must be in the future/, 'time', 'เวลานี้ผ่านไปแล้ว — เลือกเวลาใหม่'],
  [/^(start_at|end_at|an appointment can be)/, 'time', 'เวลาไม่ถูกต้อง — เลือกเวลาใหม่'],
  [/^room is not active/, 'room', 'ห้องนี้ถูกปิดใช้แล้ว — เลือกห้องอื่น'],
  [/^room/, 'room', 'ไม่พบห้องนี้ในสาขา — ลองโหลดหน้าใหม่'],
  [/^customer/, 'customer', 'ไม่พบลูกค้าคนนี้แล้ว — เลือกลูกค้าใหม่'],
  [/^staff_ids\[\d+\]: employee is not active/, 'staff', 'มีพนักงานที่ลาออกแล้ว — เอาออกแล้วลองใหม่'],
  [/^staff_ids/, 'staff', 'รายชื่อพนักงานไม่ถูกต้อง — ลองโหลดหน้าใหม่'],
  [/^note/, 'note', 'หมายเหตุยาวเกินไป'],
]

// PATCH / DELETE error of an existing appointment → same shape as mapBookingError, plus
// stale = the appointment on screen is out of date (closed or deleted by someone else): reload the day
export function mapChangeError(error) {
  const { status, detail } = readApiError(error)
  if (status === 404) return { field: null, message: 'ไม่พบคิวนี้แล้ว — อาจถูกลบไปก่อนหน้า', stale: true }
  if (/^only booked appointments/.test(detail)) {
    return { field: null, message: 'คิวนี้ถูกบันทึกว่ามาแล้ว ไม่มา หรือยกเลิกไปแล้ว — แก้ไม่ได้อีก', stale: true }
  }
  return mapBookingError(error, 'บันทึกไม่สำเร็จ กรุณาลองใหม่อีกครั้ง')
}

// POST /appointments error → { field: 'customer' | 'room' | 'time' | 'staff' | 'note' | null, message }
export function mapBookingError(error, fallback = 'จองคิวไม่สำเร็จ กรุณาลองใหม่อีกครั้ง') {
  const { status, detail } = readApiError(error)
  if (status === 403) return { field: null, message: 'จองและแก้คิวได้เฉพาะบัญชีสาขา' }
  if (!status) return { field: null, message: 'เชื่อมต่อเซิร์ฟเวอร์ไม่ได้ — ตรวจอินเทอร์เน็ตแล้วลองใหม่' }
  for (const [pattern, field, message] of FIELD_RULES) {
    if (pattern.test(detail)) return { field, message }
  }
  return { field: null, message: fallback }
}
