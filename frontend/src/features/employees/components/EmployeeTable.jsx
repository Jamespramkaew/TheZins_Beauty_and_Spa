import { FiEdit2 } from 'react-icons/fi'
import Toggle from '../../../components/ui/Toggle'
import { roleLabel } from '../employeeUtils'

// canManage (admin): status switch + edit button · branch account: read-only
function EmployeeTable({ employees, canManage, togglingIds, onEdit, onToggleActive }) {
  return (
    <div className="overflow-x-auto rounded-card border border-line">
      <table className="w-full min-w-[640px] text-sm">
        <thead className="bg-surface text-xs text-muted">
          <tr className="text-left">
            <th className="px-4 py-3 font-medium">ชื่อ</th>
            <th className="px-3 py-3 font-medium">ตำแหน่ง</th>
            <th className="px-3 py-3 font-medium">สาขา</th>
            <th className="px-3 py-3 font-medium">สถานะ</th>
            {canManage && <th className="px-4 py-3 text-right font-medium">การทำงาน</th>}
          </tr>
        </thead>
        <tbody className="divide-y divide-line">
          {employees.map((employee) => (
            <tr key={employee.id} className={employee.is_active ? 'bg-white' : 'bg-surface text-muted'}>
              <td className="max-w-72 px-4 py-3.5 font-medium [overflow-wrap:anywhere] text-ink">{employee.name}</td>
              <td className="px-3 py-3.5 whitespace-nowrap">{roleLabel(employee.role)}</td>
              <td className="px-3 py-3.5">
                <BranchCell branch={employee.branch} />
              </td>
              <td className="px-3 py-3.5">
                <EmployeeStatus
                  employee={employee}
                  canManage={canManage}
                  pending={togglingIds.has(employee.id)}
                  onToggle={() => onToggleActive(employee)}
                />
              </td>
              {canManage && (
                <td className="px-4 py-3.5">
                  <div className="flex justify-end">
                    <button
                      type="button"
                      onClick={() => onEdit(employee)}
                      aria-label={`แก้ไขพนักงาน ${employee.name}`}
                      className="flex size-9 items-center justify-center rounded-control border border-line-strong bg-white text-muted transition hover:bg-surface-2 hover:text-ink"
                    >
                      <FiEdit2 className="size-4" />
                    </button>
                  </div>
                </td>
              )}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

function BranchCell({ branch }) {
  if (!branch) return '–'
  return (
    <span className="flex flex-wrap items-center gap-2">
      <span className="whitespace-nowrap">
        {branch.code} · {branch.name}
      </span>
      {!branch.is_active && (
        <span className="rounded-full bg-surface-2 px-2 py-0.5 text-xs text-muted">สาขาปิดใช้งาน</span>
      )}
    </span>
  )
}

// Admin: switch (PATCH is_active — switching off asks first) · branch account: read-only pill
function EmployeeStatus({ employee, canManage, pending, onToggle }) {
  const label = employee.is_active ? 'ใช้งาน' : 'ปิดใช้งาน'

  if (!canManage) {
    return (
      <span
        className={`inline-flex rounded-full px-2.5 py-1 text-xs font-medium ${
          employee.is_active ? 'bg-success-bg text-success' : 'bg-surface-2 text-muted'
        }`}
      >
        {label}
      </span>
    )
  }

  return (
    <Toggle checked={employee.is_active} onChange={onToggle} disabled={pending} label={`ใช้งานพนักงาน ${employee.name}`}>
      <span className="whitespace-nowrap">{label}</span>
    </Toggle>
  )
}

export default EmployeeTable
