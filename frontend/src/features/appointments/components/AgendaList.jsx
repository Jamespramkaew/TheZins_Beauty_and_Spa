import { FiChevronRight } from 'react-icons/fi'
import { customerName, customerShortName, formatTime, statusMeta } from '../appointmentUtils'
import StatusBadge from './StatusBadge'

// Phones: the day as a list in time order (the grid needs a wide screen)
function AgendaList({ appointments, onOpen }) {
  return (
    <ol className="space-y-2.5">
      {appointments.map((appointment) => {
        const meta = statusMeta(appointment.status)
        const cancelled = appointment.status === 'cancelled'
        return (
          <li key={appointment.id}>
            <button
              type="button"
              onClick={() => onOpen(appointment)}
              className="flex w-full items-stretch gap-3 overflow-hidden rounded-card border border-line bg-white text-left transition hover:border-line-strong focus-visible:ring-3 focus-visible:ring-chart/20 focus-visible:outline-none"
            >
              <span aria-hidden="true" className={`w-1 shrink-0 ${meta.bar}`} />
              <span className="flex w-14 shrink-0 flex-col justify-center py-3 tabular-nums">
                <span className={`text-base font-bold ${cancelled ? 'text-subtle line-through' : 'text-ink'}`}>
                  {formatTime(appointment.start_at)}
                </span>
                <span className="text-xs text-subtle">{formatTime(appointment.end_at)}</span>
              </span>
              <span className="min-w-0 flex-1 py-3">
                <span className="flex items-center gap-2">
                  <span className={`truncate font-semibold ${cancelled ? 'text-muted' : 'text-ink'}`}>
                    {customerShortName(appointment.customer)}
                  </span>
                  <StatusBadge status={appointment.status} />
                </span>
                <span className="mt-0.5 block truncate text-xs text-muted">
                  {appointment.room.room_name} · {customerName(appointment.customer)} · {appointment.customer.hn_no}
                </span>
                {appointment.staff.length > 0 && (
                  <span className="mt-0.5 block truncate text-xs text-subtle">
                    {appointment.staff.map((person) => person.name).join(', ')}
                  </span>
                )}
              </span>
              <FiChevronRight aria-hidden="true" className="mr-3 size-4 shrink-0 self-center text-subtle" />
            </button>
          </li>
        )
      })}
    </ol>
  )
}

export default AgendaList
