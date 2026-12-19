import { useState } from 'react'
import { stockApi } from '../../../api/stockApi'
import { useToast } from '../../../hooks/useToast'
import { readApiError } from '../../../utils/apiError'
import { formatNumber } from '../../../utils/format'
import { CLOSE_REASONS } from '../stockUtils'
import { outlineButtonClass, primaryButtonClass } from './styles'
import { SegmentedControl } from './ui'

const REASON_OPTIONS = Object.entries(CLOSE_REASONS).map(([value, { label }]) => ({ value, label }))

// onClosed also runs when someone else closed (or removed) it first, so the list catches up
function CloseContainerForm({ container, usesPerUnit, onCancel, onClosed }) {
  const toast = useToast()
  const [reason, setReason] = useState('finished')
  const [submitting, setSubmitting] = useState(false)

  const onSubmit = async (event) => {
    event.preventDefault()
    if (submitting) return
    setSubmitting(true)
    try {
      const response = await stockApi.closeContainer(container.id, { close_reason: reason })
      toast.success('ปิดกระปุกแล้ว', `ใช้จริง ${formatNumber(response.data.uses_count)} ครั้ง (ประมาณไว้ ${formatNumber(usesPerUnit)})`)
      onClosed()
    } catch (error) {
      const { status } = readApiError(error)
      if (status === 409 || status === 404) {
        toast.error(status === 409 ? 'กระปุกนี้ถูกปิดไปแล้ว' : 'ไม่พบกระปุกนี้แล้ว', 'โหลดรายการล่าสุดให้แล้ว')
        onClosed()
        return
      }
      toast.error('ปิดกระปุกไม่สำเร็จ', 'กรุณาลองใหม่อีกครั้ง')
      setSubmitting(false)
    }
  }

  return (
    <form onSubmit={onSubmit} className="mt-3 space-y-3 border-t border-line pt-3">
      <p className="text-sm font-medium text-ink">ปิดกระปุกเพราะอะไร</p>
      <div className="flex">
        <SegmentedControl label="เหตุผลที่ปิดกระปุก" options={REASON_OPTIONS} value={reason} onChange={setReason} size="sm" />
      </div>
      <p className="text-xs text-muted">ปิดแล้วเปิดกลับไม่ได้ ระบบจะสรุปจำนวนครั้งที่ใช้ให้</p>
      <div className="flex justify-end gap-2.5">
        <button type="button" onClick={onCancel} className={`${outlineButtonClass} h-10`}>
          ยกเลิก
        </button>
        <button type="submit" disabled={submitting} className={`${primaryButtonClass} h-10`}>
          {submitting ? 'กำลังปิด…' : 'ยืนยันปิดกระปุก'}
        </button>
      </div>
    </form>
  )
}

export default CloseContainerForm
