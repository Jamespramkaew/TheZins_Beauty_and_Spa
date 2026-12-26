import { useId, useState } from 'react'
import { useForm, useWatch } from 'react-hook-form'
import { FiAlertCircle, FiInfo } from 'react-icons/fi'
import { branchApi } from '../../../api/branchApi'
import { employeeApi } from '../../../api/employeeApi'
import Modal from '../../../components/Modal'
import { useQuery } from '../../../hooks/useQuery'
import { useToast } from '../../../hooks/useToast'
import { inputClass, outlineButtonClass, primaryButtonClass } from '../../stocks/components/styles'
import { Field, InfoBox, ModalHeader } from '../../stocks/components/ui'
import { mapEmployeeError } from '../employeeErrors'
import { charCount, MAX_NAME_CHARS, ROLE_OPTIONS } from '../employeeUtils'

const toFormValues = (employee) => ({
  name: employee?.name ?? '',
  role: employee?.role ?? '',
  branch_id: employee?.branch_id ?? '',
})

// employee = null → add · otherwise edit (status is changed with the switch in the table, not here)
function EmployeeFormModal({ employee, onClose, onSaved }) {
  const isEdit = Boolean(employee)
  const toast = useToast()
  const formId = useId()
  const titleId = `${formId}-title`
  const [serverError, setServerError] = useState(null)
  const branches = useQuery(branchApi.getAll, {})

  const {
    register,
    control,
    handleSubmit,
    setError,
    formState: { errors, isSubmitting },
  } = useForm({ defaultValues: toFormValues(employee) })
  const branchId = useWatch({ control, name: 'branch_id' })

  // GET /branches lists open branches only — keep the current one selectable if it has been closed since
  const branchOptions = branches.data ?? []
  const currentBranchClosed =
    isEdit && employee.branch && branches.loaded && !branchOptions.some((branch) => branch.id === employee.branch_id)
  const moving = isEdit && branchId !== employee.branch_id

  const onSubmit = async (values) => {
    setServerError(null)
    const body = { name: values.name.trim(), role: values.role, branch_id: values.branch_id }
    try {
      const response = isEdit ? await employeeApi.update(employee.id, body) : await employeeApi.create(body)
      toast.success('บันทึกสำเร็จ', `${isEdit ? 'แก้ไข' : 'เพิ่ม'}พนักงาน “${response.data.name}” เรียบร้อยแล้ว`)
      onSaved(response.data)
    } catch (error) {
      // Nothing was saved — keep the modal open with what the user typed
      const { field, message } = mapEmployeeError(error)
      if (field) setError(field, { type: 'server', message })
      else setServerError(message)
    }
  }

  return (
    <Modal onClose={onClose} labelledBy={titleId} fullScreenOnMobile className="sm:max-w-[520px]">
      <form onSubmit={handleSubmit(onSubmit)} noValidate className="flex min-h-0 flex-1 flex-col">
        <ModalHeader
          titleId={titleId}
          title={isEdit ? 'แก้ไขพนักงาน' : 'เพิ่มพนักงาน'}
          subtitle={isEdit ? 'มีผลกับรายการใหม่ — ประวัติการขายและสต็อกเดิมไม่เปลี่ยน' : 'พนักงานใหม่จะเลือกได้ในหน้าขายและหน้าสต็อกทันที'}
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

          <Field id={`${formId}-name`} label="ชื่อ" required hint="ชื่อที่จะแสดงในช่องเลือกพนักงาน" error={errors.name?.message}>
            <input
              id={`${formId}-name`}
              autoComplete="off"
              className={inputClass(errors.name)}
              {...register('name', {
                validate: (value) => {
                  if (!value.trim()) return 'กรุณากรอกชื่อพนักงาน'
                  if (charCount(value.trim()) > MAX_NAME_CHARS) return `ชื่อยาวได้ไม่เกิน ${MAX_NAME_CHARS} ตัวอักษร`
                  return true
                },
              })}
            />
          </Field>

          <Field id={`${formId}-role`} label="ตำแหน่ง" required error={errors.role?.message}>
            <select
              id={`${formId}-role`}
              className={inputClass(errors.role)}
              {...register('role', { required: 'กรุณาเลือกตำแหน่ง' })}
            >
              <option value="">เลือกตำแหน่ง</option>
              {ROLE_OPTIONS.map((option) => (
                <option key={option.value} value={option.value}>
                  {option.label}
                </option>
              ))}
            </select>
          </Field>

          <Field
            id={`${formId}-branch`}
            label="สาขา"
            required
            hint={branches.error ? 'โหลดรายชื่อสาขาไม่สำเร็จ — ปิดแล้วเปิดฟอร์มใหม่' : undefined}
            error={errors.branch_id?.message}
          >
            {/* Mount the real select only once the options exist: an uncontrolled select registered before
                its options would show "เลือกสาขา" while the form still holds the employee's branch */}
            {branches.loaded ? (
              <select
                id={`${formId}-branch`}
                className={inputClass(errors.branch_id)}
                {...register('branch_id', { required: 'กรุณาเลือกสาขา' })}
              >
                <option value="">เลือกสาขา</option>
                {currentBranchClosed && (
                  <option value={employee.branch_id}>
                    {employee.branch.code} · {employee.branch.name} (สาขาปิดใช้งาน)
                  </option>
                )}
                {branchOptions.map((branch) => (
                  <option key={branch.id} value={branch.id}>
                    {branch.code} · {branch.name}
                  </option>
                ))}
              </select>
            ) : (
              <select id={`${formId}-branch`} disabled className={inputClass(false)}>
                <option>{branches.error ? 'โหลดไม่สำเร็จ' : 'กำลังโหลด…'}</option>
              </select>
            )}
          </Field>

          {moving && (
            <InfoBox icon={FiInfo} tone="gold">
              ย้ายสาขาแล้ว พนักงานคนนี้จะไปอยู่ในช่องเลือกของสาขาใหม่แทน — ประวัติที่สาขาเดิมยังอยู่ครบ
            </InfoBox>
          )}
        </div>

        <div className="flex justify-end gap-3 border-t border-line px-5 py-4 sm:px-6">
          <button type="button" onClick={onClose} className={outlineButtonClass}>
            ยกเลิก
          </button>
          <button type="submit" disabled={isSubmitting || !branches.loaded} className={primaryButtonClass}>
            {isSubmitting ? 'กำลังบันทึก…' : isEdit ? 'บันทึก' : 'เพิ่มพนักงาน'}
          </button>
        </div>
      </form>
    </Modal>
  )
}

export default EmployeeFormModal
