import { FiChevronLeft, FiChevronRight } from 'react-icons/fi'
import { isValidDate, shiftDate, thaiToday } from '../appointmentUtils'

const iconButton =
  'flex size-10 items-center justify-center rounded-control border border-line-strong bg-white text-muted transition hover:bg-surface-2 hover:text-ink focus-visible:ring-3 focus-visible:ring-chart/20 focus-visible:outline-none'

// ‹ วันนี้ › + date picker · date = YYYY-MM-DD (Thai day)
function DayNavigator({ date, onChange }) {
  const isToday = date === thaiToday()
  return (
    <div className="flex items-center gap-2">
      <button type="button" onClick={() => onChange(shiftDate(date, -1))} aria-label="วันก่อนหน้า" className={iconButton}>
        <FiChevronLeft className="size-4" />
      </button>
      <button
        type="button"
        onClick={() => onChange(thaiToday())}
        disabled={isToday}
        className="h-10 rounded-control border border-line-strong bg-white px-3.5 text-sm font-medium text-ink transition hover:bg-surface-2 focus-visible:ring-3 focus-visible:ring-chart/20 focus-visible:outline-none disabled:cursor-default disabled:bg-surface-2 disabled:text-muted"
      >
        วันนี้
      </button>
      <button type="button" onClick={() => onChange(shiftDate(date, 1))} aria-label="วันถัดไป" className={iconButton}>
        <FiChevronRight className="size-4" />
      </button>
      <input
        type="date"
        value={date}
        onChange={(event) => isValidDate(event.target.value) && onChange(event.target.value)}
        aria-label="เลือกวันที่"
        className="h-10 rounded-control border border-line-strong bg-white px-3 text-sm text-ink focus:border-chart/40 focus:ring-3 focus:ring-chart/10 focus:outline-none"
      />
    </div>
  )
}

export default DayNavigator
