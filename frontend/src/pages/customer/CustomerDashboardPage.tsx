import { useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { apiRequest, formatCents } from '../../lib/api';
import type { OrderSummary, WSMessage } from '../../lib/types';
import { StatusBadge } from '../../components/StatusBadge';

export function CustomerDashboardPage() {
  const [orders, setOrders] = useState<OrderSummary[]>([]);
  const [loading, setLoading] = useState(true);

  const load = async () => {
    try {
      const data = await apiRequest<OrderSummary[]>('/orders/my-orders?limit=5');
      setOrders(data);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    load();
    const onWS = (e: Event) => {
      const msg = (e as CustomEvent<WSMessage>).detail;
      if (msg.data?.orderId && msg.data?.status) {
        setOrders((prev) =>
          prev.map((o) => (o.id === msg.data.orderId ? { ...o, status: msg.data.status! } : o))
        );
      }
    };
    window.addEventListener('flowsync:ws-event', onWS);
    return () => window.removeEventListener('flowsync:ws-event', onWS);
  }, []);

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-2xl font-bold text-white">Customer Dashboard</h1>
          <p className="text-sm text-slate-400">Real-time overview of your recent orders.</p>
        </div>
        <Link
          to="/orders/new"
          className="rounded-xl bg-emerald-500 px-4 py-2 text-sm font-semibold text-slate-950 hover:bg-emerald-400"
        >
          + Place Order
        </Link>
      </div>

      <div className="rounded-2xl border border-slate-800 bg-slate-900/60 overflow-hidden">
        <div className="border-b border-slate-800 px-5 py-3.5 flex items-center justify-between">
          <h2 className="font-semibold text-white">Recent Orders</h2>
          <Link to="/orders/history" className="text-xs text-emerald-400 hover:underline">
            View All
          </Link>
        </div>
        {loading ? (
          <div className="p-6 text-sm text-slate-400">Loading orders…</div>
        ) : orders.length === 0 ? (
          <div className="p-6 text-sm text-slate-400">No orders yet. Place your first order!</div>
        ) : (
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
                    <Link to={`/orders/${o.id}`} className="text-emerald-400 hover:underline text-xs font-medium">
                      Track →
                    </Link>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </div>
  );
}

