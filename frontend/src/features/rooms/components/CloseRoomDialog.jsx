import { useId, useState } from 'react'
import { FiAlertCircle } from 'react-icons/fi'
import { LuDoorClosed } from 'react-icons/lu'
import { roomApi } from '../../../api/roomApi'
import Modal from '../../../components/Modal'
import { useToast } from '../../../hooks/useToast'
import { mapToggleError } from '../roomErrors'

// Closing a room removes it from the booking form, so ask first. Nothing is deleted.
// A room with upcoming bookings can't be closed (409): say why inside the dialog instead of a toast.
function CloseRoomDialog({ room, onClose, onDone }) {
  const toast = useToast()
  const titleId = useId()
  const descriptionId = useId()
  const [pending, setPending] = useState(false)
  const [blocked, setBlocked] = useState(null) // message when bookings stop the close

  const closeRoom = async () => {
    setPending(true)
    try {
      const response = await roomApi.update(room.id, { is_active: false })
      toast.success('ปิดใช้ห้องแล้ว', `“${room.room_name}” จะไม่อยู่ในตัวเลือกตอนจองคิวอีก — เปิดกลับได้ทุกเมื่อ`)
      onDone(response.data)
    } catch (error) {
      const { upcoming, message } = mapToggleError(error)
      if (upcoming) setBlocked(message)
      else toast.error('ปิดใช้ห้องไม่สำเร็จ', message)
      setPending(false)
    }
  }

  return (
    <Modal role="alertdialog" onClose={onClose} labelledBy={titleId} describedBy={descriptionId} className="max-w-[480px] p-6">
      <span className="flex size-11 items-center justify-center rounded-control bg-gold-bg text-gold-ink">
        <LuDoorClosed className="size-5" />
      </span>
      <h2 id={titleId} className="mt-4 text-lg font-bold text-ink [overflow-wrap:anywhere]">
        ปิดใช้ “{room.room_name}” ?
      </h2>
      <div id={descriptionId} className="mt-1.5 space-y-1 text-sm text-muted">
        <p>จะเลือกห้องนี้ตอนจองคิวไม่ได้อีก</p>
        <p>
          <span className="font-semibold text-ink">คิวเก่าของห้องนี้ยังอยู่ครบ</span> และเปิดใช้กลับได้ทุกเมื่อ
        </p>
      </div>

      {blocked && (
        <p role="alert" className="mt-4 flex items-start gap-2.5 rounded-control border border-danger/25 bg-danger-bg px-4 py-3 text-sm text-danger">
          <FiAlertCircle className="mt-0.5 size-4 shrink-0" />
          {blocked}
        </p>
      )}

      <div className="mt-6 flex flex-wrap justify-end gap-2.5">
        <button
          type="button"
          onClick={onClose}
          className="h-10 rounded-control border border-line-strong px-4 text-sm font-medium text-ink transition hover:bg-surface-2"
        >
          {blocked ? 'ปิดหน้าต่าง' : 'ยกเลิก'}
        </button>
        {!blocked && (
          <button
            type="button"
            onClick={closeRoom}
            disabled={pending}
            className="h-10 rounded-control bg-[#9B1C1C] px-4 text-sm font-semibold text-white transition hover:bg-[#831717] disabled:opacity-60"
          >
            {pending ? 'กำลังปิดใช้…' : 'ปิดใช้ห้อง'}
          </button>
        )}
      </div>
    </Modal>
  )
}

export default CloseRoomDialog
