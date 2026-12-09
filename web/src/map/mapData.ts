// What a map widget draws, read from its data: {layers: [...], view?}. The
// control plane checks the same shapes when the Bot writes them
// (internal/app/dashboard/mapdata.go); this reader is tolerant, since a probe's
// data is not checked: what cannot be placed is left out.
import { travelMode, type TravelMode } from "./mapLinks.ts";
import { type IconName, PINS_MAX, type PinSize, iconName, pinMark, pinPx, pinSize } from "./pinNames.ts";

export type Tone = "ink" | "cobalt" | "vermilion" | "emerald" | "muted";
export const TONES: Tone[] = ["ink", "cobalt", "vermilion", "emerald", "muted"];
/** How sure the Bot is of a thing: drawn solid, dashed, or hollow and dotted. */
export type Confidence = "confirmed" | "probable" | "possible";

export type LL = { lat: number; lon: number };
export type Stop = LL & { label: string };
export type Place = Stop & { detail: string; time: string; url: string; tone: Tone; confidence: Confidence; icon: IconName | ""; mark: string; size: PinSize };

export type PointsLayer = { type: "points"; name: string; tone: Tone; items: Place[] };
export type RouteLayer = {
  type: "route";
  name: string;
  tone: Tone;
  mode: TravelMode;
  stops: Stop[];
  /** The line to draw: the path given, else straight between the stops. */
  line: LL[];
  /** drawn: the Bot gave the line; false when it is only stop to stop. */
  drawn: boolean;
  distanceM: number | null;
  durationS: number | null;
  confidence: Confidence;
};
export type AreaLayer = { type: "area"; name: string; tone: Tone; label: string; ring: LL[]; confidence: Confidence };
export type ArcsLayer = { type: "arcs"; name: string; tone: Tone; items: { from: Stop; to: Stop; label: string }[] };
export type Layer = PointsLayer | RouteLayer | AreaLayer | ArcsLayer;

type Obj = Record<string, unknown>;
const obj = (v: unknown): Obj => (v && typeof v === "object" && !Array.isArray(v) ? (v as Obj) : {});
const arr = (v: unknown): unknown[] => (Array.isArray(v) ? v : []);
const str = (v: unknown): string => (typeof v === "string" ? v : typeof v === "number" ? String(v) : "");
const numOf = (v: unknown): number | null => (typeof v === "number" && Number.isFinite(v) ? v : null);

function ll(lat: unknown, lon: unknown): LL | null {
  const a = numOf(lat);
  const o = numOf(lon);
  if (a === null || o === null || a < -90 || a > 90 || o < -180 || o > 180) return null;
  return { lat: a, lon: o };
}
const tone = (v: unknown, fallback: Tone): Tone => (TONES.includes(v as Tone) ? (v as Tone) : fallback);
const confidence = (v: unknown): Confidence => (v === "probable" || v === "possible" ? v : "confirmed");

function stop(v: unknown): Stop | null {
  const o = obj(v);
  const p = ll(o.lat, o.lon);
  return p ? { ...p, label: str(o.label).trim() } : null;
}

// [[lat, lon], ...]: latitude first, unlike GeoJSON.
function path(v: unknown): LL[] {
  return arr(v)
    .map((p) => (Array.isArray(p) && p.length === 2 ? ll(p[0], p[1]) : null))
    .filter((p): p is LL => !!p);
}

/** Google's encoded polyline. Precision 5 unless that lands off the globe, then 6. */
export function decodePolyline(s: string): LL[] {
  const read = (factor: number): LL[] | null => {
    const out: LL[] = [];
    let i = 0;
    let lat = 0;
    let lon = 0;
    const next = (): number | null => {
      let result = 0;
      let shift = 0;
      for (;;) {
        if (i >= s.length) return null;
        const b = s.charCodeAt(i++) - 63;
        if (b < 0 || b > 63) return null;
        result |= (b & 0x1f) << shift;
        shift += 5;
        if (b < 0x20) break;
        if (shift > 30) return null;
      }
      return result & 1 ? ~(result >> 1) : result >> 1;
    };
    while (i < s.length) {
      const dLat = next();
      const dLon = next();
      if (dLat === null || dLon === null) return null;
      lat += dLat;
      lon += dLon;
      const p = ll(lat / factor, lon / factor);
      if (!p) return null;
      out.push(p);
    }
    return out;
  };
  return read(1e5) ?? read(1e6) ?? [];
}

