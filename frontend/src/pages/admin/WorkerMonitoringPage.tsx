import { useCallback, useEffect, useState } from 'react';
import { apiRequest } from '../../lib/api';
import type { WorkerHealthResponse } from '../../lib/types';
import { StatusBadge } from '../../components/StatusBadge';

export function WorkerMonitoringPage() {
  const [health, setHealth] = useState<WorkerHealthResponse | null>(null);

  const load = useCallback(async () => {
    const data = await apiRequest<WorkerHealthResponse>('/workers/health');
    setHealth(data);
  }, []);

  useEffect(() => {
    load();
    const id = window.setInterval(load, 5000);
    return () => window.clearInterval(id);
  }, [load]);

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-2xl font-bold text-white">Worker Monitoring</h1>
          <p className="text-sm text-slate-400">Live heartbeats and throughput from background workers.</p>
        </div>
        {health && (
          <div className="text-sm text-slate-300">
            Online: <span className="font-bold text-emerald-400">{health.onlineCount}</span> • Stale:{' '}
            <span className="font-bold text-rose-400">{health.staleCount}</span>
          </div>
        )}
      </div>

      <div className="grid gap-4 md:grid-cols-2">
        {health?.workers.map((w) => (
          <div key={w.id} className="rounded-xl border border-slate-800 bg-slate-900/60 p-5 space-y-3">
            <div className="flex items-center justify-between">
              <div>
                <div className="font-mono text-sm font-semibold text-white">{w.workerId}</div>
                <div className="text-xs text-slate-400 uppercase">{w.workerType} worker</div>
              </div>
              <StatusBadge status={w.effectiveStatus} />
            </div>
            <div className="grid grid-cols-3 gap-2 text-xs border-t border-slate-800 pt-3">
              <div>
                <div className="text-slate-400">Processed</div>
                <div className="text-base font-bold text-white">{w.processedCount}</div>
              </div>
              <div>
                <div className="text-slate-400">Failed</div>
                <div className="text-base font-bold text-rose-400">{w.failedCount}</div>
              </div>
              <div>
                <div className="text-slate-400">Last Heartbeat</div>
                <div className="text-slate-200">{new Date(w.lastHeartbeatAt).toLocaleTimeString()}</div>
              </div>
            </div>
          </div>
        ))}
      </div>
    </div>
  );
}

