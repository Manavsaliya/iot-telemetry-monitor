export interface Device {
  id: string;
  lat: number;
  lon: number;
  temp: number | null;
  hum: number | null;
  /** ms since epoch of the latest reading */
  lastSeen: number;
}

export interface ApiDevice {
  device_id: string;
  latitude: number;
  longitude: number;
  last_seen: string;
  temperature_c: number | null;
  humidity_pct: number | null;
}

export interface TelemetryEvent {
  device_id: string;
  time: string;
  temperature_c: number;
  humidity_pct: number;
  latitude: number;
  longitude: number;
}

export type ConnState = "connecting" | "open" | "reconnecting";

export const API_BASE: string = import.meta.env.VITE_API_BASE ?? "";
export const STALE_MS = 15_000;
export const WINDOW_MS = 60 * 60 * 1000;
