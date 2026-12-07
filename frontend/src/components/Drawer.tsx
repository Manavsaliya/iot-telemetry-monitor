import { useEffect, useRef, useState } from "react";
import uPlot from "uplot";
import "uplot/dist/uPlot.min.css";
import { useStore } from "../store";
import { API_BASE, STALE_MS, WINDOW_MS } from "../types";

type Series = [number[], number[], number[]];
interface ApiPoint {
  time: string;
  temperature_c: number;
  humidity_pct: number;
}
interface Hover {
  t: number;
  temp: number;
  hum: number;
}

const css = (n: string) =>
  getComputedStyle(document.documentElement).getPropertyValue(n).trim();
const timeFmt = new Intl.DateTimeFormat(undefined, {
  hour: "2-digit",
  minute: "2-digit",
  second: "2-digit",
});
const range = (a: number[]) =>
  a.length ? ([Math.min(...a), Math.max(...a)] as const) : null;

export function Drawer({ id }: { id: string }) {
  const dev = useStore((s) => s.devices[id]);
  const epoch = useStore((s) => s.epoch);
  const select = useStore((s) => s.select);
  const host = useRef<HTMLDivElement>(null);
  const plot = useRef<uPlot | null>(null);
  const data = useRef<Series>([[], [], []]);
  const [state, setState] = useState<"loading" | "error" | "ready">("loading");
  const [hover, setHover] = useState<Hover | null>(null);
  const [, tick] = useState(0);
  const closeRef = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    closeRef.current?.focus();
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && select(null);
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [select]);

  // Chart instance lives for the drawer's lifetime; data is swapped via setData.
  useEffect(() => {
    const el = host.current!;
    const temp = css("--temp");
    const hum = css("--hum");
    const axis = css("--muted");
    const grid = css("--grid");
    const u = new uPlot(
      {
        width: el.clientWidth,
        height: el.clientHeight,
        legend: { show: false },
        padding: [12, 4, 0, 0],
        cursor: {
          drag: { x: false, y: false },
          points: { size: 9, width: 2, fill: css("--surface") },
          y: false,
        },
        scales: { x: { time: true }, temp: {}, hum: { range: [0, 100] } },
        axes: [
          {
            stroke: axis,
            font: "11px system-ui",
            ticks: { show: false },
            grid: { stroke: grid, width: 1 },
          },
          {
            scale: "temp",
            stroke: temp,
            font: "11px system-ui",
            size: 40,
            ticks: { show: false },
            grid: { stroke: grid, width: 1 },
          },
          {
            scale: "hum",
            side: 1,
            stroke: hum,
            font: "11px system-ui",
            size: 40,
            ticks: { show: false },
            grid: { show: false },
          },
        ],
        series: [
          {},
          {
            scale: "temp",
            stroke: temp,
            width: 2,
            fill: `${temp}1f`,
            points: { show: false },
          },
          { scale: "hum", stroke: hum, width: 2, points: { show: false } },
        ],
        hooks: {
          setCursor: [
            (p) => {
              const i = p.cursor.idx;
              const d = p.data;
              const temp = i == null ? null : d[1][i];
              const hum = i == null ? null : d[2][i];
              setHover(
                i == null || temp == null || hum == null
                  ? null
                  : { t: d[0][i], temp, hum },
              );
            },
          ],
        },
      },
      data.current,
      el,
    );
    plot.current = u;
    const ro = new ResizeObserver(() =>
      u.setSize({ width: el.clientWidth, height: el.clientHeight }),
    );
    ro.observe(el);
    return () => {
      ro.disconnect();
      u.destroy();
      plot.current = null;
    };
  }, []);

  // Fetch the last hour once per selection, and again after a stream reconnect to close the gap.
  useEffect(() => {
    const ctl = new AbortController();
    setState((s) => (s === "ready" ? s : "loading"));
    fetch(
      `${API_BASE}/api/devices/${encodeURIComponent(id)}/telemetry?window=1h`,
      { signal: ctl.signal },
    )
      .then((r) =>
        r.ok ? r.json() : Promise.reject(new Error(String(r.status))),
      )
      .then((j: { points: ApiPoint[] | null }) => {
        const pts = j.points ?? [];
        data.current = [
          pts.map((p) => Date.parse(p.time) / 1000),
          pts.map((p) => p.temperature_c),
          pts.map((p) => p.humidity_pct),
        ];
        const d = useStore.getState().devices[id];
        append(data.current, d);
        plot.current?.setData(data.current);
        setState("ready");
      })
      .catch(
        (e) => !ctl.signal.aborted && (console.error(e), setState("error")),
      );
    return () => ctl.abort();
  }, [id, epoch]);

  // Live points come from the store; no per-point requests.
  useEffect(() => {
    if (state !== "ready" || !dev) return;
    append(data.current, dev);
    plot.current?.setData(data.current);
    tick((v) => v + 1);
  }, [dev, state]);

  const tr = range(data.current[1]);
  const hr = range(data.current[2]);
  const stale = dev ? Date.now() - dev.lastSeen > STALE_MS : false;
  const shown =
    hover ??
    (dev?.temp != null && dev.hum != null
      ? { t: dev.lastSeen / 1000, temp: dev.temp, hum: dev.hum }
      : null);

  return (
    <aside className="drawer" role="dialog" aria-label={`Device ${id} details`}>
      <header>
        <div>
          <div className="title-row">
            <h2>{id}</h2>
            <span className={`status${stale ? " off" : ""}`}>
              {stale ? "No recent data" : "Online"}
            </span>
          </div>
          {dev && (
            <p className="muted mono">
              {dev.lat.toFixed(4)}, {dev.lon.toFixed(4)}
            </p>
          )}
        </div>
        <button
          ref={closeRef}
          type="button"
          className="close"
          aria-label="Close panel"
          onClick={() => select(null)}
        >
          <svg
            viewBox="0 0 24 24"
            width="18"
            height="18"
            fill="none"
            stroke="currentColor"
            strokeWidth="2.2"
            strokeLinecap="round"
          >
            <path d="M6 6l12 12M18 6 6 18" />
          </svg>
        </button>
      </header>

      <div className="stats" aria-live="polite">
        <div className="stat t">
          <span className="label">Temperature</span>
          <strong>
            {dev?.temp == null ? "—" : dev.temp.toFixed(1)}
            <small>°C</small>
          </strong>
          <span className="range">
            {tr ? `${tr[0].toFixed(1)} – ${tr[1].toFixed(1)} · 1h` : " "}
          </span>
        </div>
        <div className="stat h">
          <span className="label">Humidity</span>
          <strong>
            {dev?.hum == null ? "—" : dev.hum.toFixed(1)}
            <small>%</small>
          </strong>
          <span className="range">
            {hr ? `${hr[0].toFixed(1)} – ${hr[1].toFixed(1)} · 1h` : " "}
          </span>
        </div>
      </div>

      <section className="chart-card">
        <div className="chart-head">
          <h3>Last hour</h3>
          <div className="readout" aria-live="off">
            {shown ? (
              <>
                <span className="muted mono">
                  {hover ? timeFmt.format(shown.t * 1000) : "Latest"}
                </span>
                <b className="t">{shown.temp.toFixed(1)} °C</b>
                <b className="h">{shown.hum.toFixed(1)} %</b>
              </>
            ) : (
              <span className="muted">Hover the chart for values</span>
            )}
          </div>
        </div>
        <div className="chart-wrap">
          <div ref={host} className="chart" />
          {state === "loading" && <p className="overlay">Loading last hour…</p>}
          {state === "error" && (
            <p className="overlay err">
              Could not load history. Live values still update.
            </p>
          )}
          {state === "ready" && data.current[0].length === 0 && (
            <p className="overlay">No readings in the last hour yet.</p>
          )}
        </div>
      </section>
    </aside>
  );
}

function append(
  d: Series,
  dev:
    | { lastSeen: number; temp: number | null; hum: number | null }
    | undefined,
) {
  if (dev && dev.temp != null && dev.hum != null) {
    const t = dev.lastSeen / 1000;
    if (d[0].length === 0 || t > d[0][d[0].length - 1]) {
      d[0].push(t);
      d[1].push(dev.temp);
      d[2].push(dev.hum);
    }
  }
  const cutoff = (Date.now() - WINDOW_MS) / 1000;
  let i = 0;
  while (i < d[0].length && d[0][i] < cutoff) i++;
  if (i) d.forEach((a) => a.splice(0, i));
}
