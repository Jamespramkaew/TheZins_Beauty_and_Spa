import axiosClient from './axiosClient'

// Employee shape: { id, name, role, branch_id, branch: { id, code, name, is_active }, is_active }
export const employeeApi = {
  // Active employees. Admin may pass branch_id and active ('true' default | 'false' | 'all');
  // branch accounts always get the active people of their own branch.
  getAll: (params) => axiosClient.get('/employees', { params }),
  // Admin only — { name, role, branch_id } · new employees are always active
  create: (body) => axiosClient.post('/employees', body),
  // Admin only — only the fields sent change · deactivate/reactivate = { is_active: false | true }
  update: (id, body) => axiosClient.patch(`/employees/${id}`, body),
}
