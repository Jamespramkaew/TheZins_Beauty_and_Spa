import { useId, useState } from 'react'
import { useForm, useWatch } from 'react-hook-form'
import { FiAlertCircle, FiInfo } from 'react-icons/fi'
import { roomApi } from '../../../api/roomApi'
import Modal from '../../../components/Modal'
import { useToast } from '../../../hooks/useToast'
import { inputClass, outlineButtonClass, primaryButtonClass } from '../../stocks/components/styles'
import { BranchDot, Field, InfoBox, ModalHeader } from '../../stocks/components/ui'
import { mapRoomError } from '../roomErrors'
import { charCount, MAX_NAME_CHARS } from '../roomUtils'

// room = null → add (branchId preselects the branch) · otherwise rename
// Open / close is the switch on the tile, not here · a room never moves to another branch
function RoomFormModal({ room, branchId, branches, onClose, onSaved }) {
  const isEdit = Boolean(room)
  const toast = useToast()
  const formId = useId()
  const titleId = `${formId}-title`
  const [serverError, setServerError] = useState(null)
  const openBranches = branches.filter((branch) => branch.is_active)
  const editBranch = isEdit ? branches.find((branch) => branch.id === room.branch_id) : null

  const {
    register,
    control,
    handleSubmit,
    setError,
    formState: { errors, isSubmitting },
  } = useForm({ defaultValues: { room_name: room?.room_name ?? '', branch_id: room?.branch_id ?? branchId ?? '' } })
  const name = useWatch({ control, name: 'room_name' }) ?? ''
  const length = charCount(name.trim())

  const onSubmit = async (values) => {
    setServerError(null)
    const roomName = values.room_name.trim()
    try {
      const response = isEdit
        ? await roomApi.update(room.id, { room_name: roomName })
        : await roomApi.create({ branch_id: values.branch_id, room_name: roomName })
      toast.success('บันทึกสำเร็จ', `${isEdit ? 'แก้ชื่อ' : 'เพิ่ม'}ห้อง “${response.data.room_name}” เรียบร้อยแล้ว`)
      onSaved(response.data)
    } catch (error) {
      // Nothing was saved — keep the modal open with what the user typed
      const { field, message } = mapRoomError(error)
      if (field) setError(field, { type: 'server', message })
      else setServerError(message)
    }
  }

  return (
    <Modal onClose={onClose} labelledBy={titleId} fullScreenOnMobile className="sm:max-w-[480px]">
      <form onSubmit={handleSubmit(onSubmit)} noValidate className="flex min-h-0 flex-1 flex-col">
        <ModalHeader
          titleId={titleId}
          title={isEdit ? 'แก้ชื่อห้อง' : 'เพิ่มห้อง'}
          subtitle={isEdit ? 'ชื่อใหม่จะแสดงในตารางคิวทันที รวมคิวที่จองไว้แล้ว' : 'ห้องใหม่จะเลือกได้ตอนจองคิวของสาขานั้นทันที'}
          onClose={onClose}
        />

        <div className="min-h-0 flex-1 space-y-5 overflow-y-auto px-5 py-5 sm:px-6">
          {serverError && (
            <p
              role="alert"
              className="flex items-start gap-3 rounded-control border border-danger/25 bg-danger-bg px-4 py-3 text-sm text-danger"
            >
              <FiAlertCircle className="mt-0.5 size-4 shrink-0" />
              {serverError}
            </p>
          )}

          {isEdit ? (
            <div>
              <p className="mb-1.5 text-sm font-medium text-ink">สาขา</p>
              <p className="flex h-11 items-center gap-2 rounded-control border border-line bg-surface-2 px-3.5 text-sm text-muted">
                {editBranch && <BranchDot color={editBranch.color} />}
                {room.branch ? `${room.branch.code} · ${room.branch.name}` : '–'}
              </p>
            </div>
          ) : (
            <Field id={`${formId}-branch`} label="สาขา" required error={errors.branch_id?.message}>
              <select
                id={`${formId}-branch`}
                className={inputClass(errors.branch_id)}
                {...register('branch_id', { required: 'กรุณาเลือกสาขา' })}
              >
                <option value="">เลือกสาขา</option>
                {openBranches.map((branch) => (
                  <option key={branch.id} value={branch.id}>
                    {branch.code} · {branch.name}
                  </option>
                ))}
              </select>
            </Field>
          )}

          <Field
            id={`${formId}-name`}
            label="ชื่อห้อง"
            required
            hint={`เช่น ห้อง 1, ห้อง VIP · ห้ามซ้ำกับห้องอื่นในสาขาเดียวกัน (${length}/${MAX_NAME_CHARS})`}
            error={errors.room_name?.message}
          >
            <input
              id={`${formId}-name`}
              autoComplete="off"
              autoFocus
              placeholder="ห้อง 1"
              className={inputClass(errors.room_name)}
              {...register('room_name', {
                validate: (value) => {
                  if (!value.trim()) return 'กรุณากรอกชื่อห้อง'
                  if (charCount(value.trim()) > MAX_NAME_CHARS) return `ชื่อห้องยาวได้ไม่เกิน ${MAX_NAME_CHARS} ตัวอักษร`
                  return true
                },
              })}
            />
          </Field>

          {isEdit && (
            <InfoBox icon={FiInfo}>ย้ายห้องไปสาขาอื่นไม่ได้ เพราะคิวเก่าของห้องจะย้ายตามไปด้วย — ให้เพิ่มห้องใหม่ที่สาขานั้นแทน</InfoBox>
          )}
        </div>

        <div className="flex justify-end gap-3 border-t border-line px-5 py-4 sm:px-6">
          <button type="button" onClick={onClose} className={outlineButtonClass}>
            ยกเลิก
          </button>
          <button type="submit" disabled={isSubmitting} className={primaryButtonClass}>
            {isSubmitting ? 'กำลังบันทึก…' : isEdit ? 'บันทึก' : 'เพิ่มห้อง'}
          </button>
        </div>
      </form>
    </Modal>
  )
}

export default RoomFormModal
