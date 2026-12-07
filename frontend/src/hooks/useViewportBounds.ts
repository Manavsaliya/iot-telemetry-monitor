import type maplibregl from "maplibre-gl";
import { useEffect, useRef, useState } from "react";

export interface ViewportBounds {
  north: number;
  south: number;
  east: number;
  west: number;
}

export function useViewportBounds(map: maplibregl.Map | null) {
  const [bounds, setBounds] = useState<ViewportBounds | null>(null);
  const [zoom, setZoom] = useState(2);
  const frame = useRef<number | null>(null);
  const last = useRef(0);

  useEffect(() => {
    if (!map) return;

    const update = (force: boolean) => {
      const now = Date.now();
      if (!force && now - last.current < 250) return;
      last.current = now;
      if (frame.current) cancelAnimationFrame(frame.current);
      frame.current = requestAnimationFrame(() => {
        const b = map.getBounds();
        setBounds({
          north: b.getNorthEast().lat,
          south: b.getSouthWest().lat,
          east: b.getNorthEast().lng,
          west: b.getSouthWest().lng,
        });
        // Quarter steps so state doesn't change on every zoom frame.
        setZoom(Math.round(map.getZoom() * 4) / 4);
      });
    };

    const onMove = () => update(false);
    const onEnd = () => update(true);
    update(true);
    map.on("move", onMove);
    map.on("moveend", onEnd);
    map.on("zoomend", onEnd);
    return () => {
      map.off("move", onMove);
      map.off("moveend", onEnd);
      map.off("zoomend", onEnd);
      if (frame.current) cancelAnimationFrame(frame.current);
    };
  }, [map]);

  return { bounds, zoom };
}
