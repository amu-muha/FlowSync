import { useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { useAuth } from '../../context/AuthContext';
import { apiRequest, formatCents } from '../../lib/api';
import type { Product } from '../../lib/types';

export function ProductsPage() {
  const { user } = useAuth();
  const [products, setProducts] = useState<Product[]>([]);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    apiRequest<Product[]>('/products?limit=50', {}, false)
      .then(setProducts)
      .finally(() => setLoading(false));
  }, []);

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-2xl font-bold text-white">Product Catalogue</h1>
          <p className="text-sm text-slate-400">Live inventory quantities available for async ordering.</p>
        </div>
        {user?.role === 'CUSTOMER' && (
          <Link
            to="/orders/new"
            className="rounded-xl bg-emerald-500 px-4 py-2 text-sm font-semibold text-slate-950 hover:bg-emerald-400"
          >
            Create Order
          </Link>
        )}
      </div>

      {loading ? (
        <div className="text-sm text-slate-400">Loading products…</div>
      ) : products.length === 0 ? (
        <div className="rounded-xl border border-slate-800 bg-slate-900/60 p-6 text-sm text-slate-400">
          No active products available.
        </div>
      ) : (
        <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
          {products.map((p) => (
            <div key={p.id} className="rounded-xl border border-slate-800 bg-slate-900/60 p-5 flex flex-col justify-between">
              <div>
                <div className="flex items-center justify-between gap-2">
                  <span className="font-mono text-xs text-slate-400">{p.sku}</span>
                  <span className={`text-xs font-medium ${p.availableQty > 0 ? 'text-emerald-400' : 'text-rose-400'}`}>
                    {p.availableQty} in stock
                  </span>
                </div>
                <h3 className="mt-2 text-lg font-semibold text-white">{p.name}</h3>
                <p className="mt-1 text-sm text-slate-400">{p.description || 'No description'}</p>
              </div>
              <div className="mt-4 pt-3 border-t border-slate-800 flex items-center justify-between">
                <span className="text-lg font-bold text-white">{formatCents(p.priceCents)}</span>
                {user?.role === 'CUSTOMER' && (
                  <Link to="/orders/new" className="text-xs font-medium text-emerald-400 hover:underline">
                    Order →
                  </Link>
                )}
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

