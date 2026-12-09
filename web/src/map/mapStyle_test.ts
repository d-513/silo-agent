import { readFileSync } from "node:fs";
import { mapStyle, mix, parseColor, PICK_LAYERS, type Palette } from "./mapStyle.ts";

const fail = (m: string): never => {
  throw new Error(m);
};
if (parseColor("#1a1917")?.join() !== "26,25,23" || parseColor("rgba(237, 235, 230, 0.1)")?.join() !== "237,235,230" || parseColor("#fff")?.join() !== "255,255,255" || parseColor("ink") !== null) fail("parseColor");
if (mix("#000000", "#ffffff", 0.5) !== "rgb(128, 128, 128)" || mix("ink", "#fff", 0.5) !== "ink") fail("mix");

const palette: Palette = { canvas: "#faf9f7", surface: "#ffffff", ink: "#1a1917", ink2: "#55534e", ink3: "#6b6862", cobalt: "#2b4fc7", vermilion: "#c4372b", emerald: "#0f7a55" };
const empty = { type: "FeatureCollection" as const, features: [] };
const geo = { fills: empty, lines: empty, dots: empty };

const check = (name: string, style: ReturnType<typeof mapStyle>) => {
  const ids = new Set<string>();
  for (const l of style.layers) {
    if (ids.has(l.id)) fail(`${name}: layer ${l.id} twice`);
    ids.add(l.id);
    if ("source" in l && typeof l.source === "string" && !style.sources[l.source]) fail(`${name}: layer ${l.id} draws from a source that is not there`);
    if (l.type === "symbol" && !style.glyphs) fail(`${name}: ${l.id} writes text with no glyphs to write it in`);
  }
  for (const id of PICK_LAYERS) if (!ids.has(id)) fail(`${name}: no ${id} to press`);
  if (style.layers[0].type !== "background") fail(`${name}: no ground`);
};

const withTiles = mapStyle({ palette, basemap: { enabled: true, tiles: "/maps/tiles/{z}/{x}/{y}?v=1", glyphs: "/maps/glyphs/{fontstack}/{range}", maxzoom: 14, attribution: "© OpenStreetMap" }, land: null, geo, lang: "pl", origin: "https://silo.example" });
check("tiles", withTiles);
const base = withTiles.sources.base;
if (base.type !== "vector" || base.tiles?.[0] !== "https://silo.example/maps/tiles/{z}/{x}/{y}?v=1" || withTiles.glyphs !== "https://silo.example/maps/glyphs/{fontstack}/{range}") fail("the basemap is not asked through our own origin");
if (!JSON.stringify(withTiles.layers).includes("name:pl")) fail("place names do not follow the reader's language");

const noGlyphs = mapStyle({ palette, basemap: { enabled: true, tiles: "/maps/tiles/{z}/{x}/{y}" }, land: null, geo, lang: "en", origin: "" });
check("no glyphs", noGlyphs);

const bare = mapStyle({ palette, basemap: { enabled: false }, land: { type: "FeatureCollection", features: [] }, geo, lang: "en", origin: "" });
check("no tiles", bare);
if (bare.sources.base || !bare.sources.land || !bare.layers.some((l) => l.id === "land")) fail("with no tiles the world's outline is the map");
check("nothing at all", mapStyle({ palette, basemap: null, land: null, geo, lang: "en", origin: "" }));

// The palette is the page's: no color is written here.
const src = readFileSync(new URL("./mapStyle.ts", import.meta.url), "utf8");
if (/["'`]#[0-9a-f]{3,8}["'`]/i.test(src)) fail("mapStyle.ts names a color");
console.log("map style ok");
