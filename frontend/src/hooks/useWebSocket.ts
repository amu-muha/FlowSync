import { useEffect, useRef, useState } from 'react';
import { getStoredAccessToken } from '../lib/api';
import type { WSMessage } from '../lib/types';

export function useWebSocket(enabled: boolean, onEvent: (msg: WSMessage) => void) {
  const [connected, setConnected] = useState(false);
  const seenEventIds = useRef<Set<string>>(new Set());
  const onEventRef = useRef(onEvent);
  onEventRef.current = onEvent;

  useEffect(() => {
    if (!enabled) {
      setConnected(false);
      return;
    }

    let closed = false;
    let attempt = 0;
    let ws: WebSocket | null = null;
    let timer: number | undefined;

    const connect = () => {
      if (closed) return;
      const token = getStoredAccessToken();
      if (!token) return;

      const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
      const url = `${proto}//${window.location.host}/ws?token=${encodeURIComponent(token)}`;
      ws = new WebSocket(url);

      ws.onopen = () => {
        attempt = 0;
        setConnected(true);
      };

      ws.onmessage = (ev) => {
        try {
          const msg = JSON.parse(ev.data) as WSMessage;
          if (msg.eventId && seenEventIds.current.has(msg.eventId)) {
            return; // Deduplicate repeated WebSocket deliveries
          }
          if (msg.eventId) {
            seenEventIds.current.add(msg.eventId);
          }
          onEventRef.current(msg);
        } catch {
          // Ignore malformed frames
        }
      };

      ws.onclose = () => {
        setConnected(false);
        if (!closed) {
          const delay = Math.min(1000 * 2 ** attempt, 16000);
          attempt += 1;
          timer = window.setTimeout(connect, delay);
        }
      };

      ws.onerror = () => {
        ws?.close();
      };
    };

    connect();

    return () => {
      closed = true;
      if (timer) window.clearTimeout(timer);
      ws?.close();
    };
  }, [enabled]);

  return { connected };
}

