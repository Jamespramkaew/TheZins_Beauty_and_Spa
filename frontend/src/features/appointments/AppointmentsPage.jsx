import { useMemo, useState } from 'react'
import { FiInfo, FiPlus, FiRefreshCw } from 'react-icons/fi'
import { Link, useSearchParams } from 'react-router-dom'
import { appointmentApi } from '../../api/appointmentApi'
import { branchApi } from '../../api/branchApi'
import { roomApi } from '../../api/roomApi'
import Toggle from '../../components/ui/Toggle'
import { useAuth } from '../../hooks/useAuth'
import { useEmployees } from '../../hooks/useEmployees'
import { useQuery } from '../../hooks/useQuery'
import { formatNumber } from '../../utils/format'
import { filterSelectClass, primaryButtonClass } from '../stocks/components/styles'
import { EmptyState, InfoBox, LoadError } from '../stocks/components/ui'
import AgendaList from './components/AgendaList'
import AppointmentActionDialog from './components/AppointmentActionDialog'
import AppointmentDrawer from './components/AppointmentDrawer'
import BookingFormModal from './components/BookingFormModal'
import DayNavigator from './components/DayNavigator'
import ScheduleGrid from './components/ScheduleGrid'
import {
  countByStatus,
  defaultStart,
  formatLongDate,
  isValidDate,
  relativeDayLabel,
  roomColumns,
  STATUS,
  STATUS_ORDER,
  thaiDateOf,
  thaiToday,
} from './appointmentUtils'

