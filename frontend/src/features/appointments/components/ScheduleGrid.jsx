import { useEffect, useState } from 'react'
import { LuDoorClosed } from 'react-icons/lu'
import {
  customerShortName,
  formatRange,
  gridHours,
  layoutLanes,
  minutesIntoDay,
  hhmm,
  nowMinutes,
  SLOT_MINUTES,
  snapStart,
  statusMeta,
  thaiToday,
} from '../appointmentUtils'

const HOUR_PX = 72
const MIN_PX = HOUR_PX / 60
const RULER_PX = 56 // width of the time ruler on the left

// Desktop timeline: one column per room, one row per hour · blocks positioned by start/end time
// onSlot(roomId, minutes) = click on an empty spot of an open room (omit = read-only, e.g. admin or a past day)
function ScheduleGrid({ date, rooms, appointments, onOpen, onSlot }) {
  const { startHour, endHour } = gridHours(appointments, date)
  const hours = Array.from({ length: endHour - startHour }, (_, index) => startHour + index)
  const height = hours.length * HOUR_PX
  const top = (minutes) => (minutes - startHour * 60) * MIN_PX
  const byRoom = new Map(rooms.map((room) => [room.id, []]))
  appointments.forEach((appointment) => byRoom.get(appointment.room.id)?.push(appointment))

  return (
    <div className="overflow-x-auto rounded-card border border-line bg-white">
      <div className="min-w-fit" style={{ minWidth: RULER_PX + rooms.length * 180 }}>
        {/* Room header row */}
        <div className="flex border-b border-line bg-surface/60">
          <div style={{ width: RULER_PX }} className="shrink-0" />
          {rooms.map((room) => {
            const count = (byRoom.get(room.id) ?? []).filter((a) => a.status !== 'cancelled').length
            return (
              <div key={room.id} className="flex min-w-[180px] flex-1 items-center justify-between gap-2 border-l border-line px-3 py-3">
                <span className="flex min-w-0 items-center gap-1.5 font-semibold text-ink">
                  {!room.is_active && <LuDoorClosed aria-label="ห้องปิดใช้แล้ว" className="size-4 shrink-0 text-subtle" />}
                  <span className="truncate">{room.room_name}</span>
                </span>
                <span className="shrink-0 rounded-full bg-surface-2 px-2 py-0.5 text-xs text-muted tabular-nums">{count} คิว</span>
              </div>
            )
          })}
        </div>

        <div className="relative flex" style={{ height }}>
          {/* Time ruler */}
          <div style={{ width: RULER_PX }} className="relative shrink-0">
            {hours.map((hour, index) => (
              <span
                key={hour}
                className={`absolute right-2 text-[11px] text-subtle tabular-nums ${index === 0 ? 'translate-y-1' : '-translate-y-1/2'}`}
                style={{ top: index * HOUR_PX }}
              >
                {`${String(hour).padStart(2, '0')}:00`}
              </span>
            ))}
          </div>

          {/* Hour lines across all rooms */}
          <div aria-hidden="true" className="pointer-events-none absolute inset-y-0 right-0" style={{ left: RULER_PX }}>
            {hours.map((hour, index) => (
              <div key={hour} className="absolute inset-x-0 border-t border-line" style={{ top: index * HOUR_PX }}>
                <div className="absolute inset-x-0 border-t border-dashed border-line/70" style={{ top: HOUR_PX / 2 }} />
              </div>
            ))}
          </div>

          {rooms.map((room) => (
            <RoomColumn
              key={room.id}
              items={layoutLanes(byRoom.get(room.id) ?? [])}
              date={date}
              top={top}
              startHour={startHour}
              onOpen={onOpen}
              onSlot={onSlot && room.is_active ? (minutes) => onSlot(room.id, minutes) : undefined}
            />
          ))}

          <NowLine date={date} top={top} startHour={startHour} endHour={endHour} />
        </div>
      </div>
    </div>
  )
}

