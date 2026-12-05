import maplibregl from 'maplibre-gl'
import 'maplibre-gl/dist/maplibre-gl.css'
import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { useMarkerClustering } from '../hooks/useMarkerClustering'
import { useViewportBounds } from '../hooks/useViewportBounds'
import { useStore } from '../store'
import { ClusterBubble, DeviceBubble } from './Bubble'

const STYLE: maplibregl.StyleSpecification = {
  version: 8,
  sources: {
    osm: {
      type: 'raster',
      tiles: ['https://tile.openstreetmap.org/{z}/{x}/{y}.png'],
      tileSize: 256,
      maxzoom: 19,
      attribution: '© <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a> contributors',
    },
  },
  layers: [{ id: 'osm', type: 'raster', source: 'osm' }],
}

type Slot = { el: HTMLDivElement; marker: maplibregl.Marker }

export function MapView() {
  const container = useRef<HTMLDivElement>(null)
  const [map, setMap] = useState<maplibregl.Map | null>(null)
  const slots = useRef(new Map<string, Slot>())
  const [, bump] = useState(0)
  const fitted = useRef(false)

  const selected = useStore((s) => s.selected)
  const ids = useStore((s) => s.ids)
  const { bounds, zoom } = useViewportBounds(map)
  const { clusters, singles, getExpansionZoom, getMembers } = useMarkerClustering(bounds, zoom, selected)

  useEffect(() => {
    const m = new maplibregl.Map({ container: container.current!, style: STYLE, center: [0, 20], zoom: 1.5, attributionControl: { compact: true } })
    m.addControl(new maplibregl.NavigationControl({ showCompass: false }), 'top-right')
    setMap(m)
    const markers = slots.current
    return () => {
      markers.forEach((s) => s.marker.remove())
      markers.clear()
      m.remove()
      setMap(null)
      fitted.current = false
    }
  }, [])

  useEffect(() => {
    if (!map || fitted.current || ids.length === 0) return
    fitted.current = true
    const devices = useStore.getState().devices
    const b = new maplibregl.LngLatBounds()
    ids.forEach((id) => b.extend([devices[id].lon, devices[id].lat]))
    const reduce = window.matchMedia('(prefers-reduced-motion: reduce)').matches
    map.fitBounds(b, { padding: 100, maxZoom: 14, duration: reduce ? 0 : 600 })
  }, [map, ids])

  // Markers are keyed and reused; only add/remove is diffed, positions move in place.
  useEffect(() => {
    if (!map) return
    const want = new Map<string, { lng: number; lat: number }>()
    clusters.forEach((c) => want.set(c.key, c))
    singles.forEach((p) => want.set(p.key, p))
    let changed = false
    for (const [key, slot] of slots.current) {
      if (!want.has(key)) {
        slot.marker.remove()
        slots.current.delete(key)
        changed = true
      }
    }
    for (const [key, pos] of want) {
      const slot = slots.current.get(key)
      if (slot) {
        slot.marker.setLngLat([pos.lng, pos.lat])
      } else {
        const el = document.createElement('div')
        el.className = 'marker-root'
        const marker = new maplibregl.Marker({ element: el, anchor: 'bottom' }).setLngLat([pos.lng, pos.lat]).addTo(map)
        slots.current.set(key, { el, marker })
        changed = true
      }
    }
    if (changed) bump((v) => v + 1)
  }, [map, clusters, singles])

  const zoomTo = (lng: number, lat: number, z: number) => {
    const reduce = window.matchMedia('(prefers-reduced-motion: reduce)').matches
    map?.easeTo({ center: [lng, lat], zoom: Math.min(z, 19), duration: reduce ? 0 : 400 })
  }

  return (
    <>
      <div ref={container} className="map" />
      {singles.map((p) => {
        const slot = slots.current.get(p.key)
        return slot && createPortal(<DeviceBubble id={p.id} />, slot.el, p.key)
      })}
      {clusters.map((c) => {
        const slot = slots.current.get(c.key)
        return (
          slot &&
          createPortal(
            <ClusterBubble
              count={c.count}
              avgTemp={c.avgTemp}
              avgHum={c.avgHum}
              members={getMembers(c.clusterId)}
              onClick={() => zoomTo(c.lng, c.lat, getExpansionZoom(c.clusterId))}
            />,
            slot.el,
            c.key,
          )
        )
      })}
    </>
  )
}
