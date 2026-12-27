import { useCallback, useEffect, useState } from 'react';
import { apiRequest } from '../../lib/api';
import type { DeadLetterEvent } from '../../lib/types';

export function DeadLetterQueuePage() {
  const [items, setItems] = useState<DeadLetterEvent[]>([]);

  const load = useCallback(async () => {
    const data = await apiRequest<DeadLetterEvent[]>('/dead-letters?limit=50');
    setItems(data);
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  const replay = async (id: string) => {
    await apiRequest(`/dead-letters/${id}/replay`, { method: 'POST' });
    await load();
  };

  const archive = async (id: string) => {
    await apiRequest(`/dead-letters/${id}`, { method: 'DELETE' });
    setItems((prev) => prev.filter((x) => x.id !== id));
  };

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-2xl font-bold text-white">Dead Letter Queue</h1>
        <p className="text-sm text-slate-400">Inspect permanently failed messages and replay them idempotently.</p>
      </div>

      {items.length === 0 ? (
        <div className="rounded-xl border border-slate-800 bg-slate-900/60 p-6 text-sm text-slate-400">
          Dead letter queue is empty.
        </div>
      ) : (
        <div className="space-y-3">
          {items.map((dl) => (
            <div key={dl.id} className="rounded-xl border border-slate-800 bg-slate-900/60 p-5 space-y-2">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div>
                  <span className="font-semibold text-white">{dl.eventType}</span>
                  <span className="ml-2 font-mono text-xs text-slate-400">{dl.originalEventId}</span>
                </div>
                <div className="flex items-center gap-2">
                  <button
                    onClick={() => replay(dl.id)}
                    className="rounded-lg bg-emerald-500/20 px-3 py-1 text-xs font-medium text-emerald-300 hover:bg-emerald-500/30"
                  >
                    Replay
                  </button>
                  <button
                    onClick={() => archive(dl.id)}
                    className="rounded-lg border border-slate-700 px-3 py-1 text-xs text-slate-300 hover:bg-slate-800"
                  >
                    Archive
                  </button>
                </div>
              </div>
              <div className="text-xs text-rose-400">
                Queue: {dl.queueName} • Attempts: {dl.attemptCount} • Reason: {dl.failureReason}
              </div>
              {dl.replayedAt && (
                <div className="text-xs text-emerald-400">
                  Replayed at {new Date(dl.replayedAt).toLocaleString()}
                </div>
              )}
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

