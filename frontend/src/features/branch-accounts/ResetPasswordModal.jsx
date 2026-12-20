import { useId, useState } from 'react'
import { useForm } from 'react-hook-form'
import { FiAlertCircle } from 'react-icons/fi'
import { branchAccountApi } from '../../api/branchAccountApi'
import Modal from '../../components/Modal'
import PasswordInput from '../../components/ui/PasswordInput'
import { useToast } from '../../hooks/useToast'
import { outlineButtonClass, primaryButtonClass } from '../stocks/components/styles'
import { Field, ModalHeader } from '../stocks/components/ui'
import { byteLength, charCount, mapResetPasswordError, MAX_PASSWORD_BYTES, MIN_PASSWORD_CHARS } from './branchAccountErrors'

// New password + confirm. Not trimmed: spaces are part of the password (same as the backend).
function ResetPasswordModal({ account, onClose }) {
  const toast = useToast()
  const formId = useId()
  const titleId = `${formId}-title`
  const [serverError, setServerError] = useState(null)

  const {
    register,
    handleSubmit,
    getValues,
    formState: { errors, isSubmitting },
  } = useForm({ defaultValues: { password: '', confirm: '' } })

  const onSubmit = async ({ password }) => {
    setServerError(null)
    try {
      await branchAccountApi.resetPassword(account.id, password)
      toast.success('รีเซ็ตรหัสผ่านสำเร็จ', `บัญชี “${account.username}” ใช้รหัสผ่านใหม่ได้แล้ว`)
      onClose()
    } catch (error) {
      setServerError(mapResetPasswordError(error))
    }
  }

  return (
    <Modal onClose={onClose} labelledBy={titleId} fullScreenOnMobile className="sm:max-w-[480px]">
      <form onSubmit={handleSubmit(onSubmit)} noValidate className="flex min-h-0 flex-1 flex-col">
        <ModalHeader
          titleId={titleId}
          title="รีเซ็ตรหัสผ่าน"
          subtitle={`${account.username} · ${account.branch.name}`}
          onClose={onClose}
        />

        <div className="min-h-0 flex-1 space-y-5 overflow-y-auto px-5 py-5 sm:px-6">
          {serverError && (
            <p
              role="alert"
              className="flex items-start gap-3 rounded-control border border-danger/25 bg-danger-bg px-4 py-3 text-sm text-danger"
            >
              <FiAlertCircle className="mt-0.5 size-4 shrink-0" />
              {serverError}
            </p>
          )}

          <Field
            id={`${formId}-password`}
            label="รหัสผ่านใหม่"
            required
            hint={`อย่างน้อย ${MIN_PASSWORD_CHARS} ตัวอักษร`}
            error={errors.password?.message}
          >
            <PasswordInput
              id={`${formId}-password`}
              autoComplete="new-password"
              invalid={Boolean(errors.password)}
              {...register('password', {
                validate: (value) => {
                  if (!value) return 'กรุณากรอกรหัสผ่านใหม่'
                  if (charCount(value) < MIN_PASSWORD_CHARS) return `รหัสผ่านต้องมีอย่างน้อย ${MIN_PASSWORD_CHARS} ตัวอักษร`
                  if (byteLength(value) > MAX_PASSWORD_BYTES)
                    return 'รหัสผ่านยาวเกินไป (ภาษาไทยได้ประมาณ 24 ตัว อังกฤษ 72 ตัว)'
                  return true
                },
              })}
            />
          </Field>

          <Field id={`${formId}-confirm`} label="ยืนยันรหัสผ่านใหม่" required error={errors.confirm?.message}>
            <PasswordInput
              id={`${formId}-confirm`}
              autoComplete="new-password"
              invalid={Boolean(errors.confirm)}
              {...register('confirm', {
                validate: (value) => {
                  if (!value) return 'กรุณากรอกรหัสผ่านอีกครั้ง'
                  if (value !== getValues('password')) return 'รหัสผ่านทั้งสองช่องไม่ตรงกัน'
                  return true
                },
              })}
            />
          </Field>
        </div>

        <div className="flex justify-end gap-3 border-t border-line px-5 py-4 sm:px-6">
          <button type="button" onClick={onClose} className={outlineButtonClass}>
            ยกเลิก
          </button>
          <button type="submit" disabled={isSubmitting} className={primaryButtonClass}>
            {isSubmitting ? 'กำลังบันทึก…' : 'ตั้งรหัสผ่านใหม่'}
          </button>
        </div>
      </form>
    </Modal>
  )
}

export default ResetPasswordModal
