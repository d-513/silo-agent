import { AttributionControl, Map as MlMap, Marker, NavigationControl, setWorkerUrl } from "maplibre-gl";
import "maplibre-gl/dist/maplibre-gl.css";
import workerUrl from "maplibre-gl/dist/maplibre-gl-worker.mjs?url";
import landUrl from "world-atlas/land-110m.json?url";
import { X } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { safeUrl } from "../dashboard/widgets";
import { CopyButton } from "../Feedback";
import { locale, t } from "../i18n.ts";
import { useTheme } from "../theme";
import { AppLinks, onPhone } from "./AppLinks";
import "./map.css";
import { boundsOf, coordText, geometry, type Layer, type LL, type PinAt, pinsOf } from "./mapData";
import { Pin } from "./Pin";
import { placeLinks, routeLinks, VIA_MAX, VIA_MAX_MOBILE } from "./mapLinks";
import { mapStyle, PICK_LAYERS, type Basemap, type Palette } from "./mapStyle";
import { routeMeta } from "./words";

// The library finds its worker beside its own file, which a bundle no longer is.
setWorkerUrl(workerUrl);

// What the control plane serves as the basemap; asked once a visit per scope.
// With no answer (the demo, a control plane from before maps) there are no tiles.
const basemapCache = new Map<string, Promise<Basemap>>();
function basemap(shareLabel?: string): Promise<Basemap> {
  const key = shareLabel || "";
  let p = basemapCache.get(key);
  if (!p) {
    const url = key ? `/maps/source.json?share=${encodeURIComponent(key)}` : "/maps/source.json";
    p = fetch(url, { credentials: "same-origin" })
      .then((r) => (r.ok ? (r.json() as Promise<Basemap>) : { enabled: false }))
      .catch(() => ({ enabled: false }));
    basemapCache.set(key, p);
  }
  return p;
}

// The world's land (Natural Earth, 1:110m), the map when there are no tiles.
let landOnce: Promise<unknown> | undefined;
function land(): Promise<unknown> {
  landOnce ??= Promise.all([fetch(landUrl).then((r) => r.json()), import("topojson-client")])
    .then(([topo, { feature }]) => feature(topo, topo.objects.land))
    .catch(() => null);
  return landOnce;
}

// The page's palette as colors the renderer reads: a canvas turns whatever
// tokens.css says (rgb with a slash, a named color) into #rrggbb or rgba().
function readPalette(): Palette {
  const css = getComputedStyle(document.documentElement);
  const ctx = document.createElement("canvas").getContext("2d");
  const get = (name: string) => {
    const raw = css.getPropertyValue(`--color-${name}`).trim();
    if (!ctx || !raw) return raw;
    ctx.fillStyle = raw;
    return String(ctx.fillStyle);
  };
  return { canvas: get("canvas"), surface: get("surface"), ink: get("ink"), ink2: get("ink-2"), ink3: get("ink-3"), cobalt: get("cobalt"), vermilion: get("vermilion"), emerald: get("emerald") };
}

// What the reader pressed: a place, a stop of a route, or a route's line.
type Pick = { l: number; i: number; kind: string };

/** A layer the legend asked to see; n makes a second press of the same key a new ask. */
export type Focus = { l: number; n: number };

