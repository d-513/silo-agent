import { readFileSync } from "node:fs";
import { routeLinks, travelMode, VIA_MAX_MOBILE, type LinkPoint } from "./mapLinks.ts";

// The fixture the Go builder is held to (internal/maplinks): both must write
// the same addresses.
type Case = { name: string; stops: LinkPoint[]; mode: string; max_via: number; want: { google_maps?: string; apple_maps?: string; waze?: string; openstreetmap?: string; note?: string } };
const cases = JSON.parse(readFileSync(new URL("../../../internal/maplinks/testdata/links.json", import.meta.url), "utf8")) as Case[];
if (cases.length < 8) throw new Error("the fixture lost its cases");
for (const c of cases) {
  const got = routeLinks(c.stops, c.mode, c.max_via);
  const pairs: [string, string, string | undefined][] = [
    ["google", got.google, c.want.google_maps],
    ["apple", got.apple, c.want.apple_maps],
    ["waze", got.waze, c.want.waze],
    ["osm", got.osm, c.want.openstreetmap],
  ];
  for (const [app, g, w] of pairs) {
    if (g !== (w ?? "")) throw new Error(`${c.name}: ${app}\n got ${g}\nwant ${w ?? ""}`);
  }
  // The Go note names what was left out; here it is numbers the page words.
  const left = /(\d+) of (\d+) are left out/.exec(c.want.note ?? "");
  if (got.dropped !== (left ? Number(left[1]) : 0)) throw new Error(`${c.name}: dropped ${got.dropped}, note ${c.want.note}`);
  if (got.endsOnly !== (c.want.note ?? "").includes("start to the end only")) throw new Error(`${c.name}: endsOnly`);
}
if (travelMode("Bicycling") !== "cycle" || travelMode("") !== "drive" || travelMode("teleport") !== "drive") throw new Error("travelMode");
const many: LinkPoint[] = Array.from({ length: 14 }, (_, i) => ({ lat: 50 + i / 10, lon: 20 }));
if (routeLinks(many, "drive", VIA_MAX_MOBILE).dropped !== 9) throw new Error("thinning for a phone");
console.log("map links ok");
