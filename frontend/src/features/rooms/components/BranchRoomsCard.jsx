import { FiEdit2, FiPlus } from 'react-icons/fi'
import { LuDoorClosed, LuDoorOpen } from 'react-icons/lu'
import Toggle from '../../../components/ui/Toggle'
import { formatNumber } from '../../../utils/format'

// One branch: header (+ add button for open branches) and its rooms as rows in a grid
function BranchRoomsCard({ branch, rooms, openCount, closedCount, togglingIds, onAdd, onEdit, onToggleActive }) {
  const headingId = `branch-rooms-${branch.id}`
  return (
    <section aria-labelledby={headingId} className="overflow-hidden rounded-card border border-line bg-white">
      <header className="flex flex-wrap items-center justify-between gap-3 px-5 py-4">
        <div className="flex min-w-0 items-center gap-3">
          <span
            aria-hidden="true"
            className="flex size-10 shrink-0 items-center justify-center rounded-control text-sm font-bold text-white shadow-sm"
            style={{ backgroundColor: branch.color }}
          >
            {branch.code}
          </span>
          <div className="min-w-0">
            <h2 id={headingId} className="flex flex-wrap items-center gap-2 font-semibold text-ink [overflow-wrap:anywhere]">
              {branch.name}
              {!branch.is_active && (
                <span className="rounded-full bg-surface-2 px-2 py-0.5 text-xs font-normal text-muted">สาขาปิดใช้งาน</span>
              )}
            </h2>
            <p className="mt-0.5 text-xs text-muted">
              {openCount > 0 ? `เปิดใช้ ${formatNumber(openCount)} ห้อง` : 'ยังไม่มีห้องที่เปิดใช้'}
              {closedCount > 0 && <span className="text-subtle"> · ปิดใช้ {formatNumber(closedCount)}</span>}
            </p>
          </div>
        </div>
        {branch.is_active && onAdd && (
          <button
            type="button"
            onClick={() => onAdd(branch)}
            aria-label={`เพิ่มห้องให้ ${branch.code} · ${branch.name}`}
            className="flex h-9 items-center gap-1.5 rounded-control border border-line-strong bg-white px-3 text-sm font-medium text-ink transition hover:border-primary/30 hover:bg-primary/[0.03] hover:text-primary focus-visible:ring-3 focus-visible:ring-primary/20 focus-visible:outline-none"
          >
            <FiPlus className="size-4" />
            เพิ่มห้อง
          </button>
        )}
      </header>

      <div className="border-t border-line bg-surface/60 p-3 sm:p-4">
        {rooms.length === 0 ? (
          <p className="rounded-control border border-dashed border-line-strong px-4 py-6 text-center text-sm text-muted">
            {branch.is_active ? 'ยังไม่มีห้องที่เปิดใช้ — กด “เพิ่มห้อง” เพื่อเริ่มรับจองคิวของสาขานี้' : 'ไม่มีห้องที่เปิดใช้ในสาขานี้'}
          </p>
        ) : (
          <ul className="grid gap-2.5 sm:grid-cols-2 lg:grid-cols-3">
            {rooms.map((room) => (
              <li key={room.id}>
                <RoomRow
                  room={room}
                  color={branch.color}
                  pending={togglingIds.has(room.id)}
                  onEdit={() => onEdit(room)}
                  onToggle={() => onToggleActive(room)}
                />
              </li>
            ))}
          </ul>
        )}
      </div>
    </section>
  )
}

function RoomRow({ room, color, pending, onEdit, onToggle }) {
  const open = room.is_active
  const Icon = open ? LuDoorOpen : LuDoorClosed
  return (
    <div
      className={`group relative flex items-center gap-3 overflow-hidden rounded-control border py-3 pr-3 pl-4 transition ${
        open
          ? 'border-line bg-white shadow-[0_1px_2px_rgba(23,24,28,0.04)] hover:border-line-strong hover:shadow-sm'
          : 'border-dashed border-line-strong bg-surface-2/60'
      }`}
    >
      {/* Branch colour strip: open rooms only, so closed ones read as "off" at a glance */}
      {open && <span aria-hidden="true" className="absolute inset-y-0 left-0 w-1" style={{ backgroundColor: color }} />}

      <span
        aria-hidden="true"
        className={`flex size-10 shrink-0 items-center justify-center rounded-full ${open ? 'text-ink' : 'bg-surface-2 text-subtle'}`}
        style={open ? { backgroundColor: `${color}24` } : undefined}
      >
        <Icon className="size-[18px]" />
      </span>

      <div className="min-w-0 flex-1">
        <p className={`truncate font-semibold ${open ? 'text-ink' : 'text-muted'}`} title={room.room_name}>
          {room.room_name}
        </p>
        <p className={`mt-0.5 flex items-center gap-1.5 text-xs ${open ? 'text-success' : 'text-subtle'}`}>
          <span aria-hidden="true" className={`size-1.5 rounded-full ${open ? 'bg-success' : 'bg-line-strong'}`} />
          {pending ? 'กำลังบันทึก…' : open ? 'พร้อมจองคิว' : 'ปิดใช้'}
        </p>
      </div>

      {/* Pencil shows on hover with a mouse; always visible on touch screens */}
      <button
        type="button"
        onClick={onEdit}
        aria-label={`แก้ชื่อห้อง ${room.room_name}`}
        className="flex size-8 shrink-0 items-center justify-center rounded-control text-subtle transition group-hover:opacity-100 hover:bg-surface-2 hover:text-ink focus-visible:opacity-100 focus-visible:ring-3 focus-visible:ring-chart/20 focus-visible:outline-none sm:opacity-0"
      >
        <FiEdit2 className="size-3.5" />
      </button>
      <Toggle checked={open} onChange={onToggle} disabled={pending} label={`${open ? 'ปิด' : 'เปิด'}ใช้ห้อง ${room.room_name}`} />
    </div>
  )
}

export default BranchRoomsCard
