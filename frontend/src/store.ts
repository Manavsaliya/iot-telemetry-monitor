import { create } from "zustand";
import type { ApiDevice, ConnState, Device, TelemetryEvent } from "./types";

interface State {
  devices: Record<string, Device>;
  /** Changes only when the device set changes, so marker layout isn't recomputed per reading. */
  ids: string[];
  conn: ConnState;
  /** Bumped on every (re)hydrate after the first; consumers refetch history to close gaps. */
  epoch: number;
  selected: string | null;
  hydrated: boolean;
  hydrate: (list: ApiDevice[]) => void;
  applyTelemetry: (e: TelemetryEvent) => void;
  setConn: (c: ConnState) => void;
  select: (id: string | null) => void;
}

const fromApi = (d: ApiDevice): Device => ({
  id: d.device_id,
  lat: d.latitude,
  lon: d.longitude,
  temp: d.temperature_c,
  hum: d.humidity_pct,
  lastSeen: Date.parse(d.last_seen),
});

export const useStore = create<State>((set) => ({
  devices: {},
  ids: [],
  conn: "connecting",
  epoch: 0,
  selected: null,
  hydrated: false,
  hydrate: (list) =>
    set((s) => {
      const devices = { ...s.devices };
      for (const d of list) {
        const next = fromApi(d);
        const cur = devices[next.id];
        // Keep a newer live reading if the snapshot is behind.
        devices[next.id] = cur && cur.lastSeen > next.lastSeen ? cur : next;
      }
      return {
        devices,
        ids: Object.keys(devices).sort(),
        hydrated: true,
        epoch: s.hydrated ? s.epoch + 1 : 0,
      };
    }),
  applyTelemetry: (e) =>
    set((s) => {
      const lastSeen = Date.parse(e.time);
      const cur = s.devices[e.device_id];
      if (cur && cur.lastSeen > lastSeen) return s;
      const dev: Device = {
        id: e.device_id,
        lat: e.latitude,
        lon: e.longitude,
        temp: e.temperature_c,
        hum: e.humidity_pct,
        lastSeen,
      };
      const devices = { ...s.devices, [dev.id]: dev };
      return cur ? { devices } : { devices, ids: Object.keys(devices).sort() };
    }),
  setConn: (conn) => set({ conn }),
  select: (selected) => set({ selected }),
}));
