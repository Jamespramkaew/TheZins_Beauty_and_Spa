import dayjs from 'dayjs'
import 'dayjs/locale/th'
import '../../utils/date' // registers the Buddhist-year plugin (BBBB)

// Status colours: booked = the chart blue · done = green · no-show = amber · cancelled = grey
export const STATUS = {
  booked: {
    label: 'จองไว้',
    block: 'border-chart/25 bg-[#eef1f8] text-ink',
    bar: 'bg-chart',
    badge: 'bg-[#eef1f8] text-chart',
    dot: 'bg-chart',
  },
  done: {
    label: 'มาแล้ว',
    block: 'border-success/25 bg-success-bg text-ink',
    bar: 'bg-success',
    badge: 'bg-success-bg text-success',
    dot: 'bg-success',
  },
  'no-show': {
    label: 'ไม่มา',
    block: 'border-warn/25 bg-warn-bg text-ink',
    bar: 'bg-warn',
    badge: 'bg-warn-bg text-warn',
    dot: 'bg-warn',
  },
  cancelled: {
    label: 'ยกเลิก',
    block: 'border-dashed border-line-strong bg-surface-2/80 text-muted',
    bar: 'bg-line-strong',
    badge: 'bg-surface-2 text-muted',
    dot: 'bg-subtle',
  },
}
export const STATUS_ORDER = ['booked', 'done', 'no-show', 'cancelled']
export const statusMeta = (status) => STATUS[status] ?? STATUS.booked

// --- Thai calendar day (the shop's day, whatever the browser's timezone) ---
const thaiDateFormatter = new Intl.DateTimeFormat('en-CA', { timeZone: 'Asia/Bangkok' })
export const thaiToday = () => thaiDateFormatter.format(new Date()) // YYYY-MM-DD
export const thaiDateOf = (iso) => thaiDateFormatter.format(new Date(iso)) // Thai day an ISO time falls on
export const shiftDate = (date, days) => dayjs(date).add(days, 'day').format('YYYY-MM-DD')
export const isValidDate = (value) => /^\d{4}-\d{2}-\d{2}$/.test(value ?? '') && dayjs(value).isValid()

// "วันพุธที่ 23 ธ.ค. 2569" · short: "พ. 23 ธ.ค."
export const formatLongDate = (date) => dayjs(date).locale('th').format('วันddddที่ D MMM BBBB')
export const relativeDayLabel = (date) => {
  const today = thaiToday()
  if (date === today) return 'วันนี้'
  if (date === shiftDate(today, 1)) return 'พรุ่งนี้'
  if (date === shiftDate(today, -1)) return 'เมื่อวาน'
  return null
}

// Minutes from the start of `date` (Thai midnight) · works whatever timezone the ISO string carries
const dayStartMs = (date) => Date.parse(`${date}T00:00:00+07:00`)
export const minutesIntoDay = (iso, date) => Math.round((Date.parse(iso) - dayStartMs(date)) / 60000)
export const nowMinutes = (date) => Math.floor((Date.now() - dayStartMs(date)) / 60000)

// "10:00" in Thai time · an appointment that starts the day before shows its date too
const thaiTime = new Intl.DateTimeFormat('en-GB', { timeZone: 'Asia/Bangkok', hour: '2-digit', minute: '2-digit', hour12: false })
export const formatTime = (iso) => thaiTime.format(new Date(iso))
export const formatRange = (appointment) => `${formatTime(appointment.start_at)}–${formatTime(appointment.end_at)}`
export const durationLabel = (appointment) => {
  const minutes = Math.round((Date.parse(appointment.end_at) - Date.parse(appointment.start_at)) / 60000)
  const hours = Math.floor(minutes / 60)
  const rest = minutes % 60
  return [hours && `${hours} ชม.`, rest && `${rest} นาที`].filter(Boolean).join(' ') || '0 นาที'
}

export const customerName = (customer) => [customer?.fname, customer?.lname].filter(Boolean).join(' ') || '–'
// Nickname first — that's how staff call the customer at the counter
export const customerShortName = (customer) => customer?.nickname || customer?.fname || '–'

// Grid hours: the shop is open 10:00–20:00 every day; the grid stretches to fit any appointment outside them
const OPEN_HOUR = 10
const CLOSE_HOUR = 20
export function gridHours(appointments, date) {
  let start = OPEN_HOUR * 60
  let end = CLOSE_HOUR * 60
  appointments.forEach((appointment) => {
    start = Math.min(start, Math.max(0, minutesIntoDay(appointment.start_at, date)))
    end = Math.max(end, Math.min(24 * 60, minutesIntoDay(appointment.end_at, date)))
  })
  return { startHour: Math.floor(start / 60), endHour: Math.ceil(end / 60) }
}

// Columns: the rooms the booking form offers (open rooms of the branch) plus any other room
// that has an appointment this day (e.g. closed since) · natural Thai order "ห้อง 2" before "ห้อง 10"
export function roomColumns(rooms, appointments) {
  const byId = new Map(rooms.map((room) => [room.id, { id: room.id, room_name: room.room_name, is_active: room.is_active }]))
  appointments.forEach(({ room }) => {
    if (!byId.has(room.id)) byId.set(room.id, { id: room.id, room_name: room.room_name, is_active: room.is_active })
  })
  return [...byId.values()].sort((a, b) => a.room_name.localeCompare(b.room_name, 'th', { numeric: true }))
}

