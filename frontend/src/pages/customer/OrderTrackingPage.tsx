import { useCallback, useEffect, useState } from 'react';
import { useParams } from 'react-router-dom';
import { apiRequest, formatCents } from '../../lib/api';
import type { OrderDetail, OrderEventRecord, WSMessage } from '../../lib/types';
import { StatusBadge } from '../../components/StatusBadge';

export function OrderTrackingPage() {
  const { id } = useParams<{ id: string }>();
  const [order, setOrder] = useState<OrderDetail | null>(null);
  const [events, setEvents] = useState<OrderEventRecord[]>([]);
  const [loading, setLoading] = useState(true);

  const load = useCallback(async () => {
    if (!id) return;
    try {
      const [detail, evs] = await Promise.all([
        apiRequest<OrderDetail>(`/orders/${id}`),
        apiRequest<OrderEventRecord[]>(`/orders/${id}/events`),
      ]);
      setOrder(detail);
      setEvents(evs);
    } finally {
      setLoading(false);
    }
  }, [id]);

  useEffect(() => {
    load();
    const onWS = (e: Event) => {
      const msg = (e as CustomEvent<WSMessage>).detail;
      if (msg.data?.orderId === id) {
        load();
      }
    };
    window.addEventListener('flowsync:ws-event', onWS);
    return () => window.removeEventListener('flowsync:ws-event', onWS);
  }, [id, load]);

  const handleCancel = async () => {
    if (!id) return;
    await apiRequest(`/orders/${id}/cancel`, { method: 'POST' });
    await load();
  };

  if (loading) return <div className="text-sm text-slate-400">Loading order details…</div>;
  if (!order) return <div className="text-sm text-rose-400">Order not found.</div>;

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <div className="text-xs font-mono text-slate-400">Order {order.id}</div>
          <div className="mt-1 flex items-center gap-3">
            <h1 className="text-2xl font-bold text-white">Order Tracking</h1>
            <StatusBadge status={order.status} />
          </div>
          {order.failureReason && (
            <p className="mt-1 text-sm text-rose-400">Reason: {order.failureReason}</p>
          )}
        </div>
        {(order.status === 'PENDING' || order.status === 'PROCESSING') && (
          <button
            onClick={handleCancel}
            className="rounded-xl border border-rose-500/40 px-4 py-2 text-sm text-rose-300 hover:bg-rose-500/10"
          >
            Cancel Order
          </button>
        )}
      </div>

      <div className="grid gap-6 md:grid-cols-2">
        <div className="rounded-2xl border border-slate-800 bg-slate-900/60 p-5">
          <h2 className="font-semibold text-white mb-4">Items ({formatCents(order.totalAmount)})</h2>
          <div className="space-y-3 text-sm">
            {order.items.map((it) => (
              <div key={it.id} className="flex justify-between border-b border-slate-800 pb-2">
                <div>
                  <div className="text-white font-medium">{it.productName}</div>
                  <div className="text-xs text-slate-400">SKU: {it.productSku} • Qty: {it.quantity}</div>
                </div>
                <div className="text-slate-200">{formatCents(it.unitPrice * it.quantity)}</div>
              </div>
            ))}
          </div>
        </div>

        <div className="rounded-2xl border border-slate-800 bg-slate-900/60 p-5">
          <h2 className="font-semibold text-white mb-4">Event Processing History</h2>
          {events.length === 0 ? (
            <p className="text-sm text-slate-400">Waiting for workers to process outbox event…</p>
          ) : (
            <div className="space-y-3 text-sm">
              {events.map((ev) => (
                <div key={ev.id} className="rounded-lg border border-slate-800 bg-slate-950/60 p-3">
                  <div className="flex items-center justify-between">
                    <span className="font-medium text-white">{ev.eventType}</span>
                    <StatusBadge status={ev.status} />
                  </div>
                  <div className="mt-1 text-xs text-slate-400">
                    Consumer: {ev.consumerName} • Attempts: {ev.attemptCount}
                  </div>
                  {ev.errorMessage && <div className="mt-1 text-xs text-rose-400">{ev.errorMessage}</div>}
                </div>
              ))}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}