const R = 6371008.8;
const rad = (d: number) => (d * Math.PI) / 180;
const deg = (r: number) => (r * 180) / Math.PI;

export function haversine(a: LL, b: LL): number {
  const dLat = rad(b.lat - a.lat);
  const dLon = rad(b.lon - a.lon);
  const h = Math.sin(dLat / 2) ** 2 + Math.cos(rad(a.lat)) * Math.cos(rad(b.lat)) * Math.sin(dLon / 2) ** 2;
  return 2 * R * Math.asin(Math.min(1, Math.sqrt(h)));
}

export function lengthM(line: LL[]): number {
  let m = 0;
  for (let i = 1; i < line.length; i++) m += haversine(line[i - 1], line[i]);
  return m;
}

/** A circle of radiusM around a place, as a closed ring. */
export function circle(c: LL, radiusM: number, n = 72): LL[] {
  const d = radiusM / R;
  const lat1 = rad(c.lat);
  const lon1 = rad(c.lon);
  const out: LL[] = [];
  for (let i = 0; i <= n; i++) {
    const brg = (2 * Math.PI * i) / n;
    const lat2 = Math.asin(Math.sin(lat1) * Math.cos(d) + Math.cos(lat1) * Math.sin(d) * Math.cos(brg));
    const lon2 = lon1 + Math.atan2(Math.sin(brg) * Math.sin(d) * Math.cos(lat1), Math.cos(d) - Math.sin(lat1) * Math.sin(lat2));
    out.push({ lat: Math.max(-90, Math.min(90, deg(lat2))), lon: deg(lon2) });
  }
  return out;
}

/**
 * The great circle from a to b. Longitudes run on past 180 instead of
 * jumping back, so a line over the Pacific is one line.
 */
export function arc(a: LL, b: LL, n = 48): LL[] {
  const d = haversine(a, b) / R;
  if (d < 1e-9) return [a, b];
  const out: LL[] = [];
  const [la, oa, lb, ob] = [rad(a.lat), rad(a.lon), rad(b.lat), rad(b.lon)];
  let prev = a.lon;
  for (let i = 0; i <= n; i++) {
    const f = i / n;
    const A = Math.sin((1 - f) * d) / Math.sin(d);
    const B = Math.sin(f * d) / Math.sin(d);
    const x = A * Math.cos(la) * Math.cos(oa) + B * Math.cos(lb) * Math.cos(ob);
    const y = A * Math.cos(la) * Math.sin(oa) + B * Math.cos(lb) * Math.sin(ob);
    const z = A * Math.sin(la) + B * Math.sin(lb);
    let lon = deg(Math.atan2(y, x));
    while (lon - prev > 180) lon -= 360;
    while (prev - lon > 180) lon += 360;
    prev = lon;
    out.push({ lat: deg(Math.atan2(z, Math.sqrt(x * x + y * y))), lon });
  }
  return out;
}

export const LAYERS_MAX = 12;

