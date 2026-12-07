import { useEffect, useMemo, useRef, useState } from "react";
import Supercluster from "supercluster";
import { useStore } from "../store";
import type { ViewportBounds } from "./useViewportBounds";

interface Props {
  deviceId: string;
  t: number | null;
  h: number | null;
}
interface Agg {
  sumT: number;
  nT: number;
  sumH: number;
  nH: number;
}

export interface ClusterItem {
  key: string;
  clusterId: number;
  lng: number;
  lat: number;
  count: number;
  avgTemp: number | null;
  avgHum: number | null;
  members: string[];
}
export interface SinglePoint {
  key: string;
  id: string;
  lng: number;
  lat: number;
}

const MAX_ZOOM = 20;

/** Viewport box grown so small pans don't pop markers at the edge. */
function paddedBbox(
  b: ViewportBounds,
  zoom: number,
): [number, number, number, number] {
  const pad = zoom >= 18 ? 0.8 : zoom >= 16 ? 0.5 : 0.3;
  const w = b.east - b.west;
  const h = b.north - b.south;
  return [
    b.west - w * pad,
    Math.max(-90, b.south - h * pad),
    b.east + w * pad,
    Math.min(90, b.north + h * pad),
  ];
}

export function useMarkerClustering(
  bounds: ViewportBounds | null,
  zoom: number,
  pinnedId: string | null,
  refreshMs = 2000,
) {
  const ids = useStore((s) => s.ids);
  const [tick, setTick] = useState(0);
  const indexRef = useRef<Supercluster<Props, Agg> | null>(null);

  useEffect(() => {
    const t = window.setInterval(() => setTick((v) => v + 1), refreshMs);
    return () => window.clearInterval(t);
  }, [refreshMs]);

  // Positions/values come from the store snapshot on each tick, not per telemetry message.
  const features = useMemo(() => {
    const devices = useStore.getState().devices;
    const out: Supercluster.PointFeature<Props>[] = [];
    for (const id of ids) {
      const d = devices[id];
      if (!d || id === pinnedId) continue;
      out.push({
        type: "Feature",
        geometry: { type: "Point", coordinates: [d.lon, d.lat] },
        properties: { deviceId: id, t: d.temp, h: d.hum },
      });
    }
    return out;
    // `tick` is the intended refresh trigger.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [ids, pinnedId, tick]);

  const index = useMemo(() => {
    const sc = new Supercluster<Props, Agg>({
      radius: 60,
      maxZoom: MAX_ZOOM,
      minPoints: 2,
      map: (p) => {
        return {
          sumT: p.t ?? 0,
          nT: p.t == null ? 0 : 1,
          sumH: p.h ?? 0,
          nH: p.h == null ? 0 : 1,
        };
      },
      reduce: (acc, p) => {
        acc.sumT += p.sumT;
        acc.nT += p.nT;
        acc.sumH += p.sumH;
        acc.nH += p.nH;
      },
    });
    sc.load(features);
    indexRef.current = sc;
    return sc;
  }, [features]);

  const data = useMemo(() => {
    const clusters: ClusterItem[] = [];
    const singles: SinglePoint[] = [];
    const devices = useStore.getState().devices;
    const add = (id: string, lng: number, lat: number) =>
      singles.push({ key: id, id, lng, lat });

    if (!bounds) {
      for (const f of features)
        add(
          f.properties.deviceId,
          f.geometry.coordinates[0],
          f.geometry.coordinates[1],
        );
    } else {
      // ceil, not floor: avoids "clustered for no reason" at fractional zooms.
      for (const f of index.getClusters(
        paddedBbox(bounds, zoom),
        Math.min(Math.ceil(zoom), MAX_ZOOM + 1),
      )) {
        const [lng, lat] = f.geometry.coordinates;
        const p = f.properties as Props &
          Partial<Agg> & {
            cluster?: boolean;
            cluster_id?: number;
            point_count?: number;
          };
        if (p.cluster && p.cluster_id !== undefined) {
          // Keyed by members, not supercluster's id, which shifts whenever the index is rebuilt.
          const members = index
            .getLeaves(p.cluster_id, p.point_count ?? 40)
            .map((l) => l.properties.deviceId)
            .sort();
          clusters.push({
            members,
            key: `cluster-${members.join("|")}`,
            clusterId: p.cluster_id,
            lng,
            lat,
            count: p.point_count ?? 0,
            avgTemp: p.nT ? (p.sumT ?? 0) / p.nT : null,
            avgHum: p.nH ? (p.sumH ?? 0) / p.nH : null,
          });
        } else {
          add(p.deviceId, lng, lat);
        }
      }
    }
    const pinned = pinnedId ? devices[pinnedId] : undefined;
    if (pinned) add(pinned.id, pinned.lon, pinned.lat);
    return { clusters, singles };
  }, [index, features, bounds, zoom, pinnedId]);

  return {
    ...data,
    getExpansionZoom: (id: number) =>
      indexRef.current?.getClusterExpansionZoom(id) ?? MAX_ZOOM + 1,
  };
}
