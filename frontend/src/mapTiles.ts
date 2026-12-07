import type { StyleSpecification } from "maplibre-gl";

const GOOGLE_KEY: string = import.meta.env.VITE_GOOGLE_KEY ?? "";
const google = (lyrs: string) =>
  [0, 1, 2, 3].map(
    (n) =>
      `https://mt${n}.googleapis.com/vt?lyrs=${lyrs}&x={x}&y={y}&z={z}&key=${GOOGLE_KEY}`,
  );
const carto = (v: string) =>
  ["a", "b", "c"].map(
    (s) => `https://${s}.basemaps.cartocdn.com/${v}/{z}/{x}/{y}.png`,
  );
const ESRI = [
  "https://server.arcgisonline.com/ArcGIS/rest/services/World_Imagery/MapServer/tile/{z}/{y}/{x}",
];

// Google tiles when a key is set, otherwise free CARTO/Esri equivalents.
export const BASEMAPS = {
  streets: {
    label: "Streets",
    tiles: GOOGLE_KEY ? google("m") : carto("rastertiles/voyager"),
    credit: GOOGLE_KEY ? "© Google" : "© CARTO © OpenStreetMap",
  },
  satellite: {
    label: "Satellite",
    tiles: GOOGLE_KEY ? google("s") : ESRI,
    credit: GOOGLE_KEY ? "© Google" : "© Esri",
  },
  hybrid: {
    label: "Hybrid",
    tiles: GOOGLE_KEY ? google("y") : ESRI,
    credit: GOOGLE_KEY ? "© Google" : "© Esri",
  },
} as const;

export type BasemapId = keyof typeof BASEMAPS;
const KEY = "basemap";

export function loadBasemap(): BasemapId {
  const v = localStorage.getItem(KEY);
  return v && v in BASEMAPS ? (v as BasemapId) : "streets";
}
export const saveBasemap = (id: BasemapId) => localStorage.setItem(KEY, id);

export function buildStyle(id: BasemapId): StyleSpecification {
  const b = BASEMAPS[id];
  return {
    version: 8,
    sources: {
      base: {
        type: "raster",
        tiles: [...b.tiles],
        tileSize: 256,
        maxzoom: 19,
        attribution: b.credit,
      },
    },
    layers: [{ id: "base", type: "raster", source: "base" }],
  };
}

// CARTO rejects tile requests that arrive without a Referer.
export function transformRequest(url: string, type?: string) {
  if (type === "Tile" && url.includes("cartocdn.com"))
    return { url, referrerPolicy: "strict-origin" as ReferrerPolicy };
  return { url };
}
