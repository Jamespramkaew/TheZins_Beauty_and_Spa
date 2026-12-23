import { readApiError } from '../../utils/apiError'
import { MAX_NAME_CHARS } from './employeeUtils'

const NAME_TAKEN = 'มีพนักงานที่ใช้งานอยู่ชื่อนี้ในสาขานี้แล้ว — ใช้ชื่อเล่นหรือนามสกุลเพิ่มให้แยกออก'

// Backend detail (internal/employee/service.go) → field + Thai message for the form
const FIELD_RULES = [
  [/^name is required/, 'name', 'กรุณากรอกชื่อพนักงาน'],
  [/^name must be at most/, 'name', `ชื่อยาวได้ไม่เกิน ${MAX_NAME_CHARS} ตัวอักษร`],
  [/^role/, 'role', 'กรุณาเลือกตำแหน่ง'],
  [/^branch is not active/, 'branch_id', 'สาขานี้ปิดใช้งานแล้ว — เลือกสาขาอื่น'],
  [/^branch not found/, 'branch_id', 'ไม่พบสาขานี้แล้ว — ลองโหลดหน้าใหม่'],
  [/^branch_id/, 'branch_id', 'กรุณาเลือกสาขา'],
]

// POST / PATCH errors → { field, message } for react-hook-form, or { field: null, message } for the banner
export function mapEmployeeError(error) {
  const { status, detail } = readApiError(error)
  if (status === 409) return { field: 'name', message: NAME_TAKEN }
  if (status === 403) return { field: null, message: 'บัญชีนี้ไม่มีสิทธิ์แก้ไขพนักงาน — ต้องใช้บัญชี admin' }
  if (status === 404) return { field: null, message: 'ไม่พบพนักงานคนนี้แล้ว — ลองโหลดหน้าใหม่' }
  for (const [pattern, field, message] of FIELD_RULES) {
    if (pattern.test(detail)) return { field, message }
  }
  return { field: null, message: 'บันทึกไม่สำเร็จ กรุณาลองใหม่อีกครั้ง' }
}

// Status switch errors → toast text
export function mapToggleError(error) {
  const { status } = readApiError(error)
  if (status === 409) return 'มีพนักงานที่ใช้งานอยู่ชื่อเดียวกันในสาขานี้ — แก้ชื่อก่อน แล้วค่อยเปิดใช้งาน'
  if (status === 403) return 'บัญชีนี้ไม่มีสิทธิ์ — ต้องใช้บัญชี admin'
  if (status === 404) return 'ไม่พบพนักงานคนนี้แล้ว — ลองโหลดหน้าใหม่'
  return 'กรุณาลองใหม่อีกครั้ง'
}
