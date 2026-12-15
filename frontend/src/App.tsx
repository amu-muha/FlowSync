export default function App() {
  return (
    <div className="min-h-screen bg-slate-950 text-slate-100 flex items-center justify-center p-6">
      <div className="max-w-xl w-full rounded-2xl border border-slate-800 bg-slate-900/70 p-8 shadow-xl">
        <div className="inline-flex items-center gap-2 rounded-full bg-emerald-500/10 px-3 py-1 text-xs font-medium text-emerald-400 border border-emerald-500/20 mb-4">
          Event-Driven Architecture
        </div>
        <h1 className="text-3xl font-bold tracking-tight text-white">FlowSync</h1>
        <p className="mt-2 text-slate-400">
          Distributed Order Processing &amp; Real-Time Notification Platform.
        </p>
        <div className="mt-6 grid grid-cols-2 gap-3 text-sm">
          <div className="rounded-lg border border-slate-800 bg-slate-950/60 p-3">
            <div className="text-slate-400">Backend</div>
            <div className="font-semibold text-white">Go + Chi + pgx + RabbitMQ</div>
          </div>
          <div className="rounded-lg border border-slate-800 bg-slate-950/60 p-3">
            <div className="text-slate-400">Frontend</div>
            <div className="font-semibold text-white">React + TypeScript + Tailwind</div>
          </div>
        </div>
      </div>
    </div>
  );
}

