import { serviceUsageApi } from '../../../api/serviceUsageApi'
import Pagination from '../../../components/ui/Pagination'
import { useQuery } from '../../../hooks/useQuery'
import { formatDateTime } from '../../../utils/date'
import { formatBaht } from '../../../utils/format'
import { toNumber } from '../../../utils/number'
import { PAGE_SIZE_OPTIONS } from '../customerUtils'

const fetchUsages = ({ id, ...params }) => serviceUsageApi.getCustomerUsages(id, params)

// usages = one page of GET /customers/:id/course-usages (the page owns the query for the tab count)
function UsageHistory({ customerId, usages, meta, refreshKey, onPageChange, onPageSizeChange }) {
  // Own query for page 1 / size 1: the first row of the open page is not the latest visit on page 2+
  const latest = useQuery(fetchUsages, { id: customerId, page: 1, page_size: 1 }, { refreshKey })
  const latestUsage = latest.data?.[0]

  return (
    <div className="space-y-4">
      <p className="text-sm text-muted">
        {latest.loaded ? (
          latestUsage ? (
            <>
              มาครั้งล่าสุด: <span className="font-semibold text-ink">{formatDateTime(latestUsage.used_at)}</span>
            </>
          ) : (
            'ยังไม่เคยใช้คอร์ส'
          )
        ) : latest.error ? (
          'โหลดวันที่มาครั้งล่าสุดไม่สำเร็จ'
        ) : (
          'กำลังโหลด…'
        )}
      </p>

      {usages.length === 0 ? (
        <p className="rounded-card border border-dashed border-line-strong bg-surface px-6 py-12 text-center text-sm text-muted">
          ยังไม่เคยใช้คอร์ส
        </p>
      ) : (
        <>
          <div className="overflow-x-auto rounded-card border border-line">
            <table className="w-full min-w-[760px] text-sm">
              <thead className="bg-surface text-xs text-muted">
                <tr className="text-left">
                  <th className="px-4 py-3 font-medium">วันเวลา</th>
                  <th className="px-3 py-3 font-medium">คอร์ส</th>
                  <th className="px-3 py-3 font-medium">สาขา</th>
                  <th className="px-3 py-3 font-medium">พนักงาน · ค่ามือ</th>
                  <th className="px-4 py-3 font-medium">หมายเหตุ</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-line bg-white">
                {usages.map((usage) => (
                  <tr key={usage.usage_id} className="align-top">
                    <td className="px-4 py-3.5 whitespace-nowrap">{formatDateTime(usage.used_at)}</td>
                    <td className="px-3 py-3.5 [overflow-wrap:anywhere]">{usage.course_name || '–'}</td>
                    <td className="px-3 py-3.5 whitespace-nowrap text-muted">{usage.branch_name}</td>
                    <td className="px-3 py-3.5">
                      {usage.staff.length === 0 ? (
                        <span className="text-muted">–</span>
                      ) : (
                        <ul className="space-y-0.5">
                          {usage.staff.map((person) => (
                            <li key={person.employee_id}>
                              {person.name} <span className="text-muted">· {formatBaht(toNumber(person.commission))}</span>
                            </li>
                          ))}
                        </ul>
                      )}
                    </td>
                    <td className="px-4 py-3.5 whitespace-pre-line text-muted [overflow-wrap:anywhere]">{usage.note || '–'}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>

          <Pagination
            meta={meta}
            unit="ครั้ง"
            pageSizeOptions={PAGE_SIZE_OPTIONS}
            onPageChange={onPageChange}
            onPageSizeChange={onPageSizeChange}
          />
        </>
      )}
    </div>
  )
}

export default UsageHistory