function RoomColumn({ items, date, top, startHour, onOpen, onSlot }) {
  const [hover, setHover] = useState(null) // slot start under the mouse, in minutes
  // Pointer y → slot start · only on the empty background, not on a booking block
  const slotAt = (event) => {
    if (event.target !== event.currentTarget) return null
    const y = event.clientY - event.currentTarget.getBoundingClientRect().top
    return snapStart(startHour * 60 + y / MIN_PX)
  }
  const slotHandlers = onSlot
    ? {
        onMouseMove: (event) => setHover(slotAt(event)),
        onMouseLeave: () => setHover(null),
        onClick: (event) => {
          const minutes = slotAt(event)
          if (minutes != null) onSlot(minutes)
        },
      }
    : {}
  return (
    <div className={`relative min-w-[180px] flex-1 border-l border-line ${onSlot ? 'cursor-pointer' : ''}`} {...slotHandlers}>
      {hover != null && (
        <div
          aria-hidden="true"
          className="pointer-events-none absolute inset-x-1 z-0 flex items-start rounded-md border border-dashed border-primary/40 bg-primary/[0.04] px-2 py-0.5 text-[11px] font-medium text-primary"
          style={{ top: top(hover) + 1, height: SLOT_MINUTES * 2 * MIN_PX - 2 }}
        >
          + จอง {hhmm(hover)}
        </div>
      )}
      {items.map(({ appointment, lane, lanes }) => {
        const start = Math.max(minutesIntoDay(appointment.start_at, date), 0)
        const end = Math.min(minutesIntoDay(appointment.end_at, date), 24 * 60)
        const blockTop = top(start)
        const blockHeight = Math.max((end - start) * MIN_PX, 26)
        return (
          <AppointmentBlock
            key={appointment.id}
            appointment={appointment}
            onOpen={onOpen}
            compact={blockHeight < 56}
            style={{
              top: blockTop + 2,
              height: blockHeight - 4,
              left: `calc(${(lane / lanes) * 100}% + 4px)`,
              width: `calc(${100 / lanes}% - 8px)`,
            }}
          />
        )
      })}
    </div>
  )
}

function AppointmentBlock({ appointment, onOpen, compact, style }) {
  const meta = statusMeta(appointment.status)
  const cancelled = appointment.status === 'cancelled'
  const staff = appointment.staff.map((person) => person.name).join(', ')
  return (
    <button
      type="button"
      onClick={() => onOpen(appointment)}
      style={style}
      aria-label={`${formatRange(appointment)} ${customerShortName(appointment.customer)} ${meta.label}`}
      className={`absolute z-10 flex overflow-hidden rounded-lg border text-left shadow-[0_1px_2px_rgba(23,24,28,0.06)] transition hover:z-20 hover:shadow-md focus-visible:z-20 focus-visible:ring-3 focus-visible:ring-chart/30 focus-visible:outline-none ${meta.block}`}
    >
      <span aria-hidden="true" className={`w-1 shrink-0 ${meta.bar}`} />
      <span className={`min-w-0 flex-1 px-2 ${compact ? 'flex items-center gap-1.5 py-0.5' : 'py-1.5'}`}>
        <span className={`block truncate text-[11px] tabular-nums ${cancelled ? 'text-subtle' : 'text-muted'}`}>
          {formatRange(appointment)}
          {!compact && appointment.status !== 'booked' && <span className="font-medium"> · {meta.label}</span>}
        </span>
        <span className={`block truncate text-sm font-semibold ${cancelled ? 'line-through decoration-subtle/60' : ''}`}>
          {customerShortName(appointment.customer)}
          {!compact && <span className="ml-1 text-xs font-normal text-muted">{appointment.customer.hn_no}</span>}
        </span>
        {!compact && staff && <span className="mt-0.5 block truncate text-xs text-muted">{staff}</span>}
      </span>
    </button>
  )
}

// Red line at the current time, only when looking at today · the clock is kept in state and ticks every minute
function NowLine({ date, top, startHour, endHour }) {
  const [now, setNow] = useState(() => ({ date: thaiToday(), minutes: nowMinutes(date) }))
  useEffect(() => {
    const tick = () => setNow({ date: thaiToday(), minutes: nowMinutes(date) })
    tick()
    const timer = setInterval(tick, 60_000)
    return () => clearInterval(timer)
  }, [date])
  if (date !== now.date || now.minutes < startHour * 60 || now.minutes > endHour * 60) return null
  return (
    <div
      aria-hidden="true"
      className="pointer-events-none absolute right-0 z-30 flex items-center"
      style={{ top: top(now.minutes) - 5, left: RULER_PX - 5 }}
    >
      <span className="size-2.5 shrink-0 rounded-full bg-danger ring-2 ring-white" />
      <span className="h-0.5 flex-1 bg-danger/80" />
    </div>
  )
}

export default ScheduleGrid
