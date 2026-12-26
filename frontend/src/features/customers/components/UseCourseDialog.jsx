import { useEffect, useId, useRef, useState } from 'react'
import { FiCheckCircle, FiRefreshCw } from 'react-icons/fi'
import { employeeApi } from '../../../api/employeeApi'
import { serviceUsageApi } from '../../../api/serviceUsageApi'
import Modal from '../../../components/Modal'
import { useQuery } from '../../../hooks/useQuery'
import { useToast } from '../../../hooks/useToast'
import { formatBaht, formatNumber } from '../../../utils/format'
import { newRequestId } from '../../../utils/requestId'
import { isUnknownResult, mapRecordUsageError } from '../serviceUsageErrors'
import { MAX_STAFF, apiSatang, fromSatang, previewCommissions, toSatang } from '../serviceUsageUtils'

const MODES = [
  { value: 'each', label: 'ได้เต็มทุกคน' },
  { value: 'split', label: 'หารเท่ากัน' },
  { value: 'custom', label: 'กำหนดเอง' },
]

const bahtOf = (satang) => formatBaht(satang / 100)

// Record one use of a course. course = one row of GET /customers/:id/courses
function UseCourseDialog({ course, onClose, onUsed }) {
  const toast = useToast()
  const titleId = useId()
  // One id for the whole life of the dialog: a retry after an error or timeout reuses it,
  // so the backend records the visit once even if the first request actually went through
  const [requestId] = useState(newRequestId)
  const employees = useQuery(employeeApi.getAll, {})
  const [selected, setSelected] = useState([]) // employee ids in click order (first = gets the split remainder)
  const [mode, setMode] = useState('each')
  const [customAmounts, setCustomAmounts] = useState({}) // employee id → text typed
  const [note, setNote] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [errorLines, setErrorLines] = useState([])
  // uncertain = the last request got no response (timeout / connection lost), so it may already be saved:
  // the form locks and "ยืนยันซ้ำ" resends exactly sentPayload (same request_id → the backend records it once)
  const [uncertain, setUncertain] = useState(false)
  // hadError = at least one request failed; on close the page reloads courses and history to be sure
  const [hadError, setHadError] = useState(false)
  const sentPayload = useRef(null)
  // A result can arrive after the dialog is gone (e.g. the user left the page): report it by toast instead
  const mounted = useRef(true)
  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
    }
  }, [])
  const locked = submitting || uncertain

  const serviceComm = apiSatang(course.service_comm)
  const people = employees.data ?? []
  const nameOf = (id) => people.find((person) => person.id === id)?.name ?? ''

  const toggle = (id) => {
    setSelected((current) => {
      if (current.includes(id)) return current.filter((value) => value !== id)
      if (current.length >= MAX_STAFF) return current
      return [...current, id]
    })
  }

  const preview = mode === 'custom' ? null : previewCommissions(mode, selected.length, serviceComm)
  const customSatang = selected.map((id) => toSatang(customAmounts[id]))
  const customValid = customSatang.every((value) => value !== null)
  const customTotal = customValid ? customSatang.reduce((sum, value) => sum + value, 0) : null
  const canSubmit =
    !submitting &&
    (uncertain || (selected.length >= 1 && (mode !== 'custom' || (customValid && customTotal === serviceComm))))

  const close = () => onClose({ hadError })

  const submit = async () => {
    if (submitting) return
    // Resend the stored payload as is when the first result is unknown; never rebuild it from state
    const payload = uncertain
      ? sentPayload.current
      : {
          order_item_id: course.order_item_id,
          request_id: requestId,
          commission_mode: mode,
          staff: selected.map((id, index) =>
            mode === 'custom' ? { employee_id: id, commission: fromSatang(customSatang[index]) } : { employee_id: id },
          ),
          note: note.trim(),
        }
    sentPayload.current = payload
    const staffNames = payload.staff.map((person) => nameOf(person.employee_id))
    setSubmitting(true)
    setErrorLines([])

    let result
    try {
      const response = await serviceUsageApi.recordUsage(payload)
      result = response.data
    } catch (error) {
      const lines = mapRecordUsageError(error, staffNames)
      if (!mounted.current) {
        // "ยืนยันซ้ำ" is gone with the dialog, so point to the history instead
        if (isUnknownResult(error)) {
          toast.error(
            `ใช้คอร์ส “${course.course_name}” ยังไม่ทราบผล`,
            'ไม่แน่ใจว่าบันทึกแล้วหรือยัง กรุณาเช็กในประวัติการใช้ก่อนกดใช้อีกครั้ง',
          )
        } else {
          toast.error(`ใช้คอร์ส “${course.course_name}” ไม่สำเร็จ`, lines.join(' '))
        }
        return
      }
      setHadError(true)
      // A response (400 and so on) means it was surely not saved, so the form unlocks again
      setUncertain(isUnknownResult(error))
      setErrorLines(lines)
      setSubmitting(false)
      return
    }

    toast.success('บันทึกแล้ว', `${course.course_name} เหลือ ${formatNumber(result.remaining)} ครั้ง`)
    if (result.warnings?.length > 0) {
      // The visit is saved; this only asks staff to open a container
      toast.warning(
        'สาขานี้ยังไม่มีกระปุกที่เปิดอยู่',
        `${result.warnings.map((warning) => warning.stock_name).join(', ')} — การใช้คอร์สบันทึกแล้ว`,
        { action: { label: 'ไปเปิดกระปุก', to: '/stocks' }, duration: null },
      )
    }
    onUsed(result)
  }

  return (
    // Modal calls onClose on Esc / backdrop; ignore it while the request is in flight
    <Modal onClose={submitting ? () => {} : close} labelledBy={titleId} fullScreenOnMobile className="max-w-[560px]">
      <div className="border-b border-line px-6 py-5">
        <h2 id={titleId} className="text-lg font-bold text-ink [overflow-wrap:anywhere]">
          ใช้คอร์ส “{course.course_name}”
        </h2>
        <p className="mt-1 text-sm text-muted">
          บิล {course.order_no} · เหลือ {formatNumber(course.remaining)} ครั้ง · ค่ามือต่อครั้ง {bahtOf(serviceComm)}
        </p>
      </div>

      <div className="flex-1 space-y-5 overflow-y-auto px-6 py-5">
        <fieldset>
          <legend className="text-sm font-semibold text-ink">
            พนักงานที่ทำ <span className="font-normal text-muted">(1–{MAX_STAFF} คน · คนแรกเป็นผู้ตัดสต็อก)</span>
          </legend>
          <EmployeePicker query={employees} selected={selected} onToggle={toggle} disabled={locked} />
        </fieldset>

        <fieldset>
          <legend className="text-sm font-semibold text-ink">ค่ามือ</legend>
          <div className="mt-2 flex flex-wrap gap-2">
            {MODES.map((item) => (
              <label
                key={item.value}
                className={`flex cursor-pointer items-center gap-2 rounded-control border px-3 py-2 text-sm transition ${
                  mode === item.value ? 'border-primary bg-surface-2 font-semibold' : 'border-line-strong hover:bg-surface-2'
                }`}
              >
                <input
                  type="radio"
                  name={`${titleId}-mode`}
                  value={item.value}
                  checked={mode === item.value}
                  onChange={() => setMode(item.value)}
                  disabled={locked}
                  className="size-4 accent-primary"
                />
                {item.label}
              </label>
            ))}
          </div>

          {selected.length > 0 && (
            <ul className="mt-3 divide-y divide-line rounded-control border border-line">
              {selected.map((id, index) => (
                <li key={id} className="flex items-center justify-between gap-3 px-3 py-2 text-sm">
                  <span className="min-w-0 [overflow-wrap:anywhere]">
                    {index + 1}. {nameOf(id)}
                  </span>
                  {mode === 'custom' ? (
                    <input
                      type="text"
                      inputMode="decimal"
                      aria-label={`ค่ามือของ ${nameOf(id)}`}
                      value={customAmounts[id] ?? ''}
                      onChange={(event) => setCustomAmounts((current) => ({ ...current, [id]: event.target.value }))}
                      disabled={locked}
                      placeholder="0.00"
                      className={`h-9 w-28 rounded-control border px-2 text-right ${
                        customAmounts[id] && toSatang(customAmounts[id]) === null ? 'border-error-strong' : 'border-input'
                      }`}
                    />
                  ) : (
                    <span className="font-semibold text-ink">{bahtOf(preview[index])}</span>
                  )}
                </li>
              ))}
            </ul>
          )}

          {mode === 'custom' && selected.length > 0 && (
            <p
              className={`mt-2 text-sm ${customTotal === serviceComm ? 'text-muted' : 'font-semibold text-danger'}`}
              aria-live="polite"
            >
              {customValid
                ? `รวม ${bahtOf(customTotal)} / ต้องเท่ากับ ${bahtOf(serviceComm)}`
                : 'กรอกค่ามือทุกคน เป็นตัวเลขไม่ติดลบ ทศนิยมไม่เกิน 2 ตำแหน่ง'}
            </p>
          )}
        </fieldset>

        <label className="block text-sm">
          <span className="font-semibold text-ink">
            หมายเหตุ <span className="font-normal text-muted">(ไม่บังคับ)</span>
          </span>
          <textarea
            value={note}
            onChange={(event) => setNote(event.target.value)}
            disabled={locked}
            rows={2}
            className="mt-2 w-full rounded-control border border-input px-3 py-2"
          />
        </label>

        {errorLines.length > 0 && (
          <div role="alert" className="rounded-control border border-danger/20 bg-danger-bg/50 px-4 py-3 text-sm text-danger">
            {errorLines.map((line) => (
              <p key={line}>{line}</p>
            ))}
          </div>
        )}
      </div>

      <div className="flex flex-wrap justify-end gap-2.5 border-t border-line px-6 py-4">
        <button
          type="button"
          onClick={close}
          disabled={submitting}
          className="h-10 rounded-control border border-line-strong px-4 text-sm font-medium text-ink transition hover:bg-surface-2 disabled:opacity-60"
        >
          ยกเลิก
        </button>
        <button
          type="button"
          onClick={submit}
          disabled={!canSubmit}
          className="flex h-10 items-center gap-2 rounded-control bg-primary px-4 text-sm font-semibold text-white transition hover:bg-[#4d1621] disabled:opacity-60"
        >
          <FiCheckCircle className="size-4" />
          {submitting ? 'กำลังบันทึก…' : uncertain ? 'ยืนยันซ้ำ' : 'ยืนยันการใช้'}
        </button>
      </div>
    </Modal>
  )
}

