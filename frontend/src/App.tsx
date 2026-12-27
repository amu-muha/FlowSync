import { Navigate, Route, Routes } from 'react-router-dom';
import { AuthProvider } from './context/AuthContext';
import { Layout } from './components/Layout';
import { ProtectedRoute } from './components/ProtectedRoute';
import { LandingPage } from './pages/LandingPage';
import { LoginPage } from './pages/LoginPage';
import { CustomerDashboardPage } from './pages/customer/CustomerDashboardPage';
import { ProductsPage } from './pages/customer/ProductsPage';
import { CreateOrderPage } from './pages/customer/CreateOrderPage';
import { OrderTrackingPage } from './pages/customer/OrderTrackingPage';
import { OrderHistoryPage } from './pages/customer/OrderHistoryPage';
import { NotificationsPage } from './pages/customer/NotificationsPage';
import { AdminDashboardPage } from './pages/admin/AdminDashboardPage';
import { EventMonitoringPage } from './pages/admin/EventMonitoringPage';
import { WorkerMonitoringPage } from './pages/admin/WorkerMonitoringPage';
import { DeadLetterQueuePage } from './pages/admin/DeadLetterQueuePage';
import { WebhookMonitoringPage } from './pages/admin/WebhookMonitoringPage';

export default function App() {
  return (
    <AuthProvider>
      <Routes>
        <Route element={<Layout />}>
          <Route path="/" element={<LandingPage />} />
          <Route path="/login" element={<LoginPage />} />
          <Route path="/products" element={<ProductsPage />} />

          <Route
            path="/dashboard"
            element={
              <ProtectedRoute roles={['CUSTOMER']}>
                <CustomerDashboardPage />
              </ProtectedRoute>
            }
          />
          <Route
            path="/orders/new"
            element={
              <ProtectedRoute roles={['CUSTOMER']}>
                <CreateOrderPage />
              </ProtectedRoute>
            }
          />
          <Route
            path="/orders/history"
            element={
              <ProtectedRoute roles={['CUSTOMER']}>
                <OrderHistoryPage />
              </ProtectedRoute>
            }
          />
          <Route
            path="/orders/:id"
            element={
              <ProtectedRoute>
                <OrderTrackingPage />
              </ProtectedRoute>
            }
          />
          <Route
            path="/notifications"
            element={
              <ProtectedRoute>
                <NotificationsPage />
              </ProtectedRoute>
            }
          />

          <Route
            path="/admin"
            element={
              <ProtectedRoute roles={['ADMIN', 'MANAGER']}>
                <AdminDashboardPage />
              </ProtectedRoute>
            }
          />
          <Route
            path="/admin/events"
            element={
              <ProtectedRoute roles={['ADMIN']}>
                <EventMonitoringPage />
              </ProtectedRoute>
            }
          />
          <Route
            path="/admin/workers"
            element={
              <ProtectedRoute roles={['ADMIN']}>
                <WorkerMonitoringPage />
              </ProtectedRoute>
            }
          />
          <Route
            path="/admin/dlq"
            element={
              <ProtectedRoute roles={['ADMIN']}>
                <DeadLetterQueuePage />
              </ProtectedRoute>
            }
          />
          <Route
            path="/admin/webhooks"
            element={
              <ProtectedRoute roles={['ADMIN']}>
                <WebhookMonitoringPage />
              </ProtectedRoute>
            }
          />

          <Route path="*" element={<Navigate to="/" replace />} />
        </Route>
      </Routes>
    </AuthProvider>
  );
}
