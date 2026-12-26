import axiosClient from './axiosClient'

// Room shape: { id, room_name, branch_id, branch: { id, code, name, is_active }, is_active }
export const roomApi = {
  // Open rooms. Admin may pass branch_id and active ('true' default | 'false' | 'all');
  // branch accounts always get the open rooms of their own branch.
  getAll: (params) => axiosClient.get('/rooms', { params }),
  // Admin only — { branch_id, room_name } · new rooms are always open
  create: (body) => axiosClient.post('/rooms', body),
  // Admin only — { room_name?, is_active? } · a room can't move to another branch
  // closing a room that still has upcoming bookings → 409
  update: (id, body) => axiosClient.patch(`/rooms/${id}`, body),
}