function EmployeePicker({ query, selected, onToggle, disabled }) {
  if (query.error) {
    return (
      <div role="alert" className="mt-2 flex items-center justify-between gap-3 rounded-control bg-danger-bg/50 px-3 py-2 text-sm">
        <span className="text-ink">โหลดรายชื่อพนักงานไม่สำเร็จ</span>
        <button
          type="button"
          onClick={query.reload}
          className="flex h-8 items-center gap-1.5 rounded-control border border-line-strong bg-white px-3 font-medium text-ink hover:bg-surface-2"
        >
          <FiRefreshCw className="size-3.5" />
          ลองใหม่
        </button>
      </div>
    )
  }
  if (!query.loaded) return <p className="mt-2 text-sm text-muted">กำลังโหลดรายชื่อพนักงาน…</p>
  if (query.data.length === 0) return <p className="mt-2 text-sm text-muted">สาขานี้ยังไม่มีพนักงาน</p>

  const full = selected.length >= MAX_STAFF
  return (
    <div className="mt-2 flex flex-wrap gap-2">
      {query.data.map((person) => {
        const order = selected.indexOf(person.id)
        const checked = order !== -1
        return (
          <label
            key={person.id}
            className={`flex cursor-pointer items-center gap-2 rounded-control border px-3 py-2 text-sm transition ${
              checked ? 'border-primary bg-surface-2 font-semibold' : 'border-line-strong hover:bg-surface-2'
            } ${!checked && full ? 'cursor-not-allowed opacity-50' : ''}`}
          >
            <input
              type="checkbox"
              checked={checked}
              onChange={() => onToggle(person.id)}
              disabled={disabled || (!checked && full)}
              className="size-4 accent-primary"
            />
            {checked && <span className="text-xs text-muted">{order + 1}</span>}
            {person.name}
          </label>
        )
      })}
    </div>
  )
}

export default UseCourseDialog
