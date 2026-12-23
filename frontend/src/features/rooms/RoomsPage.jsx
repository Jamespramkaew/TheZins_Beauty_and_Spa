import { useMemo, useState } from 'react'
import { FiPlus, FiSearch } from 'react-icons/fi'
import { branchApi } from '../../api/branchApi'
import { roomApi } from '../../api/roomApi'
import FilterGroup from '../../components/ui/FilterGroup'
import { useQuery } from '../../hooks/useQuery'
import { useToast } from '../../hooks/useToast'
import { filterSelectClass, primaryButtonClass } from '../stocks/components/styles'
import { EmptyState, LoadError, NoResults } from '../stocks/components/ui'
import BranchRoomsCard from './components/BranchRoomsCard'
import CloseRoomDialog from './components/CloseRoomDialog'
import RoomFormModal from './components/RoomFormModal'
import { mapToggleError } from './roomErrors'
import { branchesFor, countByStatus, filterRooms, groupByBranch, STATUS_FILTERS } from './roomUtils'

// Admin only (RequireAdmin in routes): rooms of every branch, grouped by branch.
// Add / rename / close / reopen · closing replaces delete so old bookings keep their room.
function RoomsPage() {
  const toast = useToast()
  const rooms = useQuery(roomApi.getAll, { active: 'all' })
  const openBranches = useQuery(branchApi.getAll, {})
  const [search, setSearch] = useState('')
  const [branchId, setBranchId] = useState('')
  const [status, setStatus] = useState('active')
  const [form, setForm] = useState(null) // { room } edit · { branchId } add
  const [closing, setClosing] = useState(null)
  const [togglingIds, setTogglingIds] = useState(() => new Set())

  const all = useMemo(() => rooms.data ?? [], [rooms.data])
  const branches = useMemo(() => branchesFor(all, openBranches.data ?? []), [all, openBranches.data])
  const filters = { search, branchId, status }
  const shown = filterRooms(all, filters)
  const counts = countByStatus(all, filters)
  // Open-rooms tab still lists every branch, so an empty one can get its first room.
  // Searching or looking at closed rooms hides branches with nothing to show.
  const filtered = Boolean(search.trim() || status === 'inactive')
  const canAdd = !filtered
  const groups = groupByBranch(branchId ? branches.filter((b) => b.id === branchId) : branches, all, shown, filtered)

  const loadError = rooms.error || openBranches.error
  const loaded = rooms.loaded && openBranches.loaded

  const setToggling = (id, on) =>
    setTogglingIds((ids) => {
      const next = new Set(ids)
      if (on) next.add(id)
      else next.delete(id)
      return next
    })

  // Closing asks first (CloseRoomDialog) · reopening is immediate
  const toggleActive = async (room) => {
    if (room.is_active) {
      setClosing(room)
      return
    }
    setToggling(room.id, true)
    try {
      await roomApi.update(room.id, { is_active: true })
      toast.success('เปิดใช้ห้องแล้ว', `“${room.room_name}” เลือกได้ตอนจองคิวอีกครั้ง`)
      rooms.reload()
    } catch (error) {
      toast.error('เปิดใช้ห้องไม่สำเร็จ', mapToggleError(error).message)
    } finally {
      setToggling(room.id, false)
    }
  }

  const clearFilters = () => {
    setSearch('')
    setBranchId('')
    setStatus('active')
  }

  const reloadAll = () => {
    rooms.reload()
    openBranches.reload()
  }

  return (
    <div className="mx-auto max-w-[1100px] space-y-6">
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 className="text-[28px] font-bold tracking-tight text-ink">ห้อง</h1>
          <p className="mt-1 text-sm text-muted">
            ห้องของแต่ละสาขาที่ใช้จองคิว — ปิดใช้แทนการลบ คิวเก่าของห้องจึงยังอยู่ครบ
          </p>
        </div>
        <button type="button" onClick={() => setForm({ branchId: branchId || '' })} disabled={!loaded} className={primaryButtonClass}>
          <FiPlus className="size-4" />
          เพิ่มห้อง
        </button>
      </div>

      <div className="flex flex-wrap items-center gap-3 rounded-card border border-line bg-white p-3">
        <label className="relative min-w-[200px] flex-1 sm:max-w-sm">
          <FiSearch className="pointer-events-none absolute top-1/2 left-3.5 size-4 -translate-y-1/2 text-subtle" />
          <input
            type="search"
            value={search}
            onChange={(event) => setSearch(event.target.value)}
            placeholder="ค้นหาชื่อห้อง"
            aria-label="ค้นหาชื่อห้อง"
            className="h-10 w-full rounded-control border border-line-strong bg-white pr-3 pl-10 text-sm placeholder:text-subtle focus:border-chart/40 focus:ring-3 focus:ring-chart/10 focus:outline-none"
          />
        </label>
        <select value={branchId} onChange={(event) => setBranchId(event.target.value)} aria-label="กรองตามสาขา" className={filterSelectClass}>
          <option value="">ทุกสาขา</option>
          {branches.map((branch) => (
            <option key={branch.id} value={branch.id}>
              {branch.code} · {branch.name}
              {branch.is_active ? '' : ' (ปิดใช้งาน)'}
            </option>
          ))}
        </select>
        <FilterGroup label="กรองตามสถานะ" options={STATUS_FILTERS} value={status} counts={counts} onChange={setStatus} />
      </div>

      <div aria-busy={rooms.loading} className={`space-y-5 transition-opacity ${rooms.loading && rooms.loaded ? 'opacity-60' : ''}`}>
        {loadError ? (
          <LoadError error={loadError} onRetry={reloadAll} />
        ) : !loaded ? (
          <SkeletonBranches />
        ) : branches.length === 0 ? (
          <EmptyState title="ยังไม่มีสาขาที่เปิดใช้งาน" detail="ต้องมีสาขาก่อนจึงจะเพิ่มห้องได้" />
        ) : groups.length === 0 ? (
          <NoResults onClear={clearFilters} />
        ) : (
          groups.map((group) => (
            <BranchRoomsCard
              key={group.branch.id}
              branch={group.branch}
              rooms={group.rooms}
              openCount={group.openCount}
              closedCount={group.closedCount}
              togglingIds={togglingIds}
              onAdd={canAdd ? (branch) => setForm({ branchId: branch.id }) : undefined}
              onEdit={(room) => setForm({ room })}
              onToggleActive={toggleActive}
            />
          ))
        )}
      </div>

      {form && (
        <RoomFormModal
          room={form.room ?? null}
          branchId={form.branchId}
          branches={branches}
          onClose={() => setForm(null)}
          onSaved={() => {
            setForm(null)
            rooms.reload()
          }}
        />
      )}

      {closing && (
        <CloseRoomDialog
          room={closing}
          onClose={() => setClosing(null)}
          onDone={() => {
            setClosing(null)
            rooms.reload()
          }}
        />
      )}
    </div>
  )
}

function SkeletonBranches() {
  return (
    <div aria-busy="true" aria-label="กำลังโหลด" className="space-y-5">
      {[3, 2].map((rows, index) => (
        <div key={index} className="overflow-hidden rounded-card border border-line bg-white">
          <div className="flex items-center gap-3 px-5 py-4">
            <div className="size-10 animate-pulse rounded-control bg-surface-2" />
            <div className="space-y-2">
              <div className="h-4 w-28 animate-pulse rounded bg-surface-2" />
              <div className="h-3 w-20 animate-pulse rounded bg-surface-2" />
            </div>
          </div>
          <div className="grid gap-2.5 border-t border-line bg-surface/60 p-3 sm:grid-cols-2 sm:p-4 lg:grid-cols-3">
            {Array.from({ length: rows }, (_, row) => (
              <div key={row} className="h-[66px] animate-pulse rounded-control bg-surface-2" />
            ))}
          </div>
        </div>
      ))}
    </div>
  )
}

export default RoomsPage
