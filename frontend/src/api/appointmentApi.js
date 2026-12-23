import axiosClient from './axiosClient'

// Day shape: { date: 'YYYY-MM-DD', appointments: [Appointment] }
// Appointment: { id, start_at, end_at (ISO, +07:00), status: 'booked' | 'done' | 'cancelled' | 'no-show', note,
//   room: { id, room_name, is_active, branch: { id, code, name } },
//   customer: { id, hn_no, fname, lname, nickname, tel },
//   staff: [{ id, name, role, is_active }], created_at }
export const appointmentApi = {
  // Every appointment of one Thai day, all statuses. date omitted = today (Thai time).
  // Branch accounts always get their own branch · admin may pass branch_id (omitted = all branches)
  getDay: (params) => axiosClient.get('/appointments', { params }),
  // Branch accounts only (admin → 403) · body { customer_id, room_id, start_at, end_at (RFC 3339 with +07:00),
  // staff_ids?, note? } → the new Appointment · overlapping booked/done slot in the room → 409
  create: (body) => axiosClient.post('/appointments', body),
}
