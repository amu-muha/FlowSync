import { useCallback, useEffect, useState } from 'react';
import { Link, Outlet, useNavigate } from 'react-router-dom';
import { useAuth } from '../context/AuthContext';
import { useWebSocket } from '../hooks/useWebSocket';
import { apiRequest } from '../lib/api';
import type { WSMessage } from '../lib/types';

export function Layout() {
  const { user, logout } = useAuth();
  const navigate = useNavigate();
  const [unreadCount, setUnreadCount] = useState(0);
  const [toasts, setToasts] = useState<WSMessage[]>([]);

  const fetchUnread = useCallback(async () => {
    if (!user) return;
    try {
      const res = await apiRequest<{ unreadCount: number }>('/notifications/unread-count');
      setUnreadCount(res.unreadCount);
    } catch {
      // ignore
    }
  }, [user]);

  useEffect(() => {
    fetchUnread();
  }, [fetchUnread]);

  const { connected } = useWebSocket(Boolean(user), (msg) => {
    setToasts((prev) => [msg, ...prev].slice(0, 4));
    setUnreadCount((c) => c + 1);
    window.dispatchEvent(new CustomEvent('flowsync:ws-event', { detail: msg }));
  });

  const handleLogout = async () => {
    await logout();
    navigate('/login');
  };

  return (
    <div className="min-h-screen bg-slate-950 text-slate-100 flex flex-col">
      <header className="border-b border-slate-800 bg-slate-900/70 backdrop-blur">
        <div className="mx-auto max-w-7xl px-4 py-3 flex flex-wrap items-center justify-between gap-4">
          <div className="flex items-center gap-6">
            <Link to="/" className="text-lg font-bold tracking-tight text-white flex items-center gap-2">
              <span className="h-2.5 w-2.5 rounded-full bg-emerald-400" />
              FlowSync
            </Link>

            <nav className="flex flex-wrap items-center gap-4 text-sm text-slate-300">
              <Link to="/products" className="hover:text-white">Products</Link>
              {user?.role === 'CUSTOMER' && (
                <>
                  <Link to="/dashboard" className="hover:text-white">Dashboard</Link>
                  <Link to="/orders/new" className="hover:text-white">New Order</Link>
                  <Link to="/orders/history" className="hover:text-white">My Orders</Link>
                </>
              )}
              {(user?.role === 'ADMIN' || user?.role === 'MANAGER') && (
                <Link to="/admin" className="hover:text-white">Admin</Link>
              )}
              {user?.role === 'ADMIN' && (
                <>
                  <Link to="/admin/events" className="hover:text-white">Events</Link>
                  <Link to="/admin/workers" className="hover:text-white">Workers</Link>
                  <Link to="/admin/dlq" className="hover:text-white">DLQ</Link>
                  <Link to="/admin/webhooks" className="hover:text-white">Webhooks</Link>
                </>
              )}
            </nav>
          </div>

          <div className="flex items-center gap-4 text-sm">
            {user ? (
              <>
                <span className="inline-flex items-center gap-1.5 text-xs text-slate-400">
                  <span className={`h-2 w-2 rounded-full ${connected ? 'bg-emerald-400' : 'bg-amber-400'}`} />
                  {connected ? 'Live' : 'Reconnecting'}
                </span>
                <Link
                  to="/notifications"
                  className="rounded-lg border border-slate-700 px-2.5 py-1 text-slate-200 hover:bg-slate-800"
                >
                  Notifications {unreadCount > 0 && (
                    <span className="ml-1 rounded-full bg-emerald-500 px-1.5 py-0.5 text-xs text-slate-950 font-semibold">
                      {unreadCount}
                    </span>
                  )}
                </Link>
                <span className="text-slate-400 hidden sm:inline">
                  {user.fullName} ({user.role})
                </span>
                <button
                  onClick={handleLogout}
                  className="rounded-lg bg-slate-800 px-3 py-1.5 text-slate-200 hover:bg-slate-700"
                >
                  Logout
                </button>
              </>
            ) : (
              <Link
                to="/login"
                className="rounded-lg bg-emerald-500 px-3.5 py-1.5 font-medium text-slate-950 hover:bg-emerald-400"
              >
                Sign In
              </Link>
            )}
          </div>
        </div>
      </header>

      {toasts.length > 0 && (
        <div className="fixed bottom-4 right-4 z-50 flex flex-col gap-2 max-w-sm">
          {toasts.map((t) => (
            <div
              key={t.eventId}
              className="rounded-xl border border-emerald-500/30 bg-slate-900/95 p-3 shadow-xl text-sm flex items-start justify-between gap-3"
            >
              <div>
                <div className="font-semibold text-emerald-300">{t.event}</div>
                <div className="text-slate-300 text-xs mt-0.5">
                  Order {t.data.orderId?.slice(0, 8)}… → <span className="font-medium text-white">{t.data.status}</span>
                </div>
              </div>
              <button
                onClick={() => setToasts((prev) => prev.filter((x) => x.eventId !== t.eventId))}
                className="text-slate-400 hover:text-white text-xs"
              >
                ✕
              </button>
            </div>
          ))}
        </div>
      )}

      <main className="mx-auto w-full max-w-7xl flex-1 px-4 py-8">
        <Outlet />
      </main>
    </div>
  );
}

