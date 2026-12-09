// The map's style, made from the page's own palette so a map reads as Silo in
// both themes: paper land, a faint cool water, roads as shades of ink, labels
// in ink-2 and ink-3. Nothing here names a color: the palette comes from
// tokens.css through MapView.
import type { ExpressionSpecification, LayerSpecification, StyleSpecification } from "maplibre-gl";
import type { Collection } from "./mapData.ts";

export type Palette = {
  canvas: string;
  surface: string;
  ink: string;
  ink2: string;
  ink3: string;
  cobalt: string;
  vermilion: string;
  emerald: string;
};

/** What the control plane says about the basemap (/maps/source.json). */
export type Basemap = { enabled: boolean; tiles?: string; glyphs?: string; minzoom?: number; maxzoom?: number; attribution?: string; problem?: string };

type RGB = [number, number, number];

/** Reads "#rrggbb", "#rgb" and "rgb(…)"/"rgba(…)" as the browser normalizes a color. */
export function parseColor(s: string): RGB | null {
  const v = s.trim();
  let m = /^#([0-9a-f]{6})$/i.exec(v);
  if (m) return [0, 2, 4].map((i) => parseInt(m![1].slice(i, i + 2), 16)) as RGB;
  m = /^#([0-9a-f]{3})$/i.exec(v);
  if (m) return [0, 1, 2].map((i) => parseInt(m![1][i] + m![1][i], 16)) as RGB;
  m = /^rgba?\(\s*([\d.]+)[\s,]+([\d.]+)[\s,]+([\d.]+)/i.exec(v);
  if (m) return [Number(m[1]), Number(m[2]), Number(m[3])];
  return null;
}

/** t of the way from a to b, opaque: overlapping roads must not darken each other. */
export function mix(a: string, b: string, t: number): string {
  const x = parseColor(a);
  const y = parseColor(b);
  if (!x || !y) return a;
  const c = x.map((v, i) => Math.round(v + (y[i] - v) * t));
  return `rgb(${c[0]}, ${c[1]}, ${c[2]})`;
}

const BASE = "base";
const FONT = ["Noto Sans Regular"];
const FONT_ITALIC = ["Noto Sans Italic"];

const zoomed = (stops: [number, number][]): ExpressionSpecification => ["interpolate", ["exponential", 1.4], ["zoom"], ...stops.flat()] as ExpressionSpecification;

// The basemap's own layers, in the OpenMapTiles schema.
function tileLayers(p: Palette, lang: string, labels: boolean): LayerSpecification[] {
  const water = mix(p.canvas, p.cobalt, 0.11);
  const green = mix(p.canvas, p.emerald, 0.07);
  const built = mix(p.canvas, p.ink, 0.05);
  const minor = mix(p.canvas, p.ink, 0.11);
  const major = mix(p.canvas, p.ink, 0.2);
  const motorway = mix(p.canvas, p.ink, 0.3);
  const border = mix(p.canvas, p.ink, 0.42);
  const road = (id: string, classes: string[], minzoom: number, color: string, width: [number, number][]): LayerSpecification => ({
    id,
    type: "line",
    source: BASE,
    "source-layer": "transportation",
    minzoom,
    filter: ["all", ["match", ["get", "class"], classes, true, false], ["!=", ["get", "brunnel"], "tunnel"]],
    layout: { "line-cap": "round", "line-join": "round" },
    paint: { "line-color": color, "line-width": zoomed(width) },
  });
  const name: ExpressionSpecification = ["coalesce", ["get", `name:${lang}`], ["get", "name:latin"], ["get", "name"]];
  const layers: LayerSpecification[] = [
    { id: "landcover", type: "fill", source: BASE, "source-layer": "landcover", filter: ["match", ["get", "class"], ["wood", "grass"], true, false], paint: { "fill-color": green, "fill-opacity": 0.7 } },
    { id: "park", type: "fill", source: BASE, "source-layer": "park", paint: { "fill-color": green } },
    { id: "landuse", type: "fill", source: BASE, "source-layer": "landuse", minzoom: 9, filter: ["match", ["get", "class"], ["residential", "industrial", "commercial"], true, false], paint: { "fill-color": built } },
    { id: "water", type: "fill", source: BASE, "source-layer": "water", paint: { "fill-color": water } },
    { id: "waterway", type: "line", source: BASE, "source-layer": "waterway", minzoom: 8, paint: { "line-color": water, "line-width": zoomed([[8, 0.5], [18, 4]]) } },
    { id: "building", type: "fill", source: BASE, "source-layer": "building", minzoom: 14, paint: { "fill-color": mix(p.canvas, p.ink, 0.08), "fill-opacity": zoomed([[14, 0], [15.5, 1]]) } },
    { id: "aeroway", type: "line", source: BASE, "source-layer": "aeroway", minzoom: 11, paint: { "line-color": minor, "line-width": zoomed([[11, 1], [18, 20]]) } },
    road("road-path", ["path", "track"], 14, minor, [[14, 0.5], [18, 2]]),
    road("road-minor", ["minor", "service"], 12, minor, [[12, 0.4], [18, 9]]),
    road("road-mid", ["secondary", "tertiary"], 9, major, [[9, 0.4], [18, 13]]),
    road("road-major", ["primary", "trunk"], 6, major, [[6, 0.5], [18, 16]]),
    road("road-motorway", ["motorway"], 4, motorway, [[4, 0.5], [18, 18]]),
    { id: "rail", type: "line", source: BASE, "source-layer": "transportation", minzoom: 9, filter: ["==", ["get", "class"], "rail"], paint: { "line-color": major, "line-width": zoomed([[9, 0.5], [18, 2.5]]), "line-dasharray": [3, 2] } },
    { id: "border-region", type: "line", source: BASE, "source-layer": "boundary", minzoom: 4, filter: ["all", ["==", ["get", "admin_level"], 4], ["!=", ["get", "maritime"], 1]], paint: { "line-color": border, "line-width": 0.6, "line-dasharray": [2, 2], "line-opacity": 0.6 } },
    { id: "border-country", type: "line", source: BASE, "source-layer": "boundary", filter: ["all", ["<=", ["get", "admin_level"], 2], ["!=", ["get", "maritime"], 1]], paint: { "line-color": border, "line-width": zoomed([[1, 0.5], [10, 1.6]]) } },
  ];
  if (!labels) return layers;
  const halo = { "text-halo-color": p.canvas, "text-halo-width": 1.3 };
  layers.push(
    { id: "water-name", type: "symbol", source: BASE, "source-layer": "water_name", filter: ["==", ["geometry-type"], "Point"], layout: { "text-field": name, "text-font": FONT_ITALIC, "text-size": 11.5, "text-max-width": 6 }, paint: { "text-color": mix(p.ink3, p.cobalt, 0.35), ...halo } },
    { id: "road-name", type: "symbol", source: BASE, "source-layer": "transportation_name", minzoom: 14, layout: { "symbol-placement": "line", "text-field": name, "text-font": FONT, "text-size": 10.5 }, paint: { "text-color": p.ink3, ...halo } },
    { id: "place-small", type: "symbol", source: BASE, "source-layer": "place", minzoom: 10, filter: ["match", ["get", "class"], ["village", "suburb", "neighbourhood", "hamlet", "quarter"], true, false], layout: { "text-field": name, "text-font": FONT, "text-size": 11, "text-max-width": 7 }, paint: { "text-color": p.ink3, ...halo } },
    { id: "place-town", type: "symbol", source: BASE, "source-layer": "place", minzoom: 6, filter: ["==", ["get", "class"], "town"], layout: { "text-field": name, "text-font": FONT, "text-size": zoomed([[6, 10.5], [12, 13]]), "text-max-width": 7 }, paint: { "text-color": p.ink2, ...halo } },
    { id: "place-city", type: "symbol", source: BASE, "source-layer": "place", minzoom: 3, filter: ["==", ["get", "class"], "city"], layout: { "text-field": name, "text-font": FONT, "text-size": zoomed([[3, 10.5], [10, 15]]), "text-max-width": 7, "symbol-sort-key": ["coalesce", ["get", "rank"], 99] }, paint: { "text-color": p.ink2, ...halo } },
    { id: "place-country", type: "symbol", source: BASE, "source-layer": "place", maxzoom: 7, filter: ["==", ["get", "class"], "country"], layout: { "text-field": name, "text-font": FONT, "text-size": zoomed([[1, 10], [6, 14]]), "text-transform": "uppercase", "text-letter-spacing": 0.08, "text-max-width": 6, "symbol-sort-key": ["coalesce", ["get", "rank"], 99] }, paint: { "text-color": p.ink3, ...halo } },
  );
  return layers;
}

const DASH: Record<string, number[] | null> = { confirmed: null, probable: [2.2, 1.6], possible: [0.4, 1.8] };

// What the Bot drew, over the basemap.
function dataLayers(p: Palette, labels: boolean): LayerSpecification[] {
  const toneColor: ExpressionSpecification = ["match", ["get", "tone"], "cobalt", p.cobalt, "vermilion", p.vermilion, "emerald", p.emerald, "muted", p.ink3, p.ink];
  const width: ExpressionSpecification = ["match", ["get", "kind"], "route", 3.5, 1.6];
  const out: LayerSpecification[] = [
    { id: "data-fill", type: "fill", source: "fills", paint: { "fill-color": toneColor, "fill-opacity": ["match", ["get", "conf"], "possible", 0.05, "probable", 0.08, 0.12] } },
    // A route sits on a paper edge so it reads over the roads beneath it.
    { id: "data-line-edge", type: "line", source: "lines", filter: ["==", ["get", "kind"], "route"], layout: { "line-cap": "round", "line-join": "round" }, paint: { "line-color": p.canvas, "line-width": 6.5, "line-opacity": 0.9 } },
  ];
  for (const [conf, dash] of Object.entries(DASH)) {
    out.push({
      id: `data-line-${conf}`,
      type: "line",
      source: "lines",
      filter: ["==", ["get", "conf"], conf],
      layout: { "line-cap": "round", "line-join": "round" },
      paint: { "line-color": toneColor, "line-width": width, ...(dash ? { "line-dasharray": dash } : {}) },
    });
  }
  out.push({
    id: "data-dots",
    type: "circle",
    source: "dots",
    // A place drawn as a pin is an element over the map, not a dot on it.
    filter: ["!=", ["get", "kind"], "pin"],
    paint: {
      "circle-radius": ["match", ["get", "kind"], "stop", 4.5, 6.5],
      "circle-color": ["match", ["get", "conf"], "possible", p.canvas, toneColor],
      "circle-opacity": ["match", ["get", "conf"], "probable", 0.5, 1],
      "circle-stroke-color": ["match", ["get", "conf"], "confirmed", p.canvas, toneColor],
      "circle-stroke-width": 1.75,
    },
  });
  if (labels) {
    out.push({
      id: "data-labels",
      type: "symbol",
      source: "dots",
      filter: ["!=", ["get", "label"], ""],
      layout: { "text-field": ["get", "label"], "text-font": FONT, "text-size": 12, "text-variable-anchor": ["top", "bottom", "left", "right"], "text-radial-offset": ["get", "off"], "text-justify": "auto", "text-max-width": 9, "text-optional": true },
      paint: { "text-color": p.ink, "text-halo-color": p.canvas, "text-halo-width": 1.6 },
    });
  }
  return out;
}

/** The layers a press can land on. */
export const PICK_LAYERS = ["data-dots", "data-line-confirmed", "data-line-probable", "data-line-possible"];

export type StyleInput = {
  palette: Palette;
  /** null or disabled: no tiles, the world's outline alone. */
  basemap: Basemap | null;
  /** The world's land, drawn when there are no tiles. */
  land: unknown;
  geo: { fills: Collection; lines: Collection; dots: Collection };
  /** The reader's language, for place names. */
  lang: string;
  /** Where the page is served from: tile addresses must be absolute. */
  origin: string;
};

export function mapStyle({ palette: p, basemap, land, geo, lang, origin }: StyleInput): StyleSpecification {
  const tiles = basemap?.enabled && basemap.tiles ? basemap : null;
  const labels = !!tiles?.glyphs;
  const sea = mix(p.canvas, p.cobalt, 0.11);
  const style: StyleSpecification = {
    version: 8,
    sources: {
      fills: { type: "geojson", data: geo.fills as never },
      lines: { type: "geojson", data: geo.lines as never },
      dots: { type: "geojson", data: geo.dots as never },
    },
    layers: [],
  };
  if (tiles) {
    if (labels) style.glyphs = origin + tiles.glyphs;
    style.sources[BASE] = { type: "vector", tiles: [origin + tiles.tiles], minzoom: tiles.minzoom ?? 0, maxzoom: tiles.maxzoom ?? 14, attribution: tiles.attribution ?? "" };
    style.layers.push({ id: "ground", type: "background", paint: { "background-color": p.canvas } }, ...tileLayers(p, lang, labels));
  } else {
    style.layers.push({ id: "ground", type: "background", paint: { "background-color": sea } });
    if (land) {
      style.sources.land = { type: "geojson", data: land as never };
      style.layers.push({ id: "land", type: "fill", source: "land", paint: { "fill-color": p.canvas } }, { id: "coast", type: "line", source: "land", paint: { "line-color": mix(p.canvas, p.ink, 0.3), "line-width": 0.7 } });
    }
  }
  style.layers.push(...dataLayers(p, labels));
  return style;
}
