import { formatDateOnly } from '../../../utils/date'
import { formatBaht, formatNumber } from '../../../utils/format'
import { toNumber } from '../../../utils/number'

const REASONS = {
  expired: { label: 'หมดอายุ', className: 'bg-surface-2 text-muted' },
  used_up: { label: 'ใช้ครบแล้ว', className: 'bg-surface-2 text-muted' },
  unpaid: { label: 'ค้างชำระ', className: 'bg-danger-bg text-danger' },
}

// courses = GET /customers/:id/courses (usable first, then newest order)
function CourseList({ courses, isAdmin, onUse }) {
  if (courses.length === 0) {
    return (
      <p className="rounded-card border border-dashed border-line-strong bg-surface px-6 py-12 text-center text-sm text-muted">
        ลูกค้ายังไม่มีคอร์ส
      </p>
    )
  }

  return (
    <ul className="divide-y divide-line overflow-hidden rounded-card border border-line bg-white">
      {courses.map((course) => (
        <li key={course.order_item_id} className="flex flex-wrap items-center justify-between gap-4 px-4 py-3.5">
          <div className="min-w-0">
            <p className="font-semibold text-ink [overflow-wrap:anywhere]">{course.course_name || 'คอร์สที่ถูกลบ'}</p>
            <p className="mt-1 flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted">
              <span>บิล {course.order_no}</span>
              <span>
                ใช้ไป {formatNumber(course.used)}/{formatNumber(course.total_session)} ครั้ง
              </span>
              <span>{course.expires_at ? `หมดอายุ ${formatDateOnly(course.expires_at)}` : 'ไม่มีวันหมดอายุ'}</span>
            </p>
          </div>

          <div className="flex items-center gap-3">
            <span className={`text-sm ${course.remaining > 0 ? 'font-semibold text-ink' : 'text-muted'}`}>
              เหลือ {formatNumber(Math.max(course.remaining, 0))} ครั้ง
            </span>
            {course.usable ? (
              // POST /course-usages is branch only, so admin gets no button
              !isAdmin && (
                <button
                  type="button"
                  onClick={() => onUse(course)}
                  className="h-9 rounded-control bg-primary px-4 text-sm font-semibold text-white shadow-sm transition hover:bg-[#4d1621]"
                >
                  ใช้
                </button>
              )
            ) : (
              <ReasonBadge course={course} />
            )}
          </div>
        </li>
      ))}
    </ul>
  )
}

function ReasonBadge({ course }) {
  const reason = REASONS[course.reason]
  if (!reason) return null
  const text = course.reason === 'unpaid' ? `${reason.label} (${formatBaht(toNumber(course.outstanding))})` : reason.label
  return <span className={`rounded-full px-2.5 py-1 text-xs font-medium ${reason.className}`}>{text}</span>
}

export default CourseList
