import { Link } from 'react-router-dom';
import { useAuth } from '../context/AuthContext';

export function LandingPage() {
  const { user } = useAuth();

  return (
    <div className="space-y-12">
      <section className="rounded-2xl border border-slate-800 bg-gradient-to-br from-slate-900 via-slate-900 to-emerald-950/30 p-8 md:p-12">
        <span className="inline-flex items-center rounded-full border border-emerald-500/30 bg-emerald-500/10 px-3 py-1 text-xs font-medium text-emerald-300">
          Event-Driven Architecture • Go + RabbitMQ + PostgreSQL
        </span>
        <h1 className="mt-4 text-4xl font-bold tracking-tight text-white md:text-5xl">
          Asynchronous Order Processing &amp; Real-Time Visibility
        </h1>
        <p className="mt-4 max-w-2xl text-slate-300 text-lg">
          FlowSync decouples order intake from inventory reservation and email delivery using the
          transactional outbox pattern, durable RabbitMQ queues, exponential-backoff retries, and live WebSockets.
        </p>
        <div className="mt-8 flex flex-wrap gap-3">
          {user ? (
            <Link
              to={user.role === 'CUSTOMER' ? '/orders/new' : '/admin'}
              className="rounded-xl bg-emerald-500 px-5 py-2.5 font-semibold text-slate-950 hover:bg-emerald-400"
            >
              {user.role === 'CUSTOMER' ? 'Place an Order' : 'Open Operations Dashboard'}
            </Link>
          ) : (
            <Link
              to="/login"
              className="rounded-xl bg-emerald-500 px-5 py-2.5 font-semibold text-slate-950 hover:bg-emerald-400"
            >
              Get Started
            </Link>
          )}
          <Link
            to="/products"
            className="rounded-xl border border-slate-700 px-5 py-2.5 font-semibold text-slate-200 hover:bg-slate-800"
          >
            Browse Catalogue
          </Link>
        </div>
      </section>

      <section className="grid gap-4 md:grid-cols-4">
        {[
          { title: 'Transactional Outbox', desc: 'Orders & OrderCreated events commit atomically in PostgreSQL.' },
          { title: 'Idempotent Workers', desc: 'Inventory & Email workers safely handle duplicate broker deliveries.' },
          { title: 'Backoff & DLQ', desc: 'Failed jobs retry via 1s→16s TTL queues before reaching the DLQ.' },
          { title: 'Live WebSockets', desc: 'RabbitMQ fanout bridge pushes real-time status updates to clients.' },
        ].map((card) => (
          <div key={card.title} className="rounded-xl border border-slate-800 bg-slate-900/60 p-5">
            <h3 className="font-semibold text-white">{card.title}</h3>
            <p className="mt-1.5 text-sm text-slate-400">{card.desc}</p>
          </div>
        ))}
      </section>
    </div>
  );
}

