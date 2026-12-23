import { createBrowserRouter } from 'react-router-dom'
import DashboardLayout from '../layouts/DashboardLayout'
import NotFoundPage from '../pages/NotFoundPage'
import OverviewPage from '../features/overview/OverviewPage'
import CoursesPage from '../features/courses/CoursesPage'
import CustomerDetailPage from '../features/customers/CustomerDetailPage'
import CustomersPage from '../features/customers/CustomersPage'
import EmployeesPage from '../features/employees/EmployeesPage'
import OrderDetailPage from '../features/orders/OrderDetailPage'
import OrdersPage from '../features/orders/OrdersPage'
import SellPage from '../features/orders/SellPage'
import StocksPage from '../features/stocks/StocksPage'
import LoginPage from '../features/auth/LoginPage'
import RequireAuth from '../features/auth/RequireAuth'
import RequireAdmin from '../features/auth/RequireAdmin'
import BranchAccountsPage from '../features/branch-accounts/BranchAccountsPage'
import RoomsPage from '../features/rooms/RoomsPage'
import AppointmentsPage from '../features/appointments/AppointmentsPage'

export const router = createBrowserRouter([
  // Login is the entry page of the system
  { path: '/', element: <LoginPage /> },
  {
    // Back-office routes mirror the Sidebar menu and require login. Replace ComingSoonPage
    // with the module's page once it's built. `handle.title` feeds the Topbar breadcrumb.
    element: (
      <RequireAuth>
        <DashboardLayout />
      </RequireAuth>
    ),
    children: [
      {
        path: 'overview',
        element: <OverviewPage />,
        handle: { title: 'Overview', showCreateOrder: true },
      },
      { path: 'orders', element: <OrdersPage />, handle: { title: 'Orders' } },
      { path: 'orders/:id', element: <OrderDetailPage />, handle: { title: 'Orders' } },
      { path: 'sell', element: <SellPage />, handle: { title: 'ขาย' } },
      { path: 'customers', element: <CustomersPage />, handle: { title: 'Customers' } },
      { path: 'customers/:id', element: <CustomerDetailPage />, handle: { title: 'Customers' } },
      { path: 'appointments', element: <AppointmentsPage />, handle: { title: 'Appointments' } },
      { path: 'stocks', element: <StocksPage />, handle: { title: 'Stocks & Stock-Logs' } },
      { path: 'courses', element: <CoursesPage />, handle: { title: 'Courses' } },
      { path: 'employees', element: <EmployeesPage />, handle: { title: 'Employee' } },
      {
        // Admin only: a branch account typing the URL is sent back to /overview
        path: 'rooms',
        element: (
          <RequireAdmin>
            <RoomsPage />
          </RequireAdmin>
        ),
        handle: { title: 'Rooms' },
      },
      {
        // Admin only: a branch account typing the URL is sent back to /overview
        path: 'branch-accounts',
        element: (
          <RequireAdmin>
            <BranchAccountsPage />
          </RequireAdmin>
        ),
        handle: { title: 'Branch Account' },
      },
      { path: '*', element: <NotFoundPage />, handle: { title: 'ไม่พบหน้านี้' } },
    ],
  },
])