/** The layers of a map widget's data, in the order they are drawn. */
export function layersOf(data: Record<string, unknown>): Layer[] {
  const out: Layer[] = [];
  for (const raw of arr(data.layers).slice(0, LAYERS_MAX)) {
    const l = obj(raw);
    const name = str(l.name).trim();
    const t = tone(l.tone, "ink");
    switch (l.type) {
      case "points": {
        const items = arr(l.items)
          .map((v): Place | null => {
            const o = obj(v);
            const s = stop(o);
            return s ? { ...s, detail: str(o.detail).trim(), time: str(o.time).trim(), url: str(o.url).trim(), tone: tone(o.tone, t), confidence: confidence(o.confidence), icon: iconName(o.icon) || iconName(l.icon), mark: pinMark(o.mark), size: pinSize(o.size, pinSize(l.size)) } : null;
          })
          .filter((p): p is Place => !!p);
        if (items.length) out.push({ type: "points", name, tone: t, items });
        break;
      }
      case "route": {
        const stops = arr(l.stops)
          .map(stop)
          .filter((s): s is Stop => !!s);
        let line = path(l.path);
        if (line.length < 2 && typeof l.polyline === "string") line = decodePolyline(l.polyline);
        const drawn = line.length >= 2;
        if (!drawn) line = stops;
        if (line.length < 2) break;
        const ends: Stop[] = stops.length >= 2 ? stops : [{ ...line[0], label: "" }, { ...line[line.length - 1], label: "" }];
        out.push({ type: "route", name, tone: t, mode: travelMode(str(l.mode)), stops: ends, line, drawn, distanceM: numOf(l.distance_m), durationS: numOf(l.duration_s), confidence: confidence(l.confidence) });
        break;
      }
      case "area": {
        let ring = path(l.polygon);
        const c = ll(l.lat, l.lon);
        const r = numOf(l.radius_m);
        if (ring.length < 3 && c && r !== null && r > 0) ring = circle(c, r);
        if (ring.length < 3) break;
        const [first, last] = [ring[0], ring[ring.length - 1]];
        if (first.lat !== last.lat || first.lon !== last.lon) ring = [...ring, first];
        out.push({ type: "area", name, tone: t, label: str(l.label).trim(), ring, confidence: confidence(l.confidence) });
        break;
      }
      case "arcs": {
        const items = arr(l.items)
          .map((v) => {
            const o = obj(v);
            const from = stop(o.from);
            const to = stop(o.to);
            return from && to ? { from, to, label: str(o.label).trim() } : null;
          })
          .filter((x): x is { from: Stop; to: Stop; label: string } => !!x);
        if (items.length) out.push({ type: "arcs", name, tone: t, items });
        break;
      }
    }
  }
  return out;
}

/** Where the Bot asked the map to open, when it did. */
export function viewOf(data: Record<string, unknown>): { center: LL; zoom: number } | null {
  const v = obj(data.view);
  const c = ll(v.lat, v.lon);
  const z = numOf(v.zoom);
  return c ? { center: c, zoom: z === null ? 10 : Math.max(0, Math.min(18, z)) } : null;
}

export type Bounds = { west: number; south: number; east: number; north: number };

/** The box around everything drawn, with room around a single place. */
export function boundsOf(layers: Layer[]): Bounds | null {
  const b: Bounds = { west: Infinity, south: Infinity, east: -Infinity, north: -Infinity };
  const add = (p: LL) => {
    b.west = Math.min(b.west, p.lon);
    b.east = Math.max(b.east, p.lon);
    b.south = Math.min(b.south, p.lat);
    b.north = Math.max(b.north, p.lat);
  };
  for (const l of layers) {
    if (l.type === "points") l.items.forEach(add);
    else if (l.type === "route") [...l.line, ...l.stops].forEach(add);
    else if (l.type === "area") l.ring.forEach(add);
    else l.items.forEach((a) => arc(a.from, a.to, 16).forEach(add));
  }
  if (!Number.isFinite(b.west)) return null;
  if (b.east - b.west < 0.004 && b.north - b.south < 0.004) {
    const pad = 0.01;
    return { west: b.west - pad, east: b.east + pad, south: Math.max(-85, b.south - pad), north: Math.min(85, b.north + pad) };
  }
  return { ...b, south: Math.max(-85, b.south), north: Math.min(85, b.north) };
}

type Position = [number, number];
type Props = Record<string, string | number | boolean>;
export type Feature = { type: "Feature"; properties: Props; geometry: { type: "Point"; coordinates: Position } | { type: "LineString"; coordinates: Position[] } | { type: "Polygon"; coordinates: Position[][] } };
export type Collection = { type: "FeatureCollection"; features: Feature[] };

const pos = (p: LL): Position => [p.lon, p.lat];

