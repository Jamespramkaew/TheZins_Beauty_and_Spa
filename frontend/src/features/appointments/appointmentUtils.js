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
