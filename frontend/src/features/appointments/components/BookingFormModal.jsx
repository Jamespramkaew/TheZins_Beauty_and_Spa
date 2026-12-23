import { useId, useRef, useState } from 'react'
import { FiAlertCircle, FiAlertTriangle, FiCheckCircle } from 'react-icons/fi'
import { appointmentApi } from '../../../api/appointmentApi'
import Modal from '../../../components/Modal'
import { useToast } from '../../../hooks/useToast'
import CustomerPicker from '../../orders/components/CustomerPicker'
import { inputClass, outlineButtonClass, primaryButtonClass } from '../../stocks/components/styles'
import { Field, ModalHeader } from '../../stocks/components/ui'
import { mapBookingError, mapChangeError } from '../appointmentErrors'
import {
  charCount,
  clashes,
  customerName,
  customerShortName,
  durationOptions,
  formatDuration,
  formatRange,
  hhmm,
  hhmmOfDay,
  isValidDate,
  MAX_NOTE_CHARS,
  minutesIntoDay,
  nowMinutes,
  startOptions,
  thaiDateOf,
  thaiToday,
  toApiTime,
} from '../appointmentUtils'

// Form values of an existing appointment
function valuesOf(appointment) {
  const date = thaiDateOf(appointment.start_at)
  const start = minutesIntoDay(appointment.start_at, date)
  return { date, start, length: minutesIntoDay(appointment.end_at, date) - start, roomId: appointment.room.id }
}
const sameIds = (a, b) => a.length === b.length && a.every((id) => b.includes(id))

