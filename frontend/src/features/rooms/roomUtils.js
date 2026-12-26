import { branchColor } from '../stocks/stockUtils'

export const MAX_NAME_CHARS = 50 // rooms.room_name varchar(50), counted in characters
export const charCount = (text) => Array.from(text).length

export const STATUS_FILTERS = [
  { value: 'active', label: 'เปิดใช้' },
  { value: 'inactive', label: 'ปิดใช้' },
  { value: 'all', label: 'ทั้งหมด' },
]

const matchesStatus = (room, status) => status === 'all' || (status === 'active' ? room.is_active : !room.is_active)

// Filters on the page (GET /rooms isn't paged — a branch has a handful of rooms)
export function filterRooms(rooms, { search, branchId, status }) {
  const term = search.trim().toLowerCase()
  return rooms.filter(
    (room) =>
      matchesStatus(room, status) &&
      (!branchId || room.branch_id === branchId) &&
      (!term || room.room_name.toLowerCase().includes(term)),
  )
}

// Badge numbers for the status filter, counted after the branch + search filters
export function countByStatus(rooms, { search, branchId }) {
  const shown = filterRooms(rooms, { search, branchId, status: 'all' })
  const active = shown.filter((room) => room.is_active).length
  return { active, inactive: shown.length - active, all: shown.length }
}

// Every open branch (so an empty one can get its first room) plus closed branches that still have rooms,
// ordered by code · color follows that order, like the stock screens
export function branchesFor(rooms, openBranches) {
  const byId = new Map()
  openBranches.forEach((branch) => byId.set(branch.id, { ...branch, is_active: true }))
  rooms.forEach((room) => {
    if (room.branch && !byId.has(room.branch.id)) byId.set(room.branch.id, room.branch)
  })
  const sorted = [...byId.values()].sort((a, b) => a.code.localeCompare(b.code))
  return sorted.map((branch) => ({ ...branch, color: branchColor(sorted, branch.id) }))
}

// Thai-aware natural order: "ห้อง 2" before "ห้อง 10"
const byName = (a, b) => a.room_name.localeCompare(b.room_name, 'th', { numeric: true })

// [{ branch, rooms, openCount, closedCount }] in branch order · rooms = the filtered ones of that branch
// When a filter narrows the list (search / closed rooms), branches with nothing to show are left out
export function groupByBranch(branches, allRooms, shownRooms, filtered) {
  return branches
    .map((branch) => {
      const own = allRooms.filter((room) => room.branch_id === branch.id)
      const openCount = own.filter((room) => room.is_active).length
      return {
        branch,
        rooms: shownRooms.filter((room) => room.branch_id === branch.id).sort(byName),
        openCount,
        closedCount: own.length - openCount,
      }
    })
    .filter((group) => !filtered || group.rooms.length > 0)
}
