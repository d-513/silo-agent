// The links that open a place or a route in a map app. The control plane
// builds the same ones for the Bot (internal/maplinks); the fixture
// internal/maplinks/testdata/links.json holds both to the same answers, so a
// change here is a change there.

export type LinkPoint = { lat: number; lon: number; label?: string };

export type MapLinks = {
  google: string;
  apple: string;
  /** Empty where the app cannot show it: Waze off the road, OpenStreetMap for transit. */
  waze: string;
  osm: string;
  /** Stops between the ends Google's link left out, and how many it could take. */
  dropped: number;
  via: number;
  /** The other apps go from the start to the end only. */
  endsOnly: boolean;
};

export type TravelMode = "drive" | "walk" | "cycle" | "transit";

/** Google's limits on the stops between a route's ends. */
export const VIA_MAX = 9;
export const VIA_MAX_MOBILE = 3;

export function travelMode(s: string | undefined): TravelMode {
  switch ((s ?? "").trim().toLowerCase()) {
    case "walk":
    case "walking":
    case "foot":
      return "walk";
    case "cycle":
    case "cycling":
    case "bicycle":
    case "bicycling":
    case "bike":
      return "cycle";
    case "transit":
    case "public":
    case "public_transport":
      return "transit";
  }
  return "drive";
}

// A coordinate with at most six decimals (about 10 cm).
function num(v: number): string {
  const s = v.toFixed(6).replace(/0+$/, "").replace(/\.$/, "");
  return s === "-0" || s === "" ? "0" : s;
}

// Everything but unreserved characters is percent-encoded, as the Go builder does.
function esc(s: string): string {
  let out = "";
  for (const b of new TextEncoder().encode(s)) {
    const c = String.fromCharCode(b);
    out += /[A-Za-z0-9\-_.~]/.test(c) ? c : `%${b.toString(16).toUpperCase().padStart(2, "0")}`;
  }
  return out;
}

const pair = (p: LinkPoint) => `${num(p.lat)}%2C${num(p.lon)}`;

export function placeLinks(p: LinkPoint): MapLinks {
  const lat = num(p.lat);
  const lon = num(p.lon);
  const q = (p.label ?? "").trim() || `${lat},${lon}`;
  return {
    google: `https://www.google.com/maps/search/?api=1&query=${pair(p)}`,
    apple: `https://maps.apple.com/?ll=${lat},${lon}&q=${esc(q)}`,
    waze: `https://waze.com/ul?ll=${pair(p)}&navigate=yes`,
    osm: `https://www.openstreetmap.org/?mlat=${lat}&mlon=${lon}#map=16/${lat}/${lon}`,
    dropped: 0,
    via: 0,
    endsOnly: false,
  };
}

// At most max of the stops, spread evenly, the first and last among them.
function thin(via: LinkPoint[], max: number): LinkPoint[] {
  const n = via.length;
  if (n <= max) return via;
  if (max <= 0) return [];
  if (max === 1) return [via[Math.floor(n / 2)]];
  const out: LinkPoint[] = [];
  for (let i = 0; i < max; i++) out.push(via[Math.floor((i * (n - 1)) / (max - 1))]);
  return out;
}

/**
 * A route through the stops, in order. maxVia is how many stops between the
 * ends Google's link may carry: VIA_MAX, or VIA_MAX_MOBILE on a phone's
 * browser. The apps plan their own way between the stops.
 */
export function routeLinks(stops: LinkPoint[], mode: string | undefined, maxVia: number): MapLinks {
  if (stops.length === 0) return { google: "", apple: "", waze: "", osm: "", dropped: 0, via: 0, endsOnly: false };
  if (stops.length === 1) return placeLinks(stops[0]);
  const m = travelMode(mode);
  const from = stops[0];
  const to = stops[stops.length - 1];
  const via = stops.slice(1, -1);
  const kept = thin(via, maxVia);
  let google = `https://www.google.com/maps/dir/?api=1&origin=${pair(from)}&destination=${pair(to)}`;
  if (kept.length) google += `&waypoints=${kept.map(pair).join("%7C")}`;
  google += `&travelmode=${{ drive: "driving", walk: "walking", cycle: "bicycling", transit: "transit" }[m]}`;
  let apple = `https://maps.apple.com/?saddr=${num(from.lat)},${num(from.lon)}&daddr=${num(to.lat)},${num(to.lon)}`;
  const flag = { drive: "d", walk: "w", cycle: "", transit: "r" }[m];
  if (flag) apple += `&dirflg=${flag}`;
  const engine = { drive: "fossgis_osrm_car", walk: "fossgis_osrm_foot", cycle: "fossgis_osrm_bike", transit: "" }[m];
  return {
    google,
    apple,
    waze: m === "drive" ? `https://waze.com/ul?ll=${pair(to)}&navigate=yes` : "",
    osm: engine ? `https://www.openstreetmap.org/directions?engine=${engine}&route=${pair(from)}%3B${pair(to)}` : "",
    dropped: via.length - kept.length,
    via: via.length,
    endsOnly: via.length > 0,
  };
}

export type MapApp = "google" | "apple" | "waze" | "osm";
export const MAP_APPS: MapApp[] = ["google", "apple", "waze", "osm"];
/** Their own names: not translated. */
export const APP_NAMES: Record<MapApp, string> = { google: "Google Maps", apple: "Apple Maps", waze: "Waze", osm: "OpenStreetMap" };