// Book an appointment, or edit one that is still booked (branch accounts only).
//   preset     { date, roomId, start } — from the button (date of the page) or a click on an empty slot
//   editing    the appointment to edit (instead of preset) — only the fields that changed are sent
//   rooms      open rooms of the branch
//   employees  + employeeStatus from useEmployees()
//   day        { date, appointments } already on screen — warns about a clash before asking the server
//   onClose    (stale) — stale = someone else already closed or deleted the appointment: reload the page
//   onSaved    (appointment) — booked or edited
function BookingFormModal({ preset, editing, rooms: openRooms, employees, employeeStatus, day, branchName, onClose, onSaved }) {
  const toast = useToast()
  const formId = useId()
  const titleId = `${formId}-title`
  const closeRef = useRef(null)
  const [original] = useState(() => (editing ? valuesOf(editing) : null))
  const initial = original ?? preset
  const [customer, setCustomer] = useState(editing?.customer ?? null)
  const [date, setDate] = useState(initial.date)
  const [roomId, setRoomId] = useState(initial.roomId ?? openRooms[0]?.id ?? '')
  const [start, setStart] = useState(initial.start)
  const [duration, setDuration] = useState(original?.length ?? 60)
  const [staffIds, setStaffIds] = useState(() => editing?.staff.map((person) => person.id) ?? [])
  const [note, setNote] = useState(editing?.note ?? '')
  const [errors, setErrors] = useState({})
  const [serverError, setServerError] = useState(null)
  const [stale, setStale] = useState(false)
  const [submitting, setSubmitting] = useState(false)

  // A room closed since, or staff who left since, can stay on the appointment being edited
  const rooms = editing && !openRooms.some((item) => item.id === editing.room.id) ? [...openRooms, editing.room] : openRooms
  const people = editing
    ? [...employees, ...editing.staff.filter((person) => !employees.some((item) => item.id === person.id))]
    : employees

  const durations = durationOptions(start, original)
  const length = durations.includes(duration) ? duration : durations[durations.length - 1]
  const end = start + length
  const today = thaiToday()
  // Only the day on screen is known here; other days are checked by the server (409)
  const known = date === day.date
  const others = editing ? day.appointments.filter((item) => item.id !== editing.id) : day.appointments
  const blocking = known ? clashes(others, date, roomId, start, end) : []
  const room = rooms.find((item) => item.id === roomId)
  const timeChanged = !original || date !== original.date || start !== original.start || length !== original.length
  const changed =
    !editing ||
    timeChanged ||
    customer?.id !== editing.customer.id ||
    roomId !== editing.room.id ||
    note.trim() !== editing.note ||
    !sameIds(staffIds, editing.staff.map((person) => person.id))
  const close = () => onClose(stale)

  const clearError = (field) => setErrors((current) => (current[field] ? { ...current, [field]: undefined } : current))
  const toggleStaff = (id) => {
    clearError('staff')
    setStaffIds((current) => (current.includes(id) ? current.filter((item) => item !== id) : [...current, id]))
  }

  const validate = () => {
    const next = {}
    if (!customer) next.customer = 'กรุณาเลือกลูกค้า'
    if (!roomId) next.room = 'กรุณาเลือกห้อง'
    // An old appointment nobody closed can keep its time while other fields are edited, like the server allows
    if (!timeChanged) {
      if (blocking.length) next.time = 'ห้องนี้มีคิวในช่วงเวลานี้แล้ว — เลือกเวลาอื่นหรือห้องอื่น'
    } else if (!isValidDate(date) || date < today) next.time = 'เลือกวันที่ตั้งแต่วันนี้เป็นต้นไป'
    else if (date === today && end <= nowMinutes(date)) next.time = 'เวลานี้ผ่านไปแล้ว — เลือกเวลาใหม่'
    else if (blocking.length) next.time = 'ห้องนี้มีคิวในช่วงเวลานี้แล้ว — เลือกเวลาอื่นหรือห้องอื่น'
    if (charCount(note.trim()) > MAX_NOTE_CHARS) next.note = `หมายเหตุยาวได้ไม่เกิน ${MAX_NOTE_CHARS} ตัวอักษร`
    return next
  }

  // Only what changed, so an edit never overwrites a field someone else just updated
  const changes = () => ({
    ...(customer.id !== editing.customer.id && { customer_id: customer.id }),
    ...(roomId !== editing.room.id && { room_id: roomId }),
    ...(timeChanged && { start_at: toApiTime(date, start), end_at: toApiTime(date, end) }),
    ...(!sameIds(staffIds, editing.staff.map((person) => person.id)) && { staff_ids: staffIds }),
    ...(note.trim() !== editing.note && { note: note.trim() }),
  })

  const onSubmit = async (event) => {
    event.preventDefault()
    if (submitting || !changed || stale) return
    setServerError(null)
    const found = validate()
    setErrors(found)
    if (Object.values(found).some(Boolean)) return

    setSubmitting(true)
    try {
      const response = editing
        ? await appointmentApi.update(editing.id, changes())
        : await appointmentApi.create({
            customer_id: customer.id,
            room_id: roomId,
            start_at: toApiTime(date, start),
            end_at: toApiTime(date, end),
            staff_ids: staffIds,
            note: note.trim(),
          })
      const saved = response.data
      toast.success(
        editing ? 'แก้ไขคิวแล้ว' : 'จองคิวแล้ว',
        `${customerShortName(saved.customer)} · ${saved.room.room_name} ${formatRange(saved)}`,
      )
      onSaved(saved)
    } catch (error) {
      // Nothing was saved — keep everything the user picked
      const { field, message, stale: outdated } = editing ? mapChangeError(error) : mapBookingError(error)
      if (outdated) {
        setStale(true)
        closeRef.current?.focus() // the save button is about to be disabled
      }
      if (field) setErrors((current) => ({ ...current, [field]: message }))
      else setServerError(message)
      setSubmitting(false)
    }
  }

  return (
    <Modal onClose={close} labelledBy={titleId} fullScreenOnMobile className="sm:max-w-[600px]">
      <form onSubmit={onSubmit} noValidate className="flex min-h-0 flex-1 flex-col">
        <ModalHeader titleId={titleId} title={editing ? 'แก้ไข / เลื่อนคิว' : 'จองคิว'} subtitle={branchName} onClose={close} />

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

          <div>
            <p className="mb-1.5 text-sm font-medium text-ink">
              ลูกค้า<span className="ml-0.5 text-danger">*</span>
            </p>
            {customer ? (
              <div className="flex items-center justify-between gap-3 rounded-control border border-line bg-surface px-4 py-3">
                <div className="min-w-0">
                  <p className="font-semibold text-ink [overflow-wrap:anywhere]">
                    {customerName(customer)}
                    {customer.nickname && <span className="font-normal text-muted"> ({customer.nickname})</span>}
                  </p>
                  <p className="text-xs text-muted">
                    HN {customer.hn_no}
                    {customer.tel && ` · ${customer.tel}`}
                  </p>
                </div>
                <button
                  type="button"
                  onClick={() => setCustomer(null)}
                  className="shrink-0 rounded-control px-3 py-1.5 text-sm font-medium text-primary transition hover:bg-white"
                >
                  เปลี่ยน
                </button>
              </div>
            ) : (
              <CustomerPicker
                onPick={(picked) => {
                  setCustomer(picked)
                  clearError('customer')
                }}
              />
            )}
            {errors.customer && <p className="mt-1.5 text-xs text-danger">{errors.customer}</p>}
          </div>

          <div className="grid gap-4 sm:grid-cols-2">
            <Field id={`${formId}-date`} label="วันที่" required>
              <input
                id={`${formId}-date`}
                type="date"
                value={date}
                min={today}
                onChange={(event) => {
                  setDate(event.target.value)
                  clearError('time')
                }}
                className={inputClass(errors.time && !isValidDate(date))}
              />
            </Field>
            <Field id={`${formId}-room`} label="ห้อง" required error={errors.room}>
              <select
                id={`${formId}-room`}
                value={roomId}
                onChange={(event) => {
                  setRoomId(event.target.value)
                  clearError('room')
                  clearError('time')
                }}
                className={inputClass(errors.room)}
              >
                {rooms.length === 0 && <option value="">ไม่มีห้องที่เปิดใช้</option>}
                {rooms.map((item) => (
                  <option key={item.id} value={item.id}>
                    {item.room_name}
                    {item.is_active === false && ' (ปิดใช้แล้ว)'}
                  </option>
                ))}
              </select>
            </Field>
          </div>

          <div>
            <div className="grid gap-4 sm:grid-cols-2">
              <Field id={`${formId}-start`} label="เวลาเริ่ม" required>
                <select
                  id={`${formId}-start`}
                  value={start}
                  onChange={(event) => {
                    setStart(Number(event.target.value))
                    clearError('time')
                  }}
                  className={inputClass(errors.time)}
                >
                  {startOptions(original).map((minutes) => (
                    <option key={minutes} value={minutes}>
                      {hhmm(minutes)}
                    </option>
                  ))}
                </select>
              </Field>
              <Field id={`${formId}-duration`} label="ระยะเวลา" required>
                <select
                  id={`${formId}-duration`}
                  value={length}
                  onChange={(event) => {
                    setDuration(Number(event.target.value))
                    clearError('time')
                  }}
                  className={inputClass(errors.time)}
                >
                  {durations.map((minutes) => (
                    <option key={minutes} value={minutes}>
                      {formatDuration(minutes)}
                    </option>
                  ))}
                </select>
              </Field>
            </div>
            <Availability
              error={errors.time}
              known={known}
              blocking={blocking}
              range={`${hhmm(start)}–${hhmmOfDay(end)}`}
              submitLabel={editing ? 'บันทึก' : 'จอง'}
              roomName={room?.room_name}
            />
          </div>

          <div>
            <p className="mb-1.5 text-sm font-medium text-ink">
              พนักงาน <span className="font-normal text-subtle">(ไม่บังคับ · เลือกได้หลายคน)</span>
            </p>
            <StaffPicker
              employees={people}
              status={employeeStatus}
              errorHint={editing ? 'พนักงานในคิวจะคงเดิม' : 'จองโดยไม่ระบุพนักงานได้'}
              selected={staffIds}
              onToggle={toggleStaff}
            />
            {errors.staff && <p className="mt-1.5 text-xs text-danger">{errors.staff}</p>}
          </div>

          <Field
            id={`${formId}-note`}
            label="หมายเหตุ"
            optional
            hint={`เช่น อาการแพ้ สิ่งที่ลูกค้าขอ (${charCount(note.trim())}/${MAX_NOTE_CHARS})`}
            error={errors.note}
          >
            <textarea
              id={`${formId}-note`}
              rows={3}
              value={note}
              onChange={(event) => {
                setNote(event.target.value)
                clearError('note')
              }}
              className={`${inputClass(errors.note)} h-auto py-2.5`}
            />
          </Field>
        </div>

        <div className="flex justify-end gap-3 border-t border-line px-5 py-4 sm:px-6">
          {/* Not "ยกเลิก" while editing: next to an appointment that reads as cancelling it */}
          <button ref={closeRef} type="button" onClick={close} className={outlineButtonClass}>
            {stale ? 'ปิดหน้าต่าง' : editing ? 'ไม่แก้ไข' : 'ยกเลิก'}
          </button>
          {/* Not `disabled` while sending: a disabled button drops focus to <body> and Esc stops closing the form.
              onSubmit ignores repeat clicks instead. */}
          <button
            type="submit"
            disabled={rooms.length === 0 || !changed || stale}
            aria-disabled={submitting}
            className={`${primaryButtonClass} ${submitting ? 'cursor-wait opacity-70' : ''}`}
          >
            {editing ? (submitting ? 'กำลังบันทึก…' : 'บันทึก') : submitting ? 'กำลังจอง…' : 'จองคิว'}
          </button>
        </div>
      </form>
    </Modal>
  )
}

