import { useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { apiRequest, formatCents } from '../../lib/api';
import type { OrderSummary } from '../../lib/types';
import { StatusBadge } from '../../components/StatusBadge';

export function OrderHistoryPage() {
  const [orders, setOrders] = useState<OrderSummary[]>([]);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    apiRequest<OrderSummary[]>('/orders/my-orders?limit=50')
      .then(setOrders)
      .finally(() => setLoading(false));
  }, []);

  return (
    <div className="space-y-6">
      <h1 className="text-2xl font-bold text-white">Order History</h1>
      {loading ? (
        <div className="text-sm text-slate-400">Loading order history…</div>
      ) : (
        <div className="rounded-2xl border border-slate-800 bg-slate-900/60 overflow-hidden">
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
                      Details →
                    </Link>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}