// Daily schedule of one branch: rooms × time. Branch accounts see their own branch and book from here
// (button or a click on an empty slot) and manage them from the drawer; admin picks a branch and only looks —
// the API lets branch accounts book and change.
// ?date= and ?branch= live in the URL so a refresh keeps the view.
function AppointmentsPage() {
  const { user } = useAuth()
  const isAdmin = user.role === 'admin'
  const isBranch = user.role === 'branch' && Boolean(user.branch_id)
  const [searchParams, setSearchParams] = useSearchParams()
  const [showCancelled, setShowCancelled] = useState(false)
  const [openId, setOpenId] = useState(null)
  const [booking, setBooking] = useState(null) // { date, roomId?, start } while the form is open for a new one
  const [editing, setEditing] = useState(null) // appointment being edited in the form
  const [acting, setActing] = useState(null) // { action, appointment } while the confirm dialog is open

  const dateParam = searchParams.get('date')
  const date = isValidDate(dateParam) ? dateParam : thaiToday()

  const branchesQuery = useQuery(branchApi.getAll, {})
  const branches = useMemo(
    () => [...(branchesQuery.data ?? [])].sort((a, b) => a.code.localeCompare(b.code)),
    [branchesQuery.data],
  )
  const branchParam = searchParams.get('branch')
  const branchId = isAdmin
    ? branches.some((branch) => branch.id === branchParam)
      ? branchParam
      : (branches[0]?.id ?? '')
    : user.branch_id
  const branch = branches.find((item) => item.id === branchId)

  const rooms = useQuery(roomApi.getAll, isAdmin ? { branch_id: branchId } : {}, { enabled: Boolean(branchId) })
  const day = useQuery(appointmentApi.getDay, isAdmin ? { date, branch_id: branchId } : { date }, {
    enabled: Boolean(branchId),
  })

  const all = useMemo(() => day.data?.appointments ?? [], [day.data])
  const counts = countByStatus(all)
  const shown = showCancelled ? all : all.filter((appointment) => appointment.status !== 'cancelled')
  const columns = useMemo(() => roomColumns(rooms.data ?? [], all), [rooms.data, all])
  const opened = all.find((appointment) => appointment.id === openId)
  const { employees, status: employeeStatus } = useEmployees(isBranch ? user.branch_id : null, false)
  const openRooms = columns.filter((room) => room.is_active && (rooms.data ?? []).some((item) => item.id === room.id))
  const today = thaiToday()
  // Past days are history: no booking from the grid; the button jumps to today
  const canBookHere = isBranch && date >= today

  const loadError = day.error || rooms.error || (isAdmin && branchesQuery.error)
  const loaded = day.loaded && rooms.loaded
  const busy = day.loading || rooms.loading
  const relative = relativeDayLabel(date)

  const setParam = (key, value) =>
    setSearchParams(
      (params) => {
        const next = new URLSearchParams(params)
        if (value) next.set(key, value)
        else next.delete(key)
        return next
      },
      { replace: true },
    )
  const reload = () => {
    day.reload()
    rooms.reload()
    if (branchesQuery.error) branchesQuery.reload()
  }

  const startBooking = (preset = {}) => {
    const bookingDate = preset.date ?? (date >= today ? date : today)
    setBooking({ date: bookingDate, start: defaultStart(bookingDate), ...preset })
  }
  const closeForm = (stale) => {
    setBooking(null)
    setEditing(null)
    if (stale) day.reload()
  }
  // Booked or edited: follow it to its day and show it in the drawer
  const onSaved = (appointment) => {
    closeForm()
    const savedDate = thaiDateOf(appointment.start_at)
    if (savedDate === date) day.reload()
    else setParam('date', savedDate === today ? '' : savedDate)
    setOpenId(appointment.id)
  }
  const onActionDone = (action) => {
    setActing(null)
    if (action === 'delete') setOpenId(null)
    day.reload()
  }

  return (
    <div className="mx-auto max-w-[1400px] space-y-5">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="text-[28px] font-bold tracking-tight text-ink">คิวรายวัน</h1>
          <p className="mt-1 flex flex-wrap items-center gap-2 text-sm text-muted">
            {formatLongDate(date)}
            {relative && (
              <span className="rounded-full bg-gold-bg px-2 py-0.5 text-xs font-medium text-gold-ink">{relative}</span>
            )}
            {branch && (
              <span>
                · {branch.code} {branch.name}
              </span>
            )}
          </p>
        </div>
        {isBranch && (
          <button type="button" onClick={() => startBooking()} disabled={!loaded} className={primaryButtonClass}>
            <FiPlus className="size-4" />
            จองคิว
          </button>
        )}
      </div>

      <div className="flex flex-wrap items-center gap-3 rounded-card border border-line bg-white p-3">
        <DayNavigator date={date} onChange={(value) => setParam('date', value === thaiToday() ? '' : value)} />
        {isAdmin && (
          <select
            value={branchId}
            onChange={(event) => setParam('branch', event.target.value)}
            aria-label="เลือกสาขา"
            disabled={branches.length === 0}
            className={filterSelectClass}
          >
            {branches.map((item) => (
              <option key={item.id} value={item.id}>
                {item.code} · {item.name}
              </option>
            ))}
          </select>
        )}
        <div className="flex flex-1 flex-wrap items-center justify-end gap-3">
          <Toggle checked={showCancelled} onChange={setShowCancelled} label="แสดงคิวที่ยกเลิก">
            <span className="text-muted">
              แสดงคิวที่ยกเลิก
              {counts.cancelled > 0 && <span className="ml-1 text-subtle tabular-nums">({formatNumber(counts.cancelled)})</span>}
            </span>
          </Toggle>
          <button
            type="button"
            onClick={reload}
            disabled={busy}
            aria-label="โหลดคิวใหม่"
            className="flex size-10 items-center justify-center rounded-control border border-line-strong bg-white text-muted transition hover:bg-surface-2 hover:text-ink focus-visible:ring-3 focus-visible:ring-chart/20 focus-visible:outline-none disabled:opacity-60"
          >
            <FiRefreshCw className={`size-4 ${busy && loaded ? 'animate-spin' : ''}`} />
          </button>
        </div>
      </div>

      {loaded && !loadError && <StatusSummary counts={counts} />}

      <div aria-busy={busy} className={`transition-opacity ${busy && loaded ? 'opacity-60' : ''}`}>
        {loadError ? (
          <LoadError error={loadError} onRetry={reload} />
        ) : !branchId && branchesQuery.loaded ? (
          <EmptyState title="ยังไม่มีสาขาที่เปิดใช้งาน" />
        ) : !loaded ? (
          <SkeletonSchedule />
        ) : columns.length === 0 ? (
          <EmptyState
            title="สาขานี้ยังไม่มีห้อง"
            detail={isAdmin ? <NoRoomsHint /> : 'ติดต่อผู้ดูแลระบบให้เพิ่มห้องก่อน จึงจะจองคิวได้'}
          />
        ) : (
          <>
            {shown.length === 0 && (
              <div className="mb-3">
                <InfoBox icon={FiInfo}>
                  {all.length === 0 ? 'ยังไม่มีคิวในวันนี้' : 'วันนี้มีแต่คิวที่ยกเลิก — เปิด “แสดงคิวที่ยกเลิก” เพื่อดู'}
                  {all.length === 0 && canBookHere && ' — กด “จองคิว” หรือกดช่องว่างในตารางเพื่อจอง'}
                </InfoBox>
              </div>
            )}
            <div className="hidden md:block">
              <ScheduleGrid
                date={date}
                rooms={columns}
                appointments={shown}
                onOpen={(appointment) => setOpenId(appointment.id)}
                onSlot={canBookHere ? (roomId, start) => startBooking({ date, roomId, start }) : undefined}
              />
            </div>
            <div className="md:hidden">
              <AgendaList appointments={shown} onOpen={(appointment) => setOpenId(appointment.id)} />
            </div>
          </>
        )}
      </div>

      {/* Before the drawer it opens on top of: when both close at once, Modal must undo its scroll lock first */}
      {acting && (
        <AppointmentActionDialog
          action={acting.action}
          appointment={acting.appointment}
          onClose={(stale) => {
            setActing(null)
            if (stale) day.reload()
          }}
          onDone={onActionDone}
        />
      )}

      {/* The edit form takes the drawer's place; the drawer comes back when the form closes */}
      {opened && !editing && (
        <AppointmentDrawer
          key={opened.status} // its buttons vanish once closed: remount so focus stays inside and Esc still works
          appointment={opened}
          date={date}
          canManage={isBranch}
          onClose={() => setOpenId(null)}
          onEdit={() => setEditing(opened)}
          onAction={(action) => setActing({ action, appointment: opened })}
        />
      )}

      {(booking || editing) && (
        <BookingFormModal
          preset={booking}
          editing={editing}
          rooms={openRooms}
          employees={employees}
          employeeStatus={employeeStatus}
          day={{ date, appointments: all }}
          branchName={branch ? `${branch.code} · ${branch.name}` : ''}
          onClose={closeForm}
          onSaved={onSaved}
        />
      )}
    </div>
  )
}

