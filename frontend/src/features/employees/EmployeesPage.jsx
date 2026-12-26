import { useMemo, useState } from 'react'
import { FiEye, FiPlus, FiRefreshCw, FiSearch } from 'react-icons/fi'
import { employeeApi } from '../../api/employeeApi'
import FilterGroup from '../../components/ui/FilterGroup'
import { useAuth } from '../../hooks/useAuth'
import { useQuery } from '../../hooks/useQuery'
import { useToast } from '../../hooks/useToast'
import { readApiError } from '../../utils/apiError'
import { filterSelectClass, outlineButtonClass } from '../stocks/components/styles'
import { EmptyState, NoResults, SkeletonRows } from '../stocks/components/ui'
import DeactivateEmployeeDialog from './components/DeactivateEmployeeDialog'
import EmployeeFormModal from './components/EmployeeFormModal'
import EmployeeTable from './components/EmployeeTable'
import { mapToggleError } from './employeeErrors'
import { branchesOf, countByStatus, filterEmployees, STATUS_FILTERS } from './employeeUtils'

// Admin: every employee of every branch (inactive too) + add / edit / switch on-off.
// Branch account: the active people of its own branch, read-only (the backend answers 403 to writes anyway).
function EmployeesPage() {
  const { user } = useAuth()
  const canManage = user.role === 'admin'
  const toast = useToast()
  const employees = useQuery(employeeApi.getAll, canManage ? { active: 'all' } : {})
  const [search, setSearch] = useState('')
  const [branchId, setBranchId] = useState('') // admin only · '' = every branch
  const [status, setStatus] = useState('active') // admin only
  const [form, setForm] = useState(null) // { employee } — employee null = add
  const [deactivating, setDeactivating] = useState(null)
  const [togglingIds, setTogglingIds] = useState(() => new Set())

  const all = useMemo(() => employees.data ?? [], [employees.data])
  const filters = { search, branchId, status: canManage ? status : 'all' }
  const shown = filterEmployees(all, filters)
  const counts = canManage ? countByStatus(all, filters) : {}
  const branches = useMemo(() => branchesOf(all), [all])
  const filtered = Boolean(search.trim() || branchId || (canManage && status !== 'all'))

  const setToggling = (id, on) =>
    setTogglingIds((ids) => {
      const next = new Set(ids)
      if (on) next.add(id)
      else next.delete(id)
      return next
    })

  // Switching off asks first (DeactivateEmployeeDialog) · switching back on is immediate
  const toggleActive = async (employee) => {
    if (employee.is_active) {
      setDeactivating(employee)
      return
    }
    setToggling(employee.id, true)
    try {
      await employeeApi.update(employee.id, { is_active: true })
      toast.success('เปิดใช้งานแล้ว', `“${employee.name}” เลือกได้ในหน้าขายและหน้าสต็อกอีกครั้ง`)
      employees.reload()
    } catch (error) {
      toast.error('เปิดใช้งานไม่สำเร็จ', mapToggleError(error))
    } finally {
      setToggling(employee.id, false)
    }
  }

  const clearFilters = () => {
    setSearch('')
    setBranchId('')
    setStatus('all')
  }

  return (
    <div className="mx-auto max-w-[1100px] space-y-6">
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 className="text-[28px] font-bold tracking-tight text-ink">พนักงาน</h1>
          <p className="mt-1 text-sm text-muted">
            รายชื่อที่ใช้เลือกในหน้าขายและหน้าสต็อก — ปิดใช้งานแทนการลบ ประวัติเดิมจึงยังอยู่ครบ
          </p>
        </div>
        {canManage ? (
          <button
            type="button"
            onClick={() => setForm({ employee: null })}
            className="flex h-11 items-center gap-2 rounded-control bg-primary px-4 text-sm font-semibold text-white shadow-sm transition hover:bg-[#4d1621]"
          >
            <FiPlus className="size-4" />
            เพิ่มพนักงาน
          </button>
        ) : (
          <span className="flex items-center gap-2 rounded-full border border-line bg-surface-2 px-3.5 py-1.5 text-sm text-muted">
            <FiEye className="size-4" />
            ดูอย่างเดียว (บัญชีสาขา)
          </span>
        )}
      </div>

      <div className="flex flex-wrap items-center gap-3">
        <label className="relative w-full max-w-sm">
          <FiSearch className="pointer-events-none absolute top-1/2 left-3.5 size-4 -translate-y-1/2 text-subtle" />
          <input
            type="search"
            value={search}
            onChange={(event) => setSearch(event.target.value)}
            placeholder="ค้นหาชื่อพนักงาน"
            aria-label="ค้นหาชื่อพนักงาน"
            className="h-10 w-full rounded-control border border-line-strong bg-white pr-3 pl-10 text-sm placeholder:text-subtle focus:border-chart/40 focus:ring-3 focus:ring-chart/10 focus:outline-none"
          />
        </label>
        {canManage && (
          <>
            <select
              value={branchId}
              onChange={(event) => setBranchId(event.target.value)}
              aria-label="กรองตามสาขา"
              className={filterSelectClass}
            >
              <option value="">ทุกสาขา</option>
              {branches.map((branch) => (
                <option key={branch.id} value={branch.id}>
                  {branch.code} · {branch.name}
                  {branch.is_active ? '' : ' (ปิดใช้งาน)'}
                </option>
              ))}
            </select>
            <FilterGroup label="กรองตามสถานะ" options={STATUS_FILTERS} value={status} counts={counts} onChange={setStatus} />
          </>
        )}
      </div>

      <section aria-busy={employees.loading} className={`transition-opacity ${employees.loading && employees.loaded ? 'opacity-60' : ''}`}>
        {employees.error ? (
          <LoadFailed error={employees.error} onRetry={employees.reload} />
        ) : !employees.loaded ? (
          <SkeletonRows rows={4} />
        ) : all.length === 0 ? (
          <EmptyState
            title="ยังไม่มีพนักงาน"
            detail={canManage ? 'กด “เพิ่มพนักงาน” เพื่อเริ่มต้น' : 'ติดต่อผู้ดูแลระบบเพื่อเพิ่มพนักงานของสาขานี้'}
          />
        ) : shown.length === 0 ? (
          <NoResults onClear={filtered ? clearFilters : undefined} />
        ) : (
          <EmployeeTable
            employees={shown}
            canManage={canManage}
            togglingIds={togglingIds}
            onEdit={(employee) => setForm({ employee })}
            onToggleActive={toggleActive}
          />
        )}
      </section>

      {form && (
        <EmployeeFormModal
          employee={form.employee}
          onClose={() => setForm(null)}
          onSaved={() => {
            setForm(null)
            employees.reload()
          }}
        />
      )}

      {deactivating && (
        <DeactivateEmployeeDialog
          employee={deactivating}
          onClose={() => setDeactivating(null)}
          onDone={() => {
            setDeactivating(null)
            employees.reload()
          }}
        />
      )}
    </div>
  )
}

function LoadFailed({ error, onRetry }) {
  const forbidden = readApiError(error).status === 403
  return (
    <div
      role="alert"
      className="flex flex-col items-center justify-center rounded-card border border-danger/20 bg-danger-bg/50 px-6 py-14 text-center"
    >
      <p className="font-semibold text-ink">{forbidden ? 'บัญชีนี้ยังไม่ได้ผูกกับสาขา' : 'โหลดรายชื่อพนักงานไม่สำเร็จ'}</p>
      <p className="mt-1 text-sm text-muted">
        {forbidden ? 'ติดต่อผู้ดูแลระบบให้กำหนดสาขาให้บัญชีนี้' : 'ตรวจสอบการเชื่อมต่ออินเทอร์เน็ต แล้วลองใหม่อีกครั้ง'}
      </p>
      <button type="button" onClick={onRetry} className={`${outlineButtonClass} mt-4 h-10`}>
        <FiRefreshCw className="size-4" />
        ลองใหม่
      </button>
    </div>
  )
}

export default EmployeesPage
