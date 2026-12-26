import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { LuCircleCheck, LuCircleX, LuTriangleAlert, LuX } from 'react-icons/lu'
import { Link } from 'react-router-dom'
import { ToastContext } from './ToastContext'

const DURATION_MS = 3500
const EXIT_MS = 200
const MAX_TOASTS = 3
const AGE_TICK_MS = 30_000

// Over MAX_TOASTS: drop the oldest toast that closes by itself first, so a new toast
// never pushes out a sticky warning. Only when every toast is sticky does the oldest go.
function trimToasts(list) {
  const next = [...list]
  while (next.length > MAX_TOASTS) {
    // Look only at the older ones (the newest is last), so the toast just added is always shown;
    // if every older one is sticky, drop the oldest
    const index = next.slice(0, -1).findIndex((toast) => toast.duration !== null)
    next.splice(index === -1 ? 0 : index, 1)
  }
  return next
}

// "เมื่อสักครู่" · "N นาทีที่แล้ว" · "N ชั่วโมงที่แล้ว"
function formatAge(createdAt, now) {
  const minutes = Math.floor((now - createdAt) / 60_000)
  if (minutes < 1) return 'เมื่อสักครู่'
  if (minutes < 60) return `${minutes} นาทีที่แล้ว`
  return `${Math.floor(minutes / 60)} ชั่วโมงที่แล้ว`
}

const variants = {
  success: {
    icon: LuCircleCheck,
    iconClass: 'bg-success-bg text-success',
    barClass: 'bg-success',
    role: 'status',
    defaultTitle: 'บันทึกสำเร็จ',
  },
  error: {
    icon: LuCircleX,
    iconClass: 'bg-danger-bg text-danger',
    barClass: 'bg-danger',
    role: 'alert',
    defaultTitle: 'เกิดข้อผิดพลาด',
    defaultDescription: 'กรุณาลองใหม่อีกครั้ง',
  },
  warning: {
    icon: LuTriangleAlert,
    iconClass: 'bg-warn-bg text-warn',
    barClass: 'bg-warn',
    role: 'status',
    defaultTitle: 'โปรดตรวจสอบ',
  },
}

function ToastProvider({ children }) {
  const [toasts, setToasts] = useState([])
  const nextId = useRef(0)
  const timers = useRef(new Map())
  const [now, setNow] = useState(() => Date.now())
  const hasSticky = toasts.some((toast) => toast.duration === null)

  const dismiss = useCallback((id) => {
    clearTimeout(timers.current.get(id))
    timers.current.delete(id)
    setToasts((current) => current.map((toast) => (toast.id === id ? { ...toast, leaving: true } : toast)))
    setTimeout(() => setToasts((current) => current.filter((toast) => toast.id !== id)), EXIT_MS)
  }, [])

  const show = useCallback(
    (type, title, description, { action, duration = DURATION_MS } = {}) => {
      const id = ++nextId.current
      const { defaultTitle, defaultDescription } = variants[type]
      const toast = {
        id,
        type,
        title: title ?? defaultTitle,
        description: description ?? (title ? undefined : defaultDescription),
        action, // { label, to } → link under the description
        duration, // null = stays until X or the link is clicked
        createdAt: Date.now(),
      }
      setToasts((current) => {
        const next = trimToasts([...current, toast])
        // Toasts trimmed out never get their dismiss call, so stop their timers here
        for (const old of current) {
          if (!next.includes(old)) {
            clearTimeout(timers.current.get(old.id))
            timers.current.delete(old.id)
          }
        }
        return next
      })
      if (duration !== null) timers.current.set(id, setTimeout(() => dismiss(id), duration))
    },
    [dismiss],
  )

  // One interval for the whole provider, only while a sticky toast is on screen
  useEffect(() => {
    if (!hasSticky) return undefined
    const interval = setInterval(() => setNow(Date.now()), AGE_TICK_MS)
    return () => clearInterval(interval)
  }, [hasSticky])

  useEffect(() => {
    const pending = timers.current
    return () => pending.forEach(clearTimeout)
  }, [])

  const api = useMemo(
    () => ({
      success: (title, description) => show('success', title, description),
      error: (title, description) => show('error', title, description),
      // options: { action: { label, to }, duration } — duration in ms, default 3500 · null = never closes by itself
      warning: (title, description, options) => show('warning', title, description, options),
    }),
    [show],
  )

  return (
    <ToastContext.Provider value={api}>
      {children}
      <div
        aria-live="polite"
        className="pointer-events-none fixed right-4 bottom-4 left-4 z-50 flex flex-col items-end gap-2 sm:left-auto lg:right-8 lg:bottom-6"
      >
        {toasts.map((toast) => (
          <ToastItem key={toast.id} toast={toast} now={now} onClose={() => dismiss(toast.id)} />
        ))}
      </div>
    </ToastContext.Provider>
  )
}

function ToastItem({ toast, now, onClose }) {
  const { icon: Icon, iconClass, barClass, role } = variants[toast.type]

  return (
    <div
      role={role}
      className={`pointer-events-auto relative w-full overflow-hidden rounded-card border border-line bg-white shadow-[0_16px_40px_-16px_rgba(23,24,28,0.35)] sm:w-90 ${
        toast.leaving ? 'motion-safe:animate-toast-out motion-reduce:opacity-0' : 'motion-safe:animate-toast-in'
      }`}
    >
      <div className="flex min-h-22 items-start gap-3.5 px-5 py-5 pr-12">
        <span className={`flex size-10 shrink-0 items-center justify-center rounded-full ${iconClass}`}>
          <Icon className="size-5" />
        </span>
        <div className="min-w-0 pt-0.5">
          <p className="text-[15px] font-semibold text-ink">{toast.title}</p>
          {toast.description && (
            <p className="mt-1 text-[13px] leading-relaxed break-words text-muted">{toast.description}</p>
          )}
          {toast.duration === null && (
            // max(): a toast created after the last tick must not look like it is from the future
            <p className="mt-1 text-xs text-subtle">{formatAge(toast.createdAt, Math.max(now, toast.createdAt))}</p>
          )}
          {toast.action && (
            <Link
              to={toast.action.to}
              onClick={onClose}
              className="mt-2 inline-block text-[13px] font-semibold text-warn underline-offset-4 hover:underline"
            >
              {toast.action.label}
            </Link>
          )}
        </div>
      </div>
      <button
        type="button"
        onClick={onClose}
        aria-label="ปิดการแจ้งเตือน"
        className="absolute top-4 right-3 flex size-8 items-center justify-center rounded-lg text-subtle transition hover:bg-surface-2 hover:text-ink"
      >
        <LuX className="size-4" />
      </button>
      {/* Time left before auto-dismiss (sticky toasts have none) */}
      {toast.duration !== null && (
        <span
          className={`absolute bottom-0 left-0 h-0.75 w-full origin-left ${barClass}`}
          style={{ animation: `toast-progress ${toast.duration}ms linear forwards` }}
        />
      )}
    </div>
  )
}

export default ToastProvider