// One line under the time fields: server/validation error › clash on screen › free › nothing (other days)
function Availability({ error, known, blocking, range, roomName, submitLabel }) {
  if (error) {
    return (
      <p role="alert" className="mt-2 flex items-start gap-2 text-sm text-danger">
        <FiAlertCircle className="mt-0.5 size-4 shrink-0" />
        <span>
          {error}
          {blocking.length > 0 && <ClashList blocking={blocking} />}
        </span>
      </p>
    )
  }
  if (!known) return <p className="mt-2 text-xs text-muted">{range} · ระบบจะเช็กว่าห้องว่างตอนกด{submitLabel}</p>
  if (blocking.length) {
    return (
      <p className="mt-2 flex items-start gap-2 rounded-control bg-warn-bg px-3 py-2 text-sm text-warn">
        <FiAlertTriangle className="mt-0.5 size-4 shrink-0" />
        <span>
          {roomName} ไม่ว่างช่วง {range}
          <ClashList blocking={blocking} />
        </span>
      </p>
    )
  }
  return (
    <p className="mt-2 flex items-center gap-2 text-sm text-success">
      <FiCheckCircle className="size-4 shrink-0" />
      {roomName} ว่างช่วง {range}
    </p>
  )
}

function ClashList({ blocking }) {
  return (
    <span className="block text-xs">
      ทับคิว {blocking.map((appointment) => `${formatRange(appointment)} ของ ${customerShortName(appointment.customer)}`).join(', ')}
    </span>
  )
}

