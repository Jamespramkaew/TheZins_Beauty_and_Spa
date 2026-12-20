import axiosClient from './axiosClient'

export const stockApi = {
  getAll: () => axiosClient.get('/stocks'),
  // params: { status: open|closed|all, branch_id (admin only), page, page_size }
  getContainers: (id, params) => axiosClient.get(`/stocks/${id}/containers`, { params }),
  // body: { employee_id, branch_id (admin only) } → { container, other_open_count }
  openContainer: (id, body) => axiosClient.post(`/stocks/${id}/containers`, body),
  // body: { close_reason: finished|damaged|expired } → the closed container, with uses_count
  closeContainer: (containerId, body) => axiosClient.post(`/stock-containers/${containerId}/close`, body),
  create: (body) => axiosClient.post('/stocks', body),
  update: (id, body) => axiosClient.patch(`/stocks/${id}`, body),
  remove: (id) => axiosClient.delete(`/stocks/${id}`),
}
