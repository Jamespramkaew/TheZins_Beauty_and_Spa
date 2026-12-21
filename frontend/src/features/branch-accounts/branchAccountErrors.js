import { readApiError } from '../../utils/apiError'

// Password rules — same as the backend (internal/branch-account/service.go)
export const MIN_PASSWORD_CHARS = 8 // characters, not bytes
export const MAX_PASSWORD_BYTES = 72 // bcrypt limit; a Thai character is 3 bytes

export const charCount = (text) => Array.from(text).length
export const byteLength = (text) => new TextEncoder().encode(text).length

// POST /branch-accounts/:id/reset-password errors → Thai message for the form
export function mapResetPasswordError(error) {
  const { status, detail } = readApiError(error)
  if (status === 403) return 'บัญชีนี้ไม่มีสิทธิ์รีเซ็ตรหัสผ่าน — ต้องใช้บัญชี admin'
  if (status === 404) return 'ไม่พบบัญชีสาขานี้แล้ว — ลองโหลดหน้าใหม่'
  if (/at least/.test(detail)) return `รหัสผ่านต้องมีอย่างน้อย ${MIN_PASSWORD_CHARS} ตัวอักษร`
  if (/at most .* bytes/.test(detail)) return 'รหัสผ่านยาวเกินไป (ภาษาไทยได้ประมาณ 24 ตัว อังกฤษ 72 ตัว)'
  if (/required/.test(detail)) return 'กรุณากรอกรหัสผ่านใหม่'
  return 'รีเซ็ตรหัสผ่านไม่สำเร็จ กรุณาลองใหม่อีกครั้ง'
}
