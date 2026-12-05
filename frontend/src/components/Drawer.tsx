import { useEffect, useRef, useState } from 'react'
import uPlot from 'uplot'
import 'uplot/dist/uPlot.min.css'
import { useStore } from '../store'
import { API_BASE, WINDOW_MS } from '../types'

type Series = [number[], number[], number[]]
interface ApiPoint {
  time: string
  temperature_c: number
  humidity_pct: number
}

const css = (n: string) => getComputedStyle(document.documentElement).getPropertyValue(n).trim()

export function Drawer({ id }: { id: string }) {
  const dev = useStore((s) => s.devices[id])
  const epoch = useStore((s) => s.epoch)
  const select = useStore((s) => s.select)
  const host = useRef<HTMLDivElement>(null)
  const plot = useRef<uPlot | null>(null)
  const data = useRef<Series>([[], [], []])
  const [state, setState] = useState<'loading' | 'error' | 'ready'>('loading')
  const closeRef = useRef<HTMLButtonElement>(null)

  useEffect(() => {
    closeRef.current?.focus()
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && select(null)
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [select])

  // Chart instance lives for the drawer's lifetime; data is swapped via setData.
  useEffect(() => {
    const el = host.current!
    const temp = css('--temp')
    const hum = css('--hum')
    const axis = css('--muted')
    const grid = css('--grid')
    const u = new uPlot(
      {
        width: el.clientWidth,
        height: Math.max(220, el.clientHeight),
        cursor: { drag: { x: false, y: false } },
        scales: { x: { time: true }, temp: {}, hum: { range: [0, 100] } },
        axes: [
          { stroke: axis, grid: { stroke: grid } },
          { scale: 'temp', stroke: temp, label: '°C', grid: { stroke: grid } },
          { scale: 'hum', side: 1, stroke: hum, label: '%', grid: { show: false } },
        ],
        series: [
          {},
          { label: 'Temp °C', scale: 'temp', stroke: temp, width: 2, value: (_u, v) => (v == null ? '—' : v.toFixed(1)) },
          { label: 'Humidity %', scale: 'hum', stroke: hum, width: 2, value: (_u, v) => (v == null ? '—' : v.toFixed(1)) },
        ],
      },
      data.current,
      el,
    )
    plot.current = u
    const ro = new ResizeObserver(() => u.setSize({ width: el.clientWidth, height: Math.max(220, el.clientHeight) }))
    ro.observe(el)
    return () => {
      ro.disconnect()
      u.destroy()
      plot.current = null
    }
  }, [])

  // Fetch the last hour once per selection, and again after a stream reconnect to close the gap.
  useEffect(() => {
    const ctl = new AbortController()
    setState((s) => (s === 'ready' ? s : 'loading'))
    fetch(`${API_BASE}/api/devices/${encodeURIComponent(id)}/telemetry?window=1h`, { signal: ctl.signal })
      .then((r) => (r.ok ? r.json() : Promise.reject(new Error(String(r.status)))))
      .then((j: { points: ApiPoint[] | null }) => {
        const pts = j.points ?? []
        data.current = [
          pts.map((p) => Date.parse(p.time) / 1000),
          pts.map((p) => p.temperature_c),
          pts.map((p) => p.humidity_pct),
        ]
        const d = useStore.getState().devices[id]
        append(data.current, d)
        plot.current?.setData(data.current)
        setState('ready')
      })
      .catch((e) => !ctl.signal.aborted && (console.error(e), setState('error')))
    return () => ctl.abort()
  }, [id, epoch])

  // Live points come from the store; no per-point requests.
  useEffect(() => {
    if (state !== 'ready' || !dev) return
    append(data.current, dev)
    plot.current?.setData(data.current)
  }, [dev, state])

  return (
    <aside className="drawer" role="dialog" aria-label={`Device ${id} details`}>
      <header>
        <div>
          <h2>{id}</h2>
          {dev && (
            <p className="muted">
              {dev.lat.toFixed(4)}, {dev.lon.toFixed(4)}
            </p>
          )}
        </div>
        <button ref={closeRef} type="button" className="close" aria-label="Close drawer" onClick={() => select(null)}>
          ×
        </button>
      </header>
      <div className="current" aria-live="polite">
        <div>
          <span className="muted">Temperature</span>
          <strong style={{ color: 'var(--temp)' }}>{dev?.temp == null ? '—' : `${dev.temp.toFixed(1)} °C`}</strong>
        </div>
        <div>
          <span className="muted">Humidity</span>
          <strong style={{ color: 'var(--hum)' }}>{dev?.hum == null ? '—' : `${dev.hum.toFixed(1)} %`}</strong>
        </div>
      </div>
      <div className="chart-wrap">
        <div ref={host} className="chart" />
        {state === 'loading' && <p className="overlay">Loading last hour…</p>}
        {state === 'error' && <p className="overlay err">Could not load history. Live values still update.</p>}
        {state === 'ready' && data.current[0].length === 0 && <p className="overlay">No readings in the last hour yet.</p>}
      </div>
    </aside>
  )
}

function append(d: Series, dev: { lastSeen: number; temp: number | null; hum: number | null } | undefined) {
  if (dev && dev.temp != null && dev.hum != null) {
    const t = dev.lastSeen / 1000
    if (d[0].length === 0 || t > d[0][d[0].length - 1]) {
      d[0].push(t)
      d[1].push(dev.temp)
      d[2].push(dev.hum)
    }
  }
  const cutoff = (Date.now() - WINDOW_MS) / 1000
  let i = 0
  while (i < d[0].length && d[0][i] < cutoff) i++
  if (i) d.forEach((a) => a.splice(0, i))
}
