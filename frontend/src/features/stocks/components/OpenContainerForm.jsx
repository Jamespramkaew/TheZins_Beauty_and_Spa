import { useId, useState } from 'react'
import { FiAlertCircle, FiAlertTriangle } from 'react-icons/fi'
import { stockApi } from '../../../api/stockApi'
import { useQuery } from '../../../hooks/useQuery'
import { useToast } from '../../../hooks/useToast'
import { formatNumber } from '../../../utils/format'
import { mapStockError } from '../stockErrors'
import { fetchContainers } from '../stockUtils'
import { useBranchQuantities, useEmployees } from '../useBranchData'
import { inputClass, outlineButtonClass, primaryButtonClass } from './styles'
import { Field, InfoBox } from './ui'

// defaultBranchId: own branch for branch accounts, the drawer's filter for admin ('' = admin must pick one)
function OpenContainerForm({ isAdmin, branches, stock, defaultBranchId, onCancel, onOpened }) {
  const toast = useToast()
  const formId = useId()
  const [branchId, setBranchId] = useState(defaultBranchId)
  const [employeeId, setEmployeeId] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [submitError, setSubmitError] = useState('')

  const { employees, status: employeeStatus } = useEmployees(branchId, isAdmin)
  const { byStock, status: qtyStatus } = useBranchQuantities(branchId, isAdmin)
  const alreadyOpen = useQuery(
    fetchContainers,
    { stockId: stock.id, status: 'open', page_size: 1, ...(isAdmin && { branch_id: branchId }) },
    { enabled: Boolean(branchId) },
  )

  const row = qtyStatus === 'ready' ? byStock.get(stock.id) : undefined
  const openCount = alreadyOpen.loading ? 0 : (alreadyOpen.meta?.total ?? 0)

  // First reason the form can't be sent yet
  const blocker = !branchId
    ? 'กรุณาเลือกสาขา'
    : row && !row.is_active
      ? 'สินค้านี้ถูกปิดใช้งานอยู่'
      : row && row.quantity < 1
        ? 'ไม่มีของที่ยังไม่เปิดเหลือในสาขานี้'
        : !employeeId
          ? 'กรุณาเลือกพนักงานที่เปิด'
          : null

  const onSubmit = async (event) => {
    event.preventDefault()
    if (blocker || submitting) return
    setSubmitting(true)
    setSubmitError('')
    try {
      await stockApi.openContainer(stock.id, { employee_id: employeeId, ...(isAdmin && { branch_id: branchId }) })
      toast.success('เปิดกระปุกแล้ว', `ตัด “${stock.name}” ออกจากสต็อก 1 ชิ้น`)
      onOpened()
    } catch (error) {
      setSubmitError(mapStockError(error)[0]?.message ?? 'เปิดกระปุกไม่สำเร็จ กรุณาลองใหม่อีกครั้ง')
      setSubmitting(false)
    }
  }

  return (
    <form onSubmit={onSubmit} noValidate className="space-y-4 border-b border-line bg-surface px-5 py-4 sm:px-6">
      {submitError && (
        <p
          role="alert"
          className="flex items-start gap-3 rounded-control border border-danger/25 bg-danger-bg px-4 py-3 text-sm text-danger"
        >
          <FiAlertCircle className="mt-0.5 size-4 shrink-0" />
          {submitError}
        </p>
      )}

      {isAdmin && (
        <Field id={`${formId}-branch`} label="สาขา" required>
          <select
            id={`${formId}-branch`}
            value={branchId}
            onChange={(event) => {
              setBranchId(event.target.value)
              setEmployeeId('')
              setSubmitError('')
            }}
            className={inputClass(false)}
          >
            <option value="">เลือกสาขา</option>
            {branches.map((branch) => (
              <option key={branch.id} value={branch.id}>
                {branch.name}
              </option>
            ))}
          </select>
        </Field>
      )}

      <Field
        id={`${formId}-employee`}
        label="พนักงานที่เปิดกระปุก"
        required
        hint={employeeStatus === 'error' ? 'โหลดรายชื่อพนักงานไม่สำเร็จ' : 'เฉพาะพนักงานของสาขานี้'}
      >
        <select
          id={`${formId}-employee`}
          value={employeeId}
          disabled={employeeStatus !== 'ready'}
          onChange={(event) => setEmployeeId(event.target.value)}
          className={inputClass(false)}
        >
          <option value="">
            {employeeStatus === 'loading'
              ? 'กำลังโหลด…'
              : employeeStatus === 'ready' && employees.length === 0
                ? 'ไม่มีพนักงานในสาขานี้'
                : 'เลือกพนักงาน'}
          </option>
          {employees.map((employee) => (
            <option key={employee.id} value={employee.id}>
              {employee.name}
            </option>
          ))}
        </select>
      </Field>

      {openCount > 0 && (
        <InfoBox icon={FiAlertTriangle} tone="gold">
          สาขานี้มีกระปุกเปิดอยู่แล้ว {formatNumber(openCount)} ใบ ถ้าเปิดเพิ่ม การใช้ครั้งต่อไปจะนับเข้าใบใหม่
        </InfoBox>
      )}

      {row && (
        <p className="text-sm text-muted tabular-nums">
          ของที่ยังไม่เปิด <span className="font-semibold text-ink">{formatNumber(row.quantity)}</span> ชิ้น
          {row.quantity > 0 && <> เปิดแล้วเหลือ {formatNumber(row.quantity - 1)} ชิ้น</>}
        </p>
      )}

      <div className="flex flex-wrap items-center justify-end gap-2.5">
        {blocker && <p className="w-full text-xs text-muted sm:mr-auto sm:w-auto">{blocker}</p>}
        <button type="button" onClick={onCancel} className={`${outlineButtonClass} h-10`}>
          ยกเลิก
        </button>
        <button type="submit" disabled={Boolean(blocker) || submitting} className={`${primaryButtonClass} h-10`}>
          {submitting ? 'กำลังเปิด…' : 'ยืนยันเปิดกระปุก'}
        </button>
      </div>
    </form>
  )
}

export default OpenContainerForm