// MapView is the map itself: the basemap in the page's palette and the Bot's
// layers over it. It is its own chunk, loaded when a map first comes into
// view. In a page that scrolls, the wheel is the page's until the map is
// pressed, and again once the pointer leaves it; a finger pans the page, two
// the map. `free` is a map with the screen to itself: the wheel and one
// finger are the map's from the start. Nothing ever asks for Ctrl.
export default function MapView({ layers, view, free, focus, shareLabel }: { layers: Layer[]; view: { center: LL; zoom: number } | null; free?: boolean; focus?: Focus | null; shareLabel?: string }) {
  const el = useRef<HTMLDivElement>(null);
  const map = useRef<MlMap | null>(null);
  const cleanup = useRef<(() => void) | null>(null);
  const theme = useTheme();
  const [base, setBase] = useState<Basemap | undefined>();
  const [world, setWorld] = useState<unknown>(null);
  const [pick, setPick] = useState<Pick | null>(null);
  // Places are pins, elements over the map, while there are few enough.
  const pins = useMemo(() => pinsOf(layers), [layers]);
  const geo = useMemo(() => geometry(layers, !!pins), [layers, pins]);
  const [made, setMade] = useState<MlMap | null>(null);
  const [held, setHeld] = useState<{ at: PinAt; el: HTMLElement }[]>([]);

  useEffect(() => {
    let live = true;
    void basemap(shareLabel).then(async (b) => {
      const w = b.enabled ? null : await land();
      if (!live) return;
      setWorld(w);
      setBase(b);
    });
    return () => {
      live = false;
    };
  }, [shareLabel]);

  useEffect(() => {
    if (!base || !el.current) return;
    const style = mapStyle({ palette: readPalette(), basemap: base, land: world, geo, lang: locale().slice(0, 2), origin: location.origin });
    if (map.current) {
      map.current.setStyle(style);
      return;
    }
    const b = boundsOf(layers);
    // Only touch-only screens (phones/tablets without hover) use cooperativeGestures for two-finger pan.
    // Desktop and hybrid devices never trigger MapLibre's Ctrl+scroll gate.
    const touchOnly = typeof matchMedia !== "undefined" && matchMedia("(pointer: coarse) and (hover: none)").matches;
    const m = new MlMap({
      container: el.current,
      style,
      attributionControl: false,
      cooperativeGestures: !free && touchOnly,
      dragRotate: false,
      pitchWithRotate: false,
      touchPitch: false,
      maxZoom: 18,
      ...(view ? { center: [view.center.lon, view.center.lat] as [number, number], zoom: view.zoom } : b ? { bounds: [b.west, b.south, b.east, b.north] as [number, number, number, number], fitBoundsOptions: { padding: 36, maxZoom: 15 } } : { center: [0, 20] as [number, number], zoom: 1 }),
    });
    m.touchZoomRotate.disableRotation();
    const ac = new AbortController();
    if (!free && !touchOnly) {
      // The wheel scrolls the page until the reader has pressed the map.
      m.scrollZoom.disable();
      const box = m.getContainer();
      box.addEventListener("pointerdown", () => m.scrollZoom.enable(), { signal: ac.signal });
      box.addEventListener("pointerleave", () => m.scrollZoom.disable(), { signal: ac.signal });
    }
    m.on("error", (e) => console.warn("map:", e.error?.message ?? e));
    m.addControl(new AttributionControl({ compact: true }), "bottom-right");
    m.addControl(new NavigationControl({ showCompass: false }), "top-right");
    const hit = (p: { x: number; y: number }) => {
      const on = PICK_LAYERS.filter((id) => m.getLayer(id));
      return m.queryRenderedFeatures([[p.x - 9, p.y - 9], [p.x + 9, p.y + 9]], { layers: on });
    };
    m.on("click", (e) => {
      // A pin answers its own press.
      if (e.originalEvent.target instanceof Element && e.originalEvent.target.closest(".silo-pin")) return;
      const fs = hit(e.point);
      // A dot before the line under it.
      const f = fs.find((x) => x.layer.id === "data-dots") ?? fs.find((x) => x.properties.kind === "route");
      setPick(f ? { l: Number(f.properties.l), i: Number(f.properties.i ?? 0), kind: String(f.properties.kind) } : null);
    });
    m.on("mousemove", (e) => {
      m.getCanvas().style.cursor = hit(e.point).some((x) => x.layer.id === "data-dots" || x.properties.kind === "route") ? "pointer" : "";
    });
    map.current = m;
    setMade(m);
    // The card it sits in can change size (the board's columns, the split).
    const ro = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(() => m.resize());
    ro?.observe(el.current);
    cleanup.current = () => {
      ac.abort();
      ro?.disconnect();
    };
    return undefined;
    // Layers and the view are read when the map is made; geo carries later data.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [base, world, geo, theme]);

  useEffect(
    () => () => {
      cleanup.current?.();
      cleanup.current = null;
      map.current?.remove();
      map.current = null;
    },
    [],
  );

  // A key of the legend was pressed: its layer comes into view, a route with its card.
  // Pressing the active key again (l < 0) resets the view to all layers.
  useEffect(() => {
    if (!made || !focus) return;
    if (focus.l < 0) {
      if (view) made.flyTo({ center: [view.center.lon, view.center.lat], zoom: view.zoom, duration: 500 });
      else {
        const all = boundsOf(layers);
        if (all) made.fitBounds([all.west, all.south, all.east, all.north], { padding: 36, maxZoom: 15, duration: 500 });
      }
      setPick(null);
      return;
    }
    const l = layers[focus.l];
    if (!l) return;
    const b = boundsOf([l]);
    if (b) made.fitBounds([b.west, b.south, b.east, b.north], { padding: 48, maxZoom: 14, duration: 500 });
    setPick(l.type === "route" ? { l: focus.l, i: 0, kind: "route" } : null);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [focus, made]);

  // Each pin is an element the map keeps in place; what is in it is drawn below.
  useEffect(() => {
    if (!made || !pins) return;
    const markers = pins.map((at) => {
      const el = document.createElement("div");
      // Bigger pins sit over smaller ones, so a key place is not buried.
      el.style.zIndex = at.place.size === "l" ? "3" : at.place.size === "m" ? "2" : "1";
      return { at, el, marker: new Marker({ element: el, anchor: "center" }).setLngLat([at.place.lon, at.place.lat]).addTo(made) };
    });
    setHeld(markers.map(({ at, el }) => ({ at, el })));
    return () => {
      markers.forEach((x) => x.marker.remove());
      setHeld([]);
    };
  }, [made, pins]);

  return (
    <div className="silo-map absolute inset-0">
      {/* MapLibre makes its container position: relative, so it is sized, not inset. */}
      <div ref={el} className="h-full w-full" />
      {held.map(({ at, el }) =>
        createPortal(
          <Pin
            icon={at.place.icon}
            mark={at.place.mark}
            size={at.place.size}
            tone={at.place.tone}
            confidence={at.place.confidence}
            label={at.place.label}
            on={pick?.kind === "place" && pick.l === at.l && pick.i === at.i}
            onPick={() => setPick({ l: at.l, i: at.i, kind: "place" })}
          />,
          el,
          `${at.l}:${at.i}`,
        ),
      )}
      {pick ? <Picked layers={layers} pick={pick} onClose={() => setPick(null)} /> : null}
    </div>
  );
}

// Picked is the card for what was pressed: what it is, where, and the apps
// that open it.
function Picked({ layers, pick, onClose }: { layers: Layer[]; pick: Pick; onClose: () => void }) {
  const l = layers[pick.l];
  if (!l) return null;
  let title = "";
  let lines: string[] = [];
  let url = "";
  let at: LL | null = null;
  let links = null;
  if (l.type === "points") {
    const p = l.items[pick.i];
    if (!p) return null;
    title = p.label || l.name || t("Place");
    lines = [p.detail, p.time, p.confidence === "probable" ? t("Probable") : p.confidence === "possible" ? t("Possible") : ""].filter(Boolean);
    url = safeUrl(p.url);
    at = p;
    links = placeLinks(p);
  } else if (l.type === "route" && pick.kind === "route") {
    title = l.name || [l.stops[0].label, l.stops[l.stops.length - 1].label].filter(Boolean).join(" → ") || t("Route");
    lines = [routeMeta(l)];
    links = routeLinks(l.stops, l.mode, onPhone() ? VIA_MAX_MOBILE : VIA_MAX);
  } else if (l.type === "route") {
    const s = l.stops[pick.i];
    if (!s) return null;
    title = s.label || (pick.i === 0 ? t("First stop") : pick.i === l.stops.length - 1 ? t("Last stop") : t("Stop {{n}}", { n: pick.i }));
    at = s;
    links = placeLinks(s);
  } else if (l.type === "arcs") {
    const a = l.items[pick.i];
    if (!a) return null;
    const s = pick.kind === "end" ? a.to : a.from;
    title = s.label || t("Place");
    lines = [a.label, [a.from.label, a.to.label].filter(Boolean).join(" → ")].filter(Boolean);
    at = s;
    links = placeLinks(s);
  } else {
    return null;
  }
  return (
    <div className="absolute bottom-2 left-2 z-10 max-h-[55%] max-w-[min(320px,calc(100%-16px))] overflow-y-auto rounded-control bg-surface px-3 py-2.5 shadow-float">
      <div className="flex items-start gap-2">
        <p className="min-w-0 flex-1 text-small leading-[18px] font-medium break-words text-ink">{title}</p>
        <button type="button" onClick={onClose} aria-label={t("Close")} className="-mt-0.5 -mr-1 grid h-6 w-6 shrink-0 place-items-center rounded-sm text-ink-3 transition-colors duration-[160ms] hover:bg-well hover:text-ink">
          <X size={13} />
        </button>
      </div>
      {lines.map((x, i) => (
        <p key={i} className="mt-0.5 text-meta leading-[18px] break-words text-ink-2">
          {x}
        </p>
      ))}
      {url ? (
        <a href={url} target="_blank" rel="noopener noreferrer" className="mt-0.5 block truncate text-meta leading-[18px] text-cobalt hover:underline">
          {url.replace(/^https?:\/\//, "")}
        </a>
      ) : null}
      {at ? (
        <p className="mt-1 flex items-center gap-1 font-mono text-label leading-4 text-ink-3">
          {coordText(at)}
          <CopyButton text={coordText(at)} title={t("Copy coordinates")} size={11} />
        </p>
      ) : null}
      {links ? (
        <div className="mt-1.5">
          <AppLinks links={links} />
        </div>
      ) : null}
    </div>
  );
}
