import { useEffect, useRef, useState } from "react";
import { useStore } from "../store";
import { STALE_MS } from "../types";

const fmt = (v: number | null, unit: string) =>
  v == null ? "—" : `${v.toFixed(1)}${unit}`;

function useStale(lastSeen: number) {
  const [stale, setStale] = useState(() => Date.now() - lastSeen > STALE_MS);
  useEffect(() => {
    const check = () => setStale(Date.now() - lastSeen > STALE_MS);
    check();
    const t = window.setInterval(check, 1000);
    return () => window.clearInterval(t);
  }, [lastSeen]);
  return stale;
}

const Therm = () => (
  <svg
    viewBox="0 0 24 24"
    width="12"
    height="12"
    fill="none"
    stroke="currentColor"
    strokeWidth="2.4"
    strokeLinecap="round"
    strokeLinejoin="round"
    aria-hidden="true"
  >
    <path d="M14 14.8V4a2 2 0 0 0-4 0v10.8a4 4 0 1 0 4 0Z" />
  </svg>
);
const Drop = () => (
  <svg
    viewBox="0 0 24 24"
    width="12"
    height="12"
    fill="none"
    stroke="currentColor"
    strokeWidth="2.4"
    strokeLinecap="round"
    strokeLinejoin="round"
    aria-hidden="true"
  >
    <path d="M12 3s6 6.2 6 10.5a6 6 0 0 1-12 0C6 9.2 12 3 12 3Z" />
  </svg>
);

export function DeviceBubble({
  id,
  showInfo,
}: {
  id: string;
  showInfo: boolean;
}) {
  const dev = useStore((s) => s.devices[id]);
  const selected = useStore((s) => s.selected === id);
  const select = useStore((s) => s.select);
  const stale = useStale(dev?.lastSeen ?? 0);
  const chipRef = useRef<HTMLSpanElement>(null);

  // Restart the CSS flash animation on each new reading.
  useEffect(() => {
    const el = chipRef.current;
    if (!el) return;
    el.classList.remove("flash");
    void el.offsetWidth;
    el.classList.add("flash");
  }, [dev?.temp, dev?.hum]);

  if (!dev) return null;
  const open = selected || showInfo;
  const label = `${id}: ${fmt(dev.temp, "°C")}, ${fmt(dev.hum, "%")}${stale ? " (no recent data)" : ""}`;
  return (
    <button
      type="button"
      className={`bubble${stale ? " stale" : ""}${selected ? " selected" : ""}`}
      aria-label={label}
      aria-pressed={selected}
      onClick={() => select(selected ? null : id)}
    >
      {open && (
        <span className="chip" ref={chipRef}>
          <span className="chip-row">
            <i className="dot" aria-hidden="true" />
            <span className="chip-id">{id}</span>
          </span>
          <span className="chip-row">
            <span className="chip-v t">
              <Therm />
              {fmt(dev.temp, "°")}
            </span>
            <span className="chip-v h">
              <Drop />
              {fmt(dev.hum, "%")}
            </span>
          </span>
        </span>
      )}
      {open && <span className="stem" aria-hidden="true" />}
      <span className="anchor" aria-hidden="true" />
    </button>
  );
}

export function ClusterBubble(props: {
  count: number;
  avgTemp: number | null;
  avgHum: number | null;
  members: string[];
  onClick: () => void;
}) {
  const label = `Cluster of ${props.count} devices (${props.members.join(", ")}), average ${fmt(props.avgTemp, "°C")}, ${fmt(props.avgHum, "%")}. Activate to zoom in.`;
  return (
    <button
      type="button"
      className="bubble cluster"
      aria-label={label}
      title={props.members.join(", ")}
      onClick={props.onClick}
    >
      <span className="chip">
        <span className="chip-row">
          <span className="chip-id">avg of {props.count}</span>
        </span>
        <span className="chip-row">
          <span className="chip-v t">
            <Therm />
            {fmt(props.avgTemp, "°")}
          </span>
          <span className="chip-v h">
            <Drop />
            {fmt(props.avgHum, "%")}
          </span>
        </span>
      </span>
      <span className="count" aria-hidden="true">
        {props.count}
      </span>
    </button>
  );
}
