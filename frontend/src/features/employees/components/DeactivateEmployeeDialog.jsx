import { useId, useState } from 'react'
import { FiUserX } from 'react-icons/fi'
import { employeeApi } from '../../../api/employeeApi'
import Modal from '../../../components/Modal'
import { useToast } from '../../../hooks/useToast'
import { mapToggleError } from '../employeeErrors'

// Switching someone off removes them from every employee picker, so ask first.
// Nothing is deleted: sales and stock history keep pointing at this person.
function DeactivateEmployeeDialog({ employee, onClose, onDone }) {
  const toast = useToast()
  const titleId = useId()
  const descriptionId = useId()
  const [pending, setPending] = useState(false)

  const deactivate = async () => {
    setPending(true)
    try {
      const response = await employeeApi.update(employee.id, { is_active: false })
      toast.success('ปิดใช้งานแล้ว', `“${employee.name}” จะไม่อยู่ในช่องเลือกพนักงานอีก — เปิดใช้งานกลับได้ทุกเมื่อ`)
      onDone(response.data)
    } catch (error) {
      toast.error('ปิดใช้งานไม่สำเร็จ', mapToggleError(error))
      setPending(false)
    }
  }

  return (
    <Modal role="alertdialog" onClose={onClose} labelledBy={titleId} describedBy={descriptionId} className="max-w-[480px] p-6">
      <span className="flex size-11 items-center justify-center rounded-control bg-gold-bg text-gold-ink">
        <FiUserX className="size-5" />
      </span>
      <h2 id={titleId} className="mt-4 text-lg font-bold text-ink [overflow-wrap:anywhere]">
        ปิดใช้งาน “{employee.name}” ?
      </h2>
      <div id={descriptionId} className="mt-1.5 space-y-1 text-sm text-muted">
        <p>จะเลือกพนักงานคนนี้ในหน้าขายและหน้าสต็อกไม่ได้อีก</p>
        <p>
          <span className="font-semibold text-ink">ประวัติการขายและสต็อกเดิมยังอยู่ครบ</span> และเปิดใช้งานกลับได้ทุกเมื่อ
        </p>
      </div>

      <div className="mt-6 flex flex-wrap justify-end gap-2.5">
        <button
          type="button"
          onClick={onClose}
          className="h-10 rounded-control border border-line-strong px-4 text-sm font-medium text-ink transition hover:bg-surface-2"
        >
          ยกเลิก
        </button>
        <button
          type="button"
          onClick={deactivate}
          disabled={pending}
          className="h-10 rounded-control bg-[#9B1C1C] px-4 text-sm font-semibold text-white transition hover:bg-[#831717] disabled:opacity-60"
        >
          {pending ? 'กำลังปิดใช้งาน…' : 'ปิดใช้งาน'}
        </button>
      </div>
    </Modal>
  )
}

export default DeactivateEmployeeDialog