function NoRoomsHint() {
  return (
    <>
      เพิ่มห้องได้ที่หน้า{' '}
      <Link to="/rooms" className="font-medium text-primary hover:underline">
        Rooms
      </Link>
    </>
  )
}

// Count per status · doubles as the colour legend of the grid
function StatusSummary({ counts }) {
  const active = counts.booked + counts.done + counts['no-show']
  return (
    <dl className="flex flex-wrap items-center gap-2 text-sm">
      <div className="flex items-baseline gap-1.5 pr-2">
        <dt className="text-muted">คิวทั้งหมด</dt>
        <dd className="text-lg font-bold text-ink tabular-nums">{formatNumber(active)}</dd>
      </div>
      {STATUS_ORDER.map((status) => (
        <div
          key={status}
          className={`flex items-center gap-1.5 rounded-full border border-line bg-white px-2.5 py-1 ${counts[status] === 0 ? 'opacity-60' : ''}`}
        >
          <span aria-hidden="true" className={`size-2 rounded-full ${STATUS[status].dot}`} />
          <dt className="text-muted">{STATUS[status].label}</dt>
          <dd className="font-semibold text-ink tabular-nums">{formatNumber(counts[status])}</dd>
        </div>
      ))}
    </dl>
  )
}

function SkeletonSchedule() {
  return (
    <div aria-busy="true" aria-label="กำลังโหลด" className="overflow-hidden rounded-card border border-line bg-white">
      <div className="flex gap-3 border-b border-line bg-surface/60 p-3 pl-16">
        {[0, 1, 2].map((index) => (
          <div key={index} className="h-6 flex-1 animate-pulse rounded bg-surface-2" />
        ))}
      </div>
      <div className="flex gap-3 p-3 pl-16">
        {[[10, 16], [40, 20], [24, 30]].map(([top, height], index) => (
          <div key={index} className="relative h-[420px] flex-1">
            <div className="absolute inset-x-0 animate-pulse rounded-lg bg-surface-2" style={{ top: `${top}%`, height: `${height}%` }} />
          </div>
        ))}
      </div>
    </div>
  )
}

export default AppointmentsPage