function StaffPicker({ employees, status, errorHint, selected, onToggle }) {
  if (status === 'loading') return <p className="text-sm text-muted">กำลังโหลดรายชื่อพนักงาน…</p>
  if (status === 'error') return <p className="text-sm text-danger">โหลดรายชื่อพนักงานไม่สำเร็จ — {errorHint}</p>
  if (employees.length === 0) return <p className="text-sm text-muted">ไม่มีพนักงานในสาขานี้</p>
  return (
    <div role="group" aria-label="เลือกพนักงาน" className="flex flex-wrap gap-2">
      {employees.map((employee) => {
        const on = selected.includes(employee.id)
        return (
          <button
            key={employee.id}
            type="button"
            aria-pressed={on}
            onClick={() => onToggle(employee.id)}
            className={`flex h-9 items-center gap-1.5 rounded-full border px-3.5 text-sm transition focus-visible:ring-3 focus-visible:ring-chart/20 focus-visible:outline-none ${
              on ? 'border-primary bg-primary text-white' : 'border-line-strong bg-white text-ink hover:bg-surface-2'
            }`}
          >
            {on && <FiCheckCircle className="size-3.5" />}
            {employee.name}
            {employee.is_active === false && ' (ลาออกแล้ว)'}
          </button>
        )
      })}
    </div>
  )
}

export default BookingFormModal