/**
 * The layers as GeoJSON, in three collections by how they are painted. Every
 * feature carries its layer (`l`), its tone and confidence; a dot also says
 * which item it is (`i`) and what (`kind`: place, stop, end).
 */
export function geometry(layers: Layer[], pins = false): { fills: Collection; lines: Collection; dots: Collection } {
  const fills: Feature[] = [];
  const lines: Feature[] = [];
  const dots: Feature[] = [];
  layers.forEach((l, li) => {
    const base = { l: li, tone: l.tone };
    if (l.type === "area") {
      fills.push({ type: "Feature", properties: { ...base, conf: l.confidence, label: l.label }, geometry: { type: "Polygon", coordinates: [l.ring.map(pos)] } });
      lines.push({ type: "Feature", properties: { ...base, conf: l.confidence, kind: "outline" }, geometry: { type: "LineString", coordinates: l.ring.map(pos) } });
    } else if (l.type === "route") {
      lines.push({ type: "Feature", properties: { ...base, conf: l.drawn ? l.confidence : "possible", kind: "route" }, geometry: { type: "LineString", coordinates: l.line.map(pos) } });
      l.stops.forEach((s, i) => {
        const end = i === 0 || i === l.stops.length - 1;
        dots.push({ type: "Feature", properties: { ...base, i, conf: "confirmed", kind: end ? "end" : "stop", label: s.label, off: 0.75 }, geometry: { type: "Point", coordinates: pos(s) } });
      });
    } else if (l.type === "arcs") {
      l.items.forEach((a, i) => {
        lines.push({ type: "Feature", properties: { ...base, i, conf: "confirmed", kind: "arc" }, geometry: { type: "LineString", coordinates: arc(a.from, a.to).map(pos) } });
        dots.push({ type: "Feature", properties: { ...base, i, conf: "confirmed", kind: "stop", label: a.from.label, off: 0.75 }, geometry: { type: "Point", coordinates: pos(a.from) } });
        dots.push({ type: "Feature", properties: { ...base, i, conf: "confirmed", kind: "end", label: a.to.label, off: 0.75 }, geometry: { type: "Point", coordinates: pos(a.to) } });
      });
    } else {
      l.items.forEach((p, i) => {
        // A place drawn as a pin is here only for its label, set clear of the pin.
        const off = pins ? pinPx(p.size, !!p.icon || !!p.mark) / 24 + 0.35 : 0.75;
        dots.push({ type: "Feature", properties: { l: li, i, tone: p.tone, conf: p.confidence, kind: pins ? "pin" : "place", label: p.label, off }, geometry: { type: "Point", coordinates: pos(p) } });
      });
    }
  });
  const fc = (features: Feature[]): Collection => ({ type: "FeatureCollection", features });
  return { fills: fc(fills), lines: fc(lines), dots: fc(dots) };
}

/** A place a map draws as a pin: which layer and item it is. */
export type PinAt = { l: number; i: number; place: Place };

/** The places to draw as pins, or null when there are too many for that and they are dots on the canvas. */
export function pinsOf(layers: Layer[]): PinAt[] | null {
  const out: PinAt[] = [];
  layers.forEach((l, li) => {
    if (l.type === "points") l.items.forEach((place, i) => out.push({ l: li, i, place }));
  });
  return out.length <= PINS_MAX ? out : null;
}

/** "412 km", "8.4 km", "350 m". */
export function distanceText(m: number): string {
  if (m >= 100_000) return `${Math.round(m / 1000)} km`;
  if (m >= 1000) return `${(m / 1000).toFixed(1).replace(/\.0$/, "")} km`;
  return `${Math.round(m)} m`;
}

/** "2 h 5 min", "35 min". */
export function durationText(s: number): string {
  const min = Math.max(1, Math.round(s / 60));
  const h = Math.floor(min / 60);
  return h ? (min % 60 ? `${h} h ${min % 60} min` : `${h} h`) : `${min} min`;
}

/** Coordinates as a person copies them: "52.22970, 21.01220". */
export function coordText(p: LL): string {
  return `${p.lat.toFixed(5)}, ${p.lon.toFixed(5)}`;
}
