import { useEffect, useRef, useState } from 'react'
import { useStore } from '../store'
import { STALE_MS } from '../types'

const fmt = (v: number | null, unit: string) => (v == null ? '—' : `${v.toFixed(1)} ${unit}`)

function useStale(lastSeen: number) {
  const [stale, setStale] = useState(() => Date.now() - lastSeen > STALE_MS)
  useEffect(() => {
    const check = () => setStale(Date.now() - lastSeen > STALE_MS)
    check()
    const t = window.setInterval(check, 1000)
    return () => window.clearInterval(t)
  }, [lastSeen])
  return stale
}

export function DeviceBubble({ id }: { id: string }) {
  const dev = useStore((s) => s.devices[id])
  const selected = useStore((s) => s.selected === id)
  const select = useStore((s) => s.select)
  const stale = useStale(dev?.lastSeen ?? 0)
  const calloutRef = useRef<HTMLSpanElement>(null)

  // Restart the CSS flash animation on each new reading.
  useEffect(() => {
    const el = calloutRef.current
    if (!el) return
    el.classList.remove('flash')
    void el.offsetWidth
    el.classList.add('flash')
  }, [dev?.temp, dev?.hum])

  if (!dev) return null
  const label = `${id}: ${fmt(dev.temp, '°C')}, ${fmt(dev.hum, '%')}${stale ? ' (no recent data)' : ''}`
  return (
    <button
      type="button"
      className={`bubble${stale ? ' stale' : ''}${selected ? ' selected' : ''}`}
      aria-label={label}
      aria-pressed={selected}
      onClick={() => select(selected ? null : id)}
    >
      <span className="callout" ref={calloutRef}>
        {fmt(dev.temp, '°C')} · {fmt(dev.hum, '%')}
      </span>
      <span className="pin" aria-hidden="true" />
    </button>
  )
}

export function ClusterBubble(props: {
  count: number
  avgTemp: number | null
  avgHum: number | null
  members: string[]
  onClick: () => void
}) {
  const label = `Cluster of ${props.count} devices (${props.members.join(', ')}), average ${fmt(props.avgTemp, '°C')}, ${fmt(props.avgHum, '%')}. Activate to zoom in.`
  return (
    <button type="button" className="bubble cluster" aria-label={label} title={props.members.join(', ')} onClick={props.onClick}>
      <span className="callout">
        avg {fmt(props.avgTemp, '°C')} · {fmt(props.avgHum, '%')}
      </span>
      <span className="count" aria-hidden="true">{props.count}</span>
    </button>
  )
}
