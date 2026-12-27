import { useCallback, useEffect, useState } from 'react';
import { apiRequest } from '../../lib/api';
import type { EventRecord } from '../../lib/types';
import { StatusBadge } from '../../components/StatusBadge';

export function EventMonitoringPage() {
  const [events, setEvents] = useState<EventRecord[]>([]);
  const [statusFilter, setStatusFilter] = useState('');

  const load = useCallback(async () => {
    const query = statusFilter ? `?status=${statusFilter}&limit=50` : '?limit=50';
    const data = await apiRequest<EventRecord[]>(`/events${query}`);
    setEvents(data);
  }, [statusFilter]);

  useEffect(() => {
    load();
  }, [load]);

  const handleRetry = async (id: string) => {
    await apiRequest(`/events/${id}/retry`, { method: 'POST' });
    await load();
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-2xl font-bold text-white">Event Monitoring</h1>
          <p className="text-sm text-slate-400">Inspect idempotent consumer records and retry failed events.</p>
        </div>
        <select
          value={statusFilter}
          onChange={(e) => setStatusFilter(e.target.value)}
          className="rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-sm text-white"
        >
          <option value="">All Statuses</option>
          <option value="PROCESSED">PROCESSED</option>
          <option value="FAILED">FAILED</option>
          <option value="PENDING">PENDING</option>
        </select>
      </div>

      <div className="rounded-2xl border border-slate-800 bg-slate-900/60 overflow-x-auto">
        <table className="w-full text-left text-sm">
          <thead className="bg-slate-950/60 text-xs uppercase text-slate-400">
            <tr>
              <th className="px-4 py-3">Event ID</th>
              <th className="px-4 py-3">Type</th>
              <th className="px-4 py-3">Consumer</th>
              <th className="px-4 py-3">Status</th>
              <th className="px-4 py-3">Attempts</th>
              <th className="px-4 py-3" />
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-800">
            {events.map((ev) => (
              <tr key={ev.id} className="hover:bg-slate-800/30">
                <td className="px-4 py-3 font-mono text-xs text-slate-300">{ev.eventId}</td>
                <td className="px-4 py-3 text-white">{ev.eventType}</td>
                <td className="px-4 py-3 text-slate-300">{ev.consumerName}</td>
                <td className="px-4 py-3"><StatusBadge status={ev.status} /></td>
                <td className="px-4 py-3 text-slate-300">{ev.attemptCount}</td>
                <td className="px-4 py-3 text-right">
                  {ev.status === 'FAILED' && (
                    <button
                      onClick={() => handleRetry(ev.id)}
                      className="rounded-lg bg-amber-500/20 px-2.5 py-1 text-xs font-medium text-amber-300 hover:bg-amber-500/30"
                    >
                      Retry
                    </button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}