// Side-by-side lanes for appointments that overlap in one room (cancelled / no-show don't block the room,
// so they can sit on top of a booking). Returns [{ appointment, lane, lanes }] — lanes = width divisor.
export function layoutLanes(appointments) {
  const sorted = [...appointments].sort((a, b) => Date.parse(a.start_at) - Date.parse(b.start_at) || Date.parse(b.end_at) - Date.parse(a.end_at))
  const placed = []
  let cluster = []
  let clusterEnd = -Infinity
  let laneEnds = []

  const closeCluster = () => {
    const lanes = laneEnds.length
    cluster.forEach((item) => placed.push({ ...item, lanes }))
    cluster = []
    laneEnds = []
  }

  sorted.forEach((appointment) => {
    const start = Date.parse(appointment.start_at)
    const end = Date.parse(appointment.end_at)
    if (start >= clusterEnd) closeCluster()
    let lane = laneEnds.findIndex((laneEnd) => laneEnd <= start)
    if (lane < 0) {
      lane = laneEnds.length
      laneEnds.push(end)
    } else {
      laneEnds[lane] = end
    }
    cluster.push({ appointment, lane })
    clusterEnd = Math.max(clusterEnd, end)
  })
  closeCluster()
  return placed
}

export function countByStatus(appointments) {
  const counts = { booked: 0, done: 0, 'no-show': 0, cancelled: 0 }
  appointments.forEach((appointment) => {
    counts[appointment.status] = (counts[appointment.status] ?? 0) + 1
  })
  return counts
}

// --- Booking form ---
export const OPEN_MINUTES = OPEN_HOUR * 60
export const CLOSE_MINUTES = CLOSE_HOUR * 60
export const SLOT_MINUTES = 15
const DAY_MINUTES = 24 * 60
export const MAX_NOTE_CHARS = 500 // backend limit, counted in characters
export const charCount = (text) => Array.from(text).length

// "10:30" ↔ 630
export const hhmm = (minutes) => `${String(Math.floor(minutes / 60)).padStart(2, '0')}:${String(minutes % 60).padStart(2, '0')}`
// Clock time of an end that may run past midnight: 1470 → "00:30"
export const hhmmOfDay = (minutes) => hhmm(minutes % DAY_MINUTES)
// Thai wall time of `date` → RFC 3339 for the API · minutes past midnight land on the next day
export const toApiTime = (date, minutes) =>
  `${shiftDate(date, Math.floor(minutes / DAY_MINUTES))}T${hhmmOfDay(minutes)}:00+07:00`

// Start times 10:00, 10:15 … 19:45 (the last slot that still fits 15 minutes before closing)
const START_OPTIONS = Array.from(
  { length: (CLOSE_MINUTES - OPEN_MINUTES) / SLOT_MINUTES },
  (_, index) => OPEN_MINUTES + index * SLOT_MINUTES,
)
// While editing, `original` { start, length } stays selectable even if it is off the slots or outside opening hours
export const startOptions = (original) =>
  !original || START_OPTIONS.includes(original.start)
    ? START_OPTIONS
    : [...START_OPTIONS, original.start].sort((a, b) => a - b)
const DURATIONS = [30, 45, 60, 75, 90, 120, 150, 180, 240]
// Only lengths that end by closing time (20:00) · always at least the slot that's left
export const durationOptions = (start, original) => {
  const fits = DURATIONS.filter((minutes) => start + minutes <= CLOSE_MINUTES)
  if (original && !fits.includes(original.length) && (start === original.start || start + original.length <= CLOSE_MINUTES)) {
    fits.push(original.length)
    fits.sort((a, b) => a - b)
  }
  return fits.length ? fits : [CLOSE_MINUTES - start]
}
export const formatDuration = (minutes) =>
  [Math.floor(minutes / 60) && `${Math.floor(minutes / 60)} ชม.`, minutes % 60 && `${minutes % 60} นาที`].filter(Boolean).join(' ')

// Round down to a slot and keep it inside opening hours (clicking the grid at 14:37 → 14:30)
export const snapStart = (minutes) =>
  Math.min(Math.max(Math.floor(minutes / SLOT_MINUTES) * SLOT_MINUTES, OPEN_MINUTES), CLOSE_MINUTES - SLOT_MINUTES)

// First slot that hasn't started yet when booking today · 10:00 on other days
export const defaultStart = (date) => {
  if (date !== thaiToday()) return OPEN_MINUTES
  const next = Math.ceil(nowMinutes(date) / SLOT_MINUTES) * SLOT_MINUTES
  return next >= CLOSE_MINUTES ? OPEN_MINUTES : Math.max(next, OPEN_MINUTES)
}

// Appointments in `roomId` that would block [start, end) — booked / done only, like the database rule
export function clashes(appointments, date, roomId, start, end) {
  return appointments.filter(
    (appointment) =>
      appointment.room.id === roomId &&
      (appointment.status === 'booked' || appointment.status === 'done') &&
      minutesIntoDay(appointment.start_at, date) < end &&
      minutesIntoDay(appointment.end_at, date) > start,
  )
}
