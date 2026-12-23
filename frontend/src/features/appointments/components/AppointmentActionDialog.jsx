import { useId, useRef, useState } from 'react'
import { FiAlertCircle, FiAlertTriangle, FiCheckCircle, FiTrash2, FiUserX, FiXCircle } from 'react-icons/fi'
import { appointmentApi } from '../../../api/appointmentApi'
import Modal from '../../../components/Modal'
import { useToast } from '../../../hooks/useToast'
import { outlineButtonClass, primaryButtonClass } from '../../stocks/components/styles'
import { mapChangeError } from '../appointmentErrors'
import { customerShortName, formatLongDate, formatRange, thaiDateOf } from '../appointmentUtils'

const dangerButtonClass =
  'flex h-11 items-center justify-center gap-2 rounded-control bg-[#9B1C1C] px-4 text-sm font-semibold text-white transition hover:bg-[#831717] focus-visible:ring-3 focus-visible:ring-danger/30 focus-visible:outline-none'

// None of these can be undone from the app, so every one asks first
const ACTIONS = {
  done: {
    icon: FiCheckCircle,
    tone: 'bg-success-bg text-success',
    title: 'ลูกค้ามาแล้ว?',
    detail: 'บันทึกว่าลูกค้ามาตามนัด หลังจากนี้แก้หรือลบคิวนี้ไม่ได้',
    dismiss: 'ยังก่อน',
    confirm: 'มาแล้ว',
    button: primaryButtonClass,
    toast: 'บันทึกว่ามาแล้ว',
    warnEarly: true,
  },
  'no-show': {
    icon: FiUserX,
    tone: 'bg-warn-bg text-warn',
    title: 'ลูกค้าไม่มา?',
    detail: 'ช่วงเวลานี้จะว่างให้คนอื่นจอง หลังจากนี้แก้หรือลบคิวนี้ไม่ได้',
    dismiss: 'ยังก่อน',
    confirm: 'ไม่มา',
    button: primaryButtonClass,
    toast: 'บันทึกว่าไม่มา',
    warnEarly: true,
  },
  cancelled: {
    icon: FiXCircle,
    tone: 'bg-surface-2 text-muted',
    title: 'ยกเลิกคิวนี้?',
    detail: 'ช่วงเวลานี้จะว่างให้คนอื่นจอง คิวยังอยู่ในประวัติ แต่กู้คืนไม่ได้ ถ้าลูกค้าเปลี่ยนใจต้องจองใหม่',
    dismiss: 'ไม่ยกเลิก',
    confirm: 'ยกเลิกคิว',
    button: dangerButtonClass,
    toast: 'ยกเลิกคิวแล้ว',
  },
  delete: {
    icon: FiTrash2,
    tone: 'bg-danger-bg text-danger',
    title: 'ลบคิวนี้?',
    detail: 'ใช้เมื่อกรอกผิดเท่านั้น คิวจะหายไปถาวรและไม่มีประวัติ ถ้าลูกค้ายกเลิก ให้กด “ยกเลิกคิว” แทน',
    dismiss: 'ไม่ลบ',
    confirm: 'ลบคิว',
    button: dangerButtonClass,
    toast: 'ลบคิวแล้ว',
  },
}

// Confirm, then change the status of a booked appointment or delete it.
//   action   'done' | 'no-show' | 'cancelled' | 'delete'
//   onClose  (stale) — stale = someone else already closed or deleted it, so the page should reload
//   onDone   (action) — saved
function AppointmentActionDialog({ action, appointment, onClose, onDone }) {
  const toast = useToast()
  const titleId = useId()
  const descriptionId = useId()
  const dismissRef = useRef(null)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState(null) // { message, stale }
  const [openedAt] = useState(() => Date.now())
  const config = ACTIONS[action]
  const Icon = config.icon
  const summary = `${customerShortName(appointment.customer)} · ${appointment.room.room_name} ${formatRange(appointment)}`
  const early = config.warnEarly && Date.parse(appointment.start_at) > openedAt
  const close = () => onClose(Boolean(error?.stale))

  const confirm = async () => {
    if (pending) return
    setPending(true)
    setError(null)
    try {
      if (action === 'delete') await appointmentApi.remove(appointment.id)
      else await appointmentApi.setStatus(appointment.id, action)
      toast.success(config.toast, summary)
      onDone(action)
    } catch (failure) {
      const mapped = mapChangeError(failure)
      setError(mapped)
      if (mapped.stale) dismissRef.current?.focus() // the confirm button is about to go away
      setPending(false)
    }
  }

  return (
    <Modal role="alertdialog" onClose={close} labelledBy={titleId} describedBy={descriptionId} className="max-w-[460px] p-6">
      <span className={`flex size-11 items-center justify-center rounded-control ${config.tone}`}>
        <Icon className="size-5" />
      </span>
      <h2 id={titleId} className="mt-4 text-lg font-bold text-ink">
        {config.title}
      </h2>
      <div id={descriptionId} className="mt-1.5 space-y-3 text-sm text-muted">
        <p>{config.detail}</p>
        <p className="rounded-control border border-line bg-surface px-4 py-3 [overflow-wrap:anywhere]">
          <span className="block font-semibold text-ink">{summary}</span>
          <span className="block text-xs">{formatLongDate(thaiDateOf(appointment.start_at))}</span>
        </p>
        {early && (
          <p className="flex items-start gap-2 rounded-control bg-warn-bg px-3 py-2 text-warn">
            <FiAlertTriangle className="mt-0.5 size-4 shrink-0" />
            ยังไม่ถึงเวลานัด — ตรวจว่าเลือกถูกคิว
          </p>
        )}
      </div>

      {error && (
        <p role="alert" className="mt-4 flex items-start gap-2.5 rounded-control border border-danger/25 bg-danger-bg px-4 py-3 text-sm text-danger">
          <FiAlertCircle className="mt-0.5 size-4 shrink-0" />
          {error.message}
        </p>
      )}

      <div className="mt-6 flex flex-wrap justify-end gap-2.5">
        <button ref={dismissRef} type="button" onClick={close} className={outlineButtonClass}>
          {error?.stale ? 'ปิดหน้าต่าง' : config.dismiss}
        </button>
        {/* aria-disabled, not disabled: a disabled button drops focus and Esc stops working */}
        {!error?.stale && (
          <button
            type="button"
            onClick={confirm}
            aria-disabled={pending}
            className={`${config.button} ${pending ? 'cursor-wait opacity-70' : ''}`}
          >
            {pending ? 'กำลังบันทึก…' : config.confirm}
          </button>
        )}
      </div>
    </Modal>
  )
}

export default AppointmentActionDialog
