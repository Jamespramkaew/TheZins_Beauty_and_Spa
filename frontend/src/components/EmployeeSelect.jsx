// The one "pick an employee" dropdown for every form (sell, stock movements, transfer, open container…).
// It only renders: load the list once per page with useEmployees() and pass `employees` + `status` in,
// so a bill with many lines doesn't fetch the list once per dropdown.
// Every other prop goes to the <select> — works with react-hook-form's register() (React 19 passes ref as a prop)
// or with value/onChange.
//   excludeIds  people to leave out (e.g. the 1st seller in the 2nd seller picker)
//   placeholder text of the empty option once the list is ready
function EmployeeSelect({ employees, status, excludeIds = [], placeholder = 'เลือกพนักงาน', disabled, ...selectProps }) {
  const options = excludeIds.length ? employees.filter((employee) => !excludeIds.includes(employee.id)) : employees
  return (
    <select disabled={disabled || status !== 'ready'} {...selectProps}>
      <option value="">{emptyLabel(status, employees.length, placeholder)}</option>
      {options.map((employee) => (
        <option key={employee.id} value={employee.id}>
          {employee.name}
        </option>
      ))}
    </select>
  )
}

// "No employees" looks at the whole branch list, not what's left after excludeIds
function emptyLabel(status, total, placeholder) {
  if (status === 'loading') return 'กำลังโหลด…'
  if (status === 'error') return 'โหลดรายชื่อพนักงานไม่สำเร็จ'
  if (status === 'ready' && total === 0) return 'ไม่มีพนักงานในสาขานี้'
  return placeholder // 'idle' (no branch chosen yet) or ready with people
}

export default EmployeeSelect
