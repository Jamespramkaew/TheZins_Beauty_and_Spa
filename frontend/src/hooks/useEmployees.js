import { employeeApi } from '../api/employeeApi'
import { queryStatus, useQuery } from './useQuery'

// Active employees of one branch, fetched once per page — pass the result to <EmployeeSelect>.
// Branch accounts can't pick a branch: the backend always answers with their own (and only active people).
// status: 'idle' (no branch yet) | 'loading' | 'error' | 'ready'
export function useEmployees(branchId, isAdmin) {
  const query = useQuery(employeeApi.getAll, isAdmin ? { branch_id: branchId } : {}, { enabled: Boolean(branchId) })
  return { employees: branchId ? (query.data ?? []) : [], status: branchId ? queryStatus(query) : 'idle' }
}
