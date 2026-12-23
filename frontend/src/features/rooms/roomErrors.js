import { readApiError } from '../../utils/apiError'
import { MAX_NAME_CHARS } from './roomUtils'

const NAME_TAKEN = 'สาขานี้มีห้องชื่อนี้แล้ว (นับห้องที่ปิดใช้ด้วย) — ใช้ชื่ออื่น หรือเปิดห้องเดิมกลับมาใช้'

// Backend detail (internal/room/service.go) → field + Thai message for the form
const FIELD_RULES = [
  [/^room_name is required/, 'room_name', 'กรุณากรอกชื่อห้อง'],
  [/^room_name must be at most/, 'room_name', `ชื่อห้องยาวได้ไม่เกิน ${MAX_NAME_CHARS} ตัวอักษร`],
  [/^branch is not active/, 'branch_id', 'สาขานี้ปิดใช้งานแล้ว — เลือกสาขาอื่น'],
  [/^branch not found/, 'branch_id', 'ไม่พบสาขานี้แล้ว — ลองโหลดหน้าใหม่'],
  [/^branch_id/, 'branch_id', 'กรุณาเลือกสาขา'],
]

// POST / PATCH (name) errors → { field, message } for react-hook-form, or { field: null, message } for the banner
export function mapRoomError(error) {
  const { status, detail } = readApiError(error)
  if (status === 409) return { field: 'room_name', message: NAME_TAKEN }
  if (status === 403) return { field: null, message: 'บัญชีนี้ไม่มีสิทธิ์แก้ไขห้อง — ต้องใช้บัญชี admin' }
  if (status === 404) return { field: null, message: 'ไม่พบห้องนี้แล้ว — ลองโหลดหน้าใหม่' }
  for (const [pattern, field, message] of FIELD_RULES) {
    if (pattern.test(detail)) return { field, message }
  }
  return { field: null, message: 'บันทึกไม่สำเร็จ กรุณาลองใหม่อีกครั้ง' }
}

// Open / close errors → { upcoming, message } · upcoming = bookings that block closing (409), else null
export function mapToggleError(error) {
  const { status, detail } = readApiError(error)
  const blocked = detail.match(/room has (\d+) upcoming appointments/)
  if (status === 409 && blocked) {
    const upcoming = Number(blocked[1])
    return { upcoming, message: `ห้องนี้ยังมีคิวที่จองไว้ ${upcoming} คิว — เลื่อนไปห้องอื่นหรือยกเลิกก่อน แล้วค่อยปิดห้อง` }
  }
  if (status === 403) return { upcoming: null, message: 'บัญชีนี้ไม่มีสิทธิ์ — ต้องใช้บัญชี admin' }
  if (status === 404) return { upcoming: null, message: 'ไม่พบห้องนี้แล้ว — ลองโหลดหน้าใหม่' }
  return { upcoming: null, message: 'กรุณาลองใหม่อีกครั้ง' }
}
