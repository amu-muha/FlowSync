import { useEffect, useState } from 'react';
import { apiRequest } from '../../lib/api';
import type { WebhookEvent } from '../../lib/types';
import { StatusBadge } from '../../components/StatusBadge';

export function WebhookMonitoringPage() {
  const [events, setEvents] = useState<WebhookEvent[]>([]);

  useEffect(() => {
    apiRequest<WebhookEvent[]>('/webhooks/events?limit=50').then(setEvents);
  }, []);

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-2xl font-bold text-white">Webhook Monitoring</h1>
        <p className="text-sm text-slate-400">Incoming payment webhooks verified via HMAC-SHA256.</p>
      </div>

      <div className="rounded-2xl border border-slate-800 bg-slate-900/60 overflow-x-auto">
        <table className="w-full text-left text-sm">
          <thead className="bg-slate-950/60 text-xs uppercase text-slate-400">
            <tr>
              <th className="px-4 py-3">Provider</th>
              <th className="px-4 py-3">External ID</th>
              <th className="px-4 py-3">Event Type</th>
              <th className="px-4 py-3">Signature</th>
              <th className="px-4 py-3">Status</th>
              <th className="px-4 py-3">Received</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-800">
            {events.map((ev) => (
              <tr key={ev.id} className="hover:bg-slate-800/30">
                <td className="px-4 py-3 text-white">{ev.provider}</td>
                <td className="px-4 py-3 font-mono text-xs text-slate-300">{ev.externalEventId}</td>
                <td className="px-4 py-3 text-slate-200">{ev.eventType}</td>
                <td className="px-4 py-3">
                  <span className={ev.signatureValid ? 'text-emerald-400 text-xs' : 'text-rose-400 text-xs'}>
                    {ev.signatureValid ? 'Verified' : 'Invalid'}
                  </span>
                </td>
                <td className="px-4 py-3"><StatusBadge status={ev.status} /></td>
                <td className="px-4 py-3 text-slate-400">{new Date(ev.receivedAt).toLocaleString()}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}

