import { useId } from 'react'
import {
  FiArrowUpRight,
  FiCheckCircle,
  FiClock,
  FiEdit2,
  FiFileText,
  FiPhone,
  FiTrash2,
  FiUser,
  FiUsers,
  FiUserX,
} from 'react-icons/fi'
import { LuDoorOpen } from 'react-icons/lu'
import { Link } from 'react-router-dom'
import Modal from '../../../components/Modal'
import { formatDateTime } from '../../../utils/date'
import { roleLabel } from '../../employees/employeeUtils'
import { outlineButtonClass, primaryButtonClass } from '../../stocks/components/styles'
import { ModalHeader } from '../../stocks/components/ui'
import { customerName, durationLabel, formatLongDate, formatRange } from '../appointmentUtils'
import StatusBadge from './StatusBadge'

// Details of one appointment, as a drawer from the right.
// canManage (branch accounts) shows the buttons, and only while it is still booked — after that it is history.
//   onEdit()  onAction('done' | 'no-show' | 'cancelled' | 'delete') — the page opens the form / confirm dialog
function AppointmentDrawer({ appointment, date, canManage, onClose, onEdit, onAction }) {
  const titleId = useId()
  const { customer, room, staff } = appointment
  const editable = canManage && appointment.status === 'booked'
  return (
    <Modal onClose={onClose} labelledBy={titleId} placement="right" className="sm:max-w-[420px]">
      <ModalHeader titleId={titleId} title="รายละเอียดคิว" subtitle={formatLongDate(date)} onClose={onClose} />

      <div className="flex-1 space-y-5 overflow-y-auto px-5 py-5 sm:px-6">
        <div className="rounded-card border border-line bg-surface px-4 py-4">
          <div className="flex items-start justify-between gap-3">
            <div>
              <p className="text-2xl font-bold text-ink tabular-nums">{formatRange(appointment)}</p>
              <p className="mt-0.5 text-sm text-muted">{durationLabel(appointment)}</p>
            </div>
            <StatusBadge status={appointment.status} className="mt-1" />
          </div>
        </div>

        <Section icon={LuDoorOpen} label="ห้อง">
          <p className="font-medium text-ink">
            {room.room_name}
            {!room.is_active && <span className="ml-2 rounded-full bg-surface-2 px-2 py-0.5 text-xs font-normal text-muted">ปิดใช้แล้ว</span>}
          </p>
          <p className="text-sm text-muted">
            {room.branch.code} · {room.branch.name}
          </p>
        </Section>

        <Section icon={FiUser} label="ลูกค้า">
          <p className="font-medium text-ink">
            {customerName(customer)}
            {customer.nickname && <span className="font-normal text-muted"> ({customer.nickname})</span>}
          </p>
          <p className="text-sm text-muted">HN {customer.hn_no}</p>
          {customer.tel && (
            <a href={`tel:${customer.tel}`} className="mt-1 inline-flex items-center gap-1.5 text-sm text-chart hover:underline">
              <FiPhone className="size-3.5" />
              {customer.tel}
            </a>
          )}
          <Link
            to={`/customers/${customer.id}`}
            className="mt-2 flex w-fit items-center gap-1 text-sm font-medium text-primary hover:underline"
          >
            ดูข้อมูลลูกค้า
            <FiArrowUpRight className="size-3.5" />
          </Link>
        </Section>

        <Section icon={FiUsers} label="พนักงาน">
          {staff.length === 0 ? (
            <p className="text-sm text-subtle">ไม่ได้ระบุ</p>
          ) : (
            <ul className="space-y-1.5">
              {staff.map((person) => (
                <li key={person.id} className="flex items-center justify-between gap-3 text-sm">
                  <span className="text-ink">
                    {person.name}
                    {!person.is_active && <span className="ml-1.5 text-xs text-subtle">(ลาออกแล้ว)</span>}
                  </span>
                  <span className="rounded-full bg-surface-2 px-2 py-0.5 text-xs text-muted">{roleLabel(person.role)}</span>
                </li>
              ))}
            </ul>
          )}
        </Section>

        {appointment.note && (
          <Section icon={FiFileText} label="หมายเหตุ">
            <p className="text-sm whitespace-pre-line text-ink">{appointment.note}</p>
          </Section>
        )}

        <div className="flex flex-wrap items-center justify-between gap-2 border-t border-line pt-4 text-xs text-subtle">
          <p className="flex items-center gap-1.5">
            <FiClock className="size-3.5" />
            จองเมื่อ {formatDateTime(appointment.created_at)}
          </p>
          {editable && (
            <button
              type="button"
              onClick={() => onAction('delete')}
              className="flex h-9 items-center gap-1.5 rounded-control px-2.5 text-sm font-medium text-danger transition hover:bg-danger-bg focus-visible:ring-3 focus-visible:ring-danger/20 focus-visible:outline-none"
            >
              <FiTrash2 className="size-3.5" />
              กรอกผิด ลบคิว
            </button>
          )}
        </div>
      </div>

      {editable && (
        <div className="grid grid-cols-2 gap-2.5 border-t border-line px-5 py-4 sm:px-6">
          <button type="button" onClick={() => onAction('done')} className={primaryButtonClass}>
            <FiCheckCircle className="size-4" />
            มาแล้ว
          </button>
          <button type="button" onClick={() => onAction('no-show')} className={outlineButtonClass}>
            <FiUserX className="size-4" />
            ไม่มา
          </button>
          <button type="button" onClick={onEdit} className={outlineButtonClass}>
            <FiEdit2 className="size-4" />
            แก้ไข / เลื่อน
          </button>
          <button type="button" onClick={() => onAction('cancelled')} className={`${outlineButtonClass} text-danger!`}>
            ยกเลิกคิว
          </button>
        </div>
      )}
    </Modal>
  )
}

function Section({ icon: Icon, label, children }) {
  return (
    <section className="flex gap-3">
      <span className="flex size-9 shrink-0 items-center justify-center rounded-full bg-surface-2 text-muted">
        <Icon className="size-4" />
      </span>
      <div className="min-w-0 flex-1">
        <h3 className="mb-0.5 text-xs font-medium text-subtle">{label}</h3>
        {children}
      </div>
    </section>
  )
}

export default AppointmentDrawer
