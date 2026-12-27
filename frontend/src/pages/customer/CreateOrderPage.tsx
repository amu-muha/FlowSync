import { useEffect, useState, type FormEvent } from 'react';
import { useNavigate } from 'react-router-dom';
import { ApiError, apiRequest, formatCents } from '../../lib/api';
import type { Product } from '../../lib/types';

export function CreateOrderPage() {
  const navigate = useNavigate();
  const [products, setProducts] = useState<Product[]>([]);
  const [quantities, setQuantities] = useState<Record<string, number>>({});
  const [error, setError] = useState('');
  const [submitting, setSubmitting] = useState(false);

  useEffect(() => {
    apiRequest<Product[]>('/products?limit=50').then(setProducts);
  }, []);

  const selectedItems = Object.entries(quantities)
    .filter(([, qty]) => qty > 0)
    .map(([productId, quantity]) => ({ productId, quantity }));

  const totalCents = selectedItems.reduce((sum, item) => {
    const prod = products.find((p) => p.id === item.productId);
    return sum + (prod ? prod.priceCents * item.quantity : 0);
  }, 0);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    if (selectedItems.length === 0) {
      setError('Select at least one product.');
      return;
    }
    setError('');
    setSubmitting(true);
    try {
      const res = await apiRequest<{ orderId: string; status: string }>('/orders', {
        method: 'POST',
        body: JSON.stringify({ items: selectedItems }),
      });
      navigate(`/orders/${res.orderId}`);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to place order');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <form onSubmit={handleSubmit} className="space-y-6 max-w-3xl">
      <div>
        <h1 className="text-2xl font-bold text-white">Create Order</h1>
        <p className="text-sm text-slate-400">
          Submitted orders return <code className="text-emerald-300">202 Accepted</code> immediately and process asynchronously.
        </p>
      </div>

      {error && (
        <div className="rounded-xl border border-rose-500/30 bg-rose-500/10 p-3 text-sm text-rose-300">
          {error}
        </div>
      )}

      <div className="rounded-2xl border border-slate-800 bg-slate-900/60 divide-y divide-slate-800">
        {products.map((p) => (
          <div key={p.id} className="p-4 flex items-center justify-between gap-4">
            <div>
              <div className="font-semibold text-white">{p.name}</div>
              <div className="text-xs text-slate-400">
                {formatCents(p.priceCents)} • {p.availableQty} available
              </div>
            </div>
            <input
              type="number"
              min={0}
              max={Math.max(p.availableQty, 100)}
              value={quantities[p.id] ?? 0}
              onChange={(e) =>
                setQuantities((prev) => ({ ...prev, [p.id]: Math.max(0, Number(e.target.value)) }))
              }
              className="w-24 rounded-lg border border-slate-700 bg-slate-950 px-3 py-1.5 text-right text-white"
            />
          </div>
        ))}
      </div>

      <div className="flex items-center justify-between rounded-xl border border-slate-800 bg-slate-900/60 p-4">
        <div className="text-sm text-slate-300">
          Estimated Total: <span className="text-lg font-bold text-white ml-2">{formatCents(totalCents)}</span>
        </div>
        <button
          type="submit"
          disabled={submitting}
          className="rounded-xl bg-emerald-500 px-5 py-2.5 text-sm font-semibold text-slate-950 hover:bg-emerald-400 disabled:opacity-50"
        >
          {submitting ? 'Submitting…' : 'Place Order'}
        </button>
      </div>
    </form>
  );
}

