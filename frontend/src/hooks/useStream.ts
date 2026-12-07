import { useEffect } from "react";
import { useStore } from "../store";
import { API_BASE } from "../types";
import type { ApiDevice, TelemetryEvent } from "../types";

// EventSource reconnects on its own; the server sends a fresh snapshot on every connect.
export function useStream() {
  useEffect(() => {
    const { hydrate, applyTelemetry, setConn } = useStore.getState();
    const es = new EventSource(`${API_BASE}/api/stream`);
    es.onopen = () => setConn("open");
    es.onerror = () => setConn("reconnecting");
    es.addEventListener("snapshot", (ev) =>
      hydrate(JSON.parse((ev as MessageEvent).data) as ApiDevice[]),
    );
    es.addEventListener("telemetry", (ev) =>
      applyTelemetry(JSON.parse((ev as MessageEvent).data) as TelemetryEvent),
    );
    es.addEventListener("device", (ev) =>
      hydrate([JSON.parse((ev as MessageEvent).data) as ApiDevice]),
    );
    return () => es.close();
  }, []);
}
