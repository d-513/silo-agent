import { arc, boundsOf, circle, coordText, decodePolyline, distanceText, durationText, geometry, haversine, layersOf, viewOf, pinsOf } from "./mapData.ts";
import { PINS_MAX } from "./pinNames.ts";

const near = (a: number, b: number, eps: number) => Math.abs(a - b) <= eps;
const fail = (m: string): never => {
  throw new Error(m);
};

// Google's own example.
const line = decodePolyline("_p~iF~ps|U_ulLnnqC_mqNvxq`@");
if (line.length !== 3 || !near(line[0].lat, 38.5, 1e-9) || !near(line[0].lon, -120.2, 1e-9) || !near(line[2].lat, 43.252, 1e-9) || !near(line[2].lon, -126.453, 1e-9)) fail(`polyline ${JSON.stringify(line)}`);
if (decodePolyline("not a polyline!").length !== 0 && decodePolyline("\u0001").length !== 0) fail("a bad polyline decoded");

const warsaw = { lat: 52.2297, lon: 21.0122 };
const krakow = { lat: 50.0647, lon: 19.945 };
if (!near(haversine(warsaw, krakow), 252_000, 3000)) fail(`haversine ${haversine(warsaw, krakow)}`);

const ring = circle(warsaw, 1000);
if (ring.length !== 73 || ring.some((p) => !near(haversine(warsaw, p), 1000, 1))) fail("circle");

// Tokyo to San Francisco crosses the antimeridian as one line.
const pacific = arc({ lat: 35.68, lon: 139.69 }, { lat: 37.77, lon: -122.42 });
for (let i = 1; i < pacific.length; i++) if (Math.abs(pacific[i].lon - pacific[i - 1].lon) > 30) fail("the arc jumps at the antimeridian");
if (!near(pacific[pacific.length - 1].lon, 237.58, 0.01)) fail(`arc end ${pacific[pacific.length - 1].lon}`);

const layers = layersOf({
  layers: [
    { type: "route", mode: "bike", stops: [{ ...warsaw, label: "Warszawa" }, { ...krakow, label: "Kraków" }], path: [[52.2297, 21.0122], [51.1, 20.4], [50.0647, 19.945]], distance_m: 293000 },
    { type: "route", stops: [warsaw, krakow], confidence: "confirmed" },
    { type: "points", tone: "vermilion", items: [{ lat: 51.7592, lon: 19.456, label: "Łódź", confidence: "probable" }, { lat: 191, lon: 0 }, { lat: "51", lon: 19 }] },
    { type: "area", lat: 52.2297, lon: 21.0122, radius_m: 500, label: "Search" },
    { type: "area", polygon: [[52, 21], [52, 22], [53, 22]] },
    { type: "arcs", items: [{ from: warsaw, to: { lat: 40.71, lon: -74.0, label: "New York" } }, { from: warsaw }] },
    { type: "choropleth" },
    { type: "points", items: [] },
  ],
});
if (layers.map((l) => l.type).join() !== "route,route,points,area,area,arcs") fail(`layers ${layers.map((l) => l.type)}`);
const [r1, r2, pts, a1, a2, arcs] = layers;
if (r1.type !== "route" || r1.mode !== "cycle" || !r1.drawn || r1.line.length !== 3 || r1.distanceM !== 293000) fail("route");
if (r2.type !== "route" || r2.drawn || r2.line.length !== 2) fail("a route with no line is stop to stop");
if (pts.type !== "points" || pts.items.length !== 1 || pts.items[0].tone !== "vermilion" || pts.items[0].confidence !== "probable") fail("points");
if (a1.type !== "area" || a1.ring.length !== 73 || a2.type !== "area" || a2.ring.length !== 4) fail("areas");
if (arcs.type !== "arcs" || arcs.items.length !== 1) fail("arcs");

const g = geometry(layers);
if (g.fills.features.length !== 2 || g.lines.features.length !== 5 || g.dots.features.length !== 7) fail(`geometry ${g.fills.features.length} ${g.lines.features.length} ${g.dots.features.length}`);
// GeoJSON is lon first.
const dot = g.dots.features.find((f) => f.properties.kind === "place");
if (!dot || dot.geometry.type !== "Point" || dot.geometry.coordinates[0] !== 19.456 || dot.properties.l !== 2) fail("a place's dot");
// A route nobody drew is shown as a guess.
if (g.lines.features[1].properties.conf !== "possible" || g.lines.features[0].properties.conf !== "confirmed") fail("an undrawn route's line");

// Places are pins while they are few: the canvas keeps them only for their labels.
const worn = layersOf({ layers: [{ type: "points", icon: "camera", size: "l", items: [{ ...warsaw, mark: 12 }, { ...warsaw, icon: "plane", size: "s", mark: "ABCD" }, { ...warsaw, icon: "ufo" }] }] });
const wp = worn[0];
if (wp.type !== "points" || wp.items[0].icon !== "camera" || wp.items[0].mark !== "12" || wp.items[0].size !== "l" || wp.items[1].icon !== "plane" || wp.items[1].size !== "s" || wp.items[1].mark !== "ABC" || wp.items[2].icon !== "camera") fail("what a place wears");
if (pinsOf(worn)?.length !== 3 || pinsOf(worn)?.[2].i !== 2) fail("pins");
const pinned = geometry(worn, true).dots.features;
if (pinned.some((f) => f.properties.kind !== "pin") || !(Number(pinned[0].properties.off) > Number(pinned[1].properties.off))) fail("a pin's label stands clear of it");
const crowd = layersOf({ layers: [{ type: "points", items: Array.from({ length: PINS_MAX + 1 }, () => warsaw) }] });
if (pinsOf(crowd) !== null) fail("a crowd of places is dots, not pins");

const b = boundsOf(layers);
if (!b || b.west > -74 || b.east < 22 || b.north < 53) fail(`bounds ${JSON.stringify(b)}`);
const one = boundsOf(layersOf({ layers: [{ type: "points", items: [warsaw] }] }));
if (!one || !(one.east - one.west > 0.01)) fail("a single place has no room around it");
if (boundsOf([]) !== null) fail("empty bounds");

if (viewOf({ view: { lat: 52, lon: 21, zoom: 40 } })?.zoom !== 18 || viewOf({ view: { lat: 152, lon: 21 } }) !== null || viewOf({}) !== null) fail("view");
if (distanceText(293000) !== "293 km" || distanceText(8400) !== "8.4 km" || distanceText(2000) !== "2 km" || distanceText(350) !== "350 m") fail("distance");
if (durationText(7500) !== "2 h 5 min" || durationText(2100) !== "35 min" || durationText(7200) !== "2 h" || durationText(5) !== "1 min") fail("duration");
if (coordText(warsaw) !== "52.22970, 21.01220") fail("coords");
console.log("map data ok");
