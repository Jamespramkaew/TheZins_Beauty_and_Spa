import { useState } from 'react'
import { FiKey } from 'react-icons/fi'
import { branchAccountApi } from '../../api/branchAccountApi'
import { useQuery } from '../../hooks/useQuery'
import { outlineButtonClass } from '../stocks/components/styles'
import { EmptyState, LoadError, SkeletonRows } from '../stocks/components/ui'
import ResetPasswordModal from './ResetPasswordModal'

// Admin only (RequireAdmin in routes). Lists every branch login and lets admin set a new password.
// Creating / removing branches or accounts is out of scope.
function BranchAccountsPage() {
  const accounts = useQuery(branchAccountApi.getAll, {})
  const [resetting, setResetting] = useState(null) // account being reset

  return (
    <div className="mx-auto max-w-[1100px] space-y-6">
      <div>
        <h1 className="text-[28px] font-bold tracking-tight text-ink">Branch Account</h1>
        <p className="mt-1 text-sm text-muted">บัญชีล็อกอินของแต่ละสาขา · รีเซ็ตรหัสผ่านได้เมื่อสาขาลืมรหัส</p>
      </div>

      {accounts.error ? (
        <LoadError error={accounts.error} onRetry={accounts.reload} />
      ) : !accounts.loaded ? (
        <SkeletonRows rows={3} />
      ) : accounts.data.length === 0 ? (
        <EmptyState title="ยังไม่มีบัญชีสาขา" />
      ) : (
        <div className="overflow-x-auto rounded-card border border-line">
          <table className="w-full min-w-[560px] text-sm">
            <thead className="bg-surface text-xs text-muted">
              <tr className="border-b border-line text-left whitespace-nowrap">
                <th className="py-3.5 pr-3 pl-5 font-medium">สาขา</th>
                <th className="px-3 py-3.5 font-medium">Username</th>
                <th className="py-3.5 pr-5 pl-3 text-right font-medium">
                  <span className="sr-only">จัดการ</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {accounts.data.map((account) => (
                <tr key={account.id} className="border-b border-line last:border-0">
                  <td className="py-3.5 pr-3 pl-5">
                    <p className="font-medium text-ink">
                      {account.branch.code} · {account.branch.name}
                    </p>
                    {!account.branch.is_active && (
                      <span className="mt-1 inline-block rounded-full bg-surface-2 px-2 py-0.5 text-xs text-muted">
                        สาขาปิดใช้งาน
                      </span>
                    )}
                  </td>
                  <td className="px-3 py-3.5 text-ink">{account.username}</td>
                  <td className="py-3.5 pr-5 pl-3 text-right">
                    <button
                      type="button"
                      onClick={() => setResetting(account)}
                      className={`${outlineButtonClass} ml-auto h-9`}
                    >
                      <FiKey className="size-4" />
                      รีเซ็ตรหัสผ่าน
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {resetting && <ResetPasswordModal account={resetting} onClose={() => setResetting(null)} />}
    </div>
  )
}

export default BranchAccountsPage
