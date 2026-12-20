import axiosClient from './axiosClient'

// Admin only (the backend answers 403 to branch accounts).
// Account shape: { id, username, branch: { id, code, name, is_active } } — never a password
export const branchAccountApi = {
  // Every branch account (closed branches included), ordered by branch code
  getAll: () => axiosClient.get('/branch-accounts'),
  // Set a new password without knowing the old one
  resetPassword: (id, newPassword) => axiosClient.post(`/branch-accounts/${id}/reset-password`, { new_password: newPassword }),
}
