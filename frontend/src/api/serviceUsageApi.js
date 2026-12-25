import axiosClient from './axiosClient'

// Course usage (#55). Any logged-in user can read; only branch accounts can record.
export const serviceUsageApi = {
  // Course lines of a customer from every branch, with used / remaining / usable / reason / service_comm
  getCustomerCourses: (id) => axiosClient.get(`/customers/${id}/courses`),
  // body: { order_item_id, request_id, commission_mode: each|split|custom, staff: [{ employee_id, commission? }], note }
  recordUsage: (body) => axiosClient.post('/course-usages', body),
  // params: { page, page_size } — newest used_at first
  getCustomerUsages: (id, params) => axiosClient.get(`/customers/${id}/course-usages`, { params }),
}
