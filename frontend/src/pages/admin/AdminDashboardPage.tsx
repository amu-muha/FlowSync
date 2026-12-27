import { useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { useAuth } from '../../context/AuthContext';
import { apiRequest, formatCents } from '../../lib/api';
import type {
  EventAnalytics,
  FailureAnalytics,
  OrderAnalytics,
  OrderSummary,
  WorkerAnalytics,
} from '../../lib/types';
import { StatusBadge } from '../../components/StatusBadge';

export function AdminDashboardPage() {
  const { user } = useAuth();
  const [orderStats, setOrderStats] = useState<OrderAnalytics | null>(null);
  const [eventStats, setEventStats] = useState<EventAnalytics | null>(null);
  const [workerStats, setWorkerStats] = useState<WorkerAnalytics | null>(null);
  const [failureStats, setFailureStats] = useState<FailureAnalytics | null>(null);
  const [orders, setOrders] = useState<OrderSummary[]>([]);

  useEffect(() => {
    apiRequest<OrderAnalytics>('/analytics/orders').then(setOrderStats).catch(() => {});
    apiRequest<OrderSummary[]>('/orders?limit=15').then(setOrders).catch(() => {});

    if (user?.role === 'ADMIN') {
      apiRequest<EventAnalytics>('/analytics/events').then(setEventStats).catch(() => {});
      apiRequest<WorkerAnalytics>('/analytics/workers').then(setWorkerStats).catch(() => {});
      apiRequest<FailureAnalytics>('/analytics/failures').then(setFailureStats).catch(() => {});
    }
  }, [user?.role]);

  return (
    <div className="space-y-8">
      <div>
        <h1 className="text-2xl font-bold text-white">Operations Dashboard</h1>
        <p className="text-sm text-slate-400">Business metrics, event throughput, and worker health.</p>
      </div>

      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <div className="rounded-xl border border-slate-800 bg-slate-900/60 p-5">
          <div className="text-xs text-slate-400">Total Orders</div>
          <div className="mt-1 text-2xl font-bold text-white">{orderStats?.total_orders ?? '—'}</div>
          <div className="mt-1 text-xs text-emerald-400">
            Revenue: {orderStats ? formatCents(orderStats.total_revenue_cents) : '—'}
          </div>
        </div>
        <div className="rounded-xl border border-slate-800 bg-slate-900/60 p-5">
          <div className="text-xs text-slate-400">Processed Events</div>
          <div className="mt-1 text-2xl font-bold text-white">{eventStats?.processed ?? '—'}</div>
          <div className="mt-1 text-xs text-slate-400">
            Pending outbox: {eventStats?.unpublishedOutbox ?? '—'}
          </div>
        </div>
        <div className="rounded-xl border border-slate-800 bg-slate-900/60 p-5">
          <div className="text-xs text-slate-400">Online Workers</div>
          <div className="mt-1 text-2xl font-bold text-white">
            {workerStats ? `${workerStats.online_workers} / ${workerStats.total_workers}` : '—'}
          </div>
          <div className="mt-1 text-xs text-slate-400">
            Handled: {workerStats?.total_processed ?? '—'}
          </div>
        </div>
        <div className="rounded-xl border border-slate-800 bg-slate-900/60 p-5">
          <div className="text-xs text-slate-400">Unreplayed DLQ</div>
          <div className="mt-1 text-2xl font-bold text-rose-400">{failureStats?.unreplayed_dlq_count ?? '—'}</div>
          <div className="mt-1 text-xs text-slate-400">
            Failed orders: {orderStats?.failed_orders ?? '—'}
          </div>
        </div>
      </div>

      <div className="rounded-2xl border border-slate-800 bg-slate-900/60 overflow-hidden">
        <div className="border-b border-slate-800 px-5 py-3.5 font-semibold text-white">
          Recent Orders
        </div>
        <table className="w-full text-left text-sm">
          <thead className="bg-slate-950/60 text-xs uppercase text-slate-400">
            <tr>
              <th className="px-5 py-3">Order ID</th>
              <th className="px-5 py-3">Status</th>
              <th className="px-5 py-3">Total</th>
              <th className="px-5 py-3">Created</th>
              <th className="px-5 py-3" />
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-800">
            {orders.map((o) => (
              <tr key={o.id} className="hover:bg-slate-800/30">
                <td className="px-5 py-3 font-mono text-xs text-slate-300">{o.id}</td>
                <td className="px-5 py-3"><StatusBadge status={o.status} /></td>
                <td className="px-5 py-3 text-white">{formatCents(o.totalAmount)}</td>
                <td className="px-5 py-3 text-slate-400">{new Date(o.createdAt).toLocaleString()}</td>
                <td className="px-5 py-3 text-right">
                  <Link to={`/orders/${o.id}`} className="text-emerald-400 hover:underline text-xs">
                    Inspect →
                  </Link>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}

