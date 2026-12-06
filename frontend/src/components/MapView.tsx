import maplibregl from "maplibre-gl";
import "maplibre-gl/dist/maplibre-gl.css";
import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { useMarkerClustering } from "../hooks/useMarkerClustering";
import { useViewportBounds } from "../hooks/useViewportBounds";
import {
  BASEMAPS,
  buildStyle,
  loadBasemap,
  saveBasemap,
  transformRequest,
  type BasemapId,
} from "../mapTiles";
import { useStore } from "../store";
import { ClusterBubble, DeviceBubble } from "./Bubble";

// The element exists before the marker does, so React fills it before it is attached to the map.
type Slot = { el: HTMLDivElement; marker: maplibregl.Marker | null };

// Below this zoom devices are bare dots; click one to see its info.
const INFO_ZOOM = 8;

export function MapView() {
  const container = useRef<HTMLDivElement>(null);
  const [map, setMap] = useState<maplibregl.Map | null>(null);
  const slots = useRef(new Map<string, Slot>());
  const fitted = useRef(false);
  const [basemap, setBasemap] = useState<BasemapId>(loadBasemap);
  const initial = useRef(basemap);

  const selected = useStore((s) => s.selected);
  const ids = useStore((s) => s.ids);
  const { bounds, zoom } = useViewportBounds(map);
  const { clusters, singles, getExpansionZoom } = useMarkerClustering(
    bounds,
    zoom,
    selected,
  );

  useEffect(() => {
    const m = new maplibregl.Map({
      container: container.current!,
      style: buildStyle(initial.current),
      transformRequest,
      center: [0, 20],
      zoom: 1.5,
      attributionControl: { compact: true },
    });
    m.addControl(
      new maplibregl.NavigationControl({ showCompass: false }),
      "bottom-left",
    );
    setMap(m);
    const markers = slots.current;
    return () => {
      markers.forEach((s) => s.marker?.remove());
      markers.clear();
      m.remove();
      setMap(null);
      fitted.current = false;
    };
  }, []);

  useEffect(() => {
    if (!map) return;
    map.setStyle(buildStyle(basemap));
    saveBasemap(basemap);
  }, [map, basemap]);

  useEffect(() => {
    if (!map || fitted.current || ids.length === 0) return;
    fitted.current = true;
    const devices = useStore.getState().devices;
    const b = new maplibregl.LngLatBounds();
    ids.forEach((id) => b.extend([devices[id].lon, devices[id].lat]));
    const reduce = window.matchMedia(
      "(prefers-reduced-motion: reduce)",
    ).matches;
    map.fitBounds(b, { padding: 100, maxZoom: 14, duration: reduce ? 0 : 600 });
  }, [map, ids]);

  const slotFor = (key: string) => {
    let slot = slots.current.get(key);
    if (!slot) {
      const el = document.createElement("div");
      el.className = "marker-root";
      slot = { el, marker: null };
      slots.current.set(key, slot);
    }
    return slot;
  };

  // Add/remove in one pass so a changing cluster layout never shows an empty marker.
  useEffect(() => {
    if (!map) return;
    const want = new Map<string, { lng: number; lat: number }>();
    clusters.forEach((c) => want.set(c.key, c));
    singles.forEach((p) => want.set(p.key, p));
    for (const [key, slot] of slots.current) {
      if (!want.has(key)) {
        slot.marker?.remove();
        slots.current.delete(key);
      }
    }
    for (const [key, pos] of want) {
      const slot = slots.current.get(key);
      if (!slot) continue;
      if (slot.marker) slot.marker.setLngLat([pos.lng, pos.lat]);
      else {
        slot.marker = new maplibregl.Marker({
          element: slot.el,
          anchor: "bottom",
        })
          .setLngLat([pos.lng, pos.lat])
          .addTo(map);
        // MapLibre labels the wrapper as a button; the real button is the child bubble.
        slot.el.removeAttribute("role");
        slot.el.removeAttribute("aria-label");
      }
    }
  }, [map, clusters, singles]);

  // Centre the selected marker in the part of the map the detail panel leaves free.
  useEffect(() => {
    if (!map || !selected) return;
    const d = useStore.getState().devices[selected];
    if (!d) return;
    const { width, height } = map.getContainer().getBoundingClientRect();
    const mobile = width < 768;
    const reduce = window.matchMedia(
      "(prefers-reduced-motion: reduce)",
    ).matches;
    const offset: [number, number] = mobile
      ? [0, -(height * 0.68) / 2]
      : [-444 / 2, 0];
    map.easeTo({ center: [d.lon, d.lat], offset, duration: reduce ? 0 : 400 });
  }, [map, selected]);

  const zoomTo = (lng: number, lat: number, z: number) => {
    const reduce = window.matchMedia(
      "(prefers-reduced-motion: reduce)",
    ).matches;
    map?.easeTo({
      center: [lng, lat],
      zoom: Math.min(z, 19),
      duration: reduce ? 0 : 400,
    });
  };

  return (
    <>
      <div ref={container} className="map" />
      <div className="basemaps" role="radiogroup" aria-label="Map type">
        {(Object.keys(BASEMAPS) as BasemapId[]).map((id) => (
          <button
            key={id}
            type="button"
            role="radio"
            aria-checked={basemap === id}
            className={basemap === id ? "on" : ""}
            onClick={() => setBasemap(id)}
          >
            {BASEMAPS[id].label}
          </button>
        ))}
      </div>
      {singles.map((p) => {
        return createPortal(
          <DeviceBubble id={p.id} showInfo={zoom >= INFO_ZOOM} />,
          slotFor(p.key).el,
          p.key,
        );
      })}
      {clusters.map((c) =>
        createPortal(
          <ClusterBubble
            count={c.count}
            avgTemp={c.avgTemp}
            avgHum={c.avgHum}
            members={c.members}
            onClick={() => zoomTo(c.lng, c.lat, getExpansionZoom(c.clusterId))}
          />,
          slotFor(c.key).el,
          c.key,
        ),
      )}
    </>
  );
}
