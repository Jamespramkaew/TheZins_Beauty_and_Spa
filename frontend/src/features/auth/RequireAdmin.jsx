import { Navigate } from 'react-router-dom'
import { useAuth } from '../../hooks/useAuth'

// Wrap admin-only pages. Sits under RequireAuth, so the user is already loaded here.
// Hiding the Sidebar item isn't enough: a branch account could still type the URL.
// The backend also answers 403 — this only keeps them off a page they can't use.
function RequireAdmin({ children }) {
  const { user } = useAuth()
  if (user?.role !== 'admin') return <Navigate to="/overview" replace />
  return children
}

export default RequireAdmin
