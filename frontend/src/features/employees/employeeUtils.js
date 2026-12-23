// Roles must match the backend (employees.role CHECK: consult / manager / TP — exact case).
// Labels stay as the shop writes them until the shop confirms Thai names.
export const ROLE_OPTIONS = [
  { value: 'consult', label: 'Consult' },
  { value: 'manager', label: 'Manager' },
  { value: 'TP', label: 'TP' },
]

export const roleLabel = (role) => ROLE_OPTIONS.find((option) => option.value === role)?.label ?? role

export const MAX_NAME_CHARS = 100 // employees.name varchar(100), counted in characters
export const charCount = (text) => Array.from(text).length

// Status filter (admin only — branch accounts only ever get active people)
export const STATUS_FILTERS = [
  { value: 'active', label: 'ใช้งาน' },
  { value: 'inactive', label: 'ปิดใช้งาน' },
  { value: 'all', label: 'ทั้งหมด' },
]

const matchesStatus = (employee, status) =>
  status === 'all' || (status === 'active' ? employee.is_active : !employee.is_active)

// Filters on the page (GET /employees isn't paged — a shop has a handful of people)
export function filterEmployees(employees, { search, branchId, status }) {
  const term = search.trim().toLowerCase()
  return employees.filter(
    (employee) =>
      matchesStatus(employee, status) &&
      (!branchId || employee.branch_id === branchId) &&
      (!term || employee.name.toLowerCase().includes(term)),
  )
}

// Badge numbers for the status filter, counted after the branch + search filters
export function countByStatus(employees, { search, branchId }) {
  const shown = filterEmployees(employees, { search, branchId, status: 'all' })
  const active = shown.filter((employee) => employee.is_active).length
  return { active, inactive: shown.length - active, all: shown.length }
}

// Branches that appear in the list (closed ones included), ordered by code — for the admin branch filter
export function branchesOf(employees) {
  const byId = new Map()
  employees.forEach((employee) => {
    if (employee.branch) byId.set(employee.branch.id, employee.branch)
  })
  return [...byId.values()].sort((a, b) => a.code.localeCompare(b.code))
}
