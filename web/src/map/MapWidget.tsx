import { Maximize2, X } from "lucide-react";
import { lazy, Suspense, useEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { t } from "../i18n.ts";
import { layersOf, viewOf, type Layer, type Tone } from "./mapData";
import type { Focus } from "./MapView";
import type { IconName } from "./pinNames";
import { layerName, routeMeta } from "./words";

// The icons come with the map's own chunk, not with every page that can show a widget.
const PinIcon = lazy(() => import("./Pin").then((m) => ({ default: m.PinIcon })));

// The renderer is a megabyte: its own chunk, fetched when a map is first seen.
const MapView = lazy(() => import("./MapView"));

const swatch: Record<Tone, string> = { ink: "bg-ink", cobalt: "bg-cobalt", vermilion: "bg-vermilion", emerald: "bg-emerald", muted: "bg-ink-3" };

// useNear says whether the element is on screen or close to it. A map is made
// only while it is: a browser keeps a handful of WebGL contexts, and a long
// thread or a full board can hold more maps than that.
function useNear<T extends HTMLElement>() {
  const ref = useRef<T>(null);
  const [near, setNear] = useState(false);
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    if (typeof IntersectionObserver === "undefined") {
      setNear(true);
      return;
    }
    const io = new IntersectionObserver((es) => setNear(es.some((e) => e.isIntersecting)), { rootMargin: "500px" });
    io.observe(el);
    return () => io.disconnect();
  }, []);
  return [ref, near] as const;
}

// How many layers the legend names before the rest fold behind "+N".
const LEGEND_SHOWN = 6;

// MapBody is the map widget's body, on the board and in a chat: the map, then
// a compact line of what is on it. `big` is a map with the page to itself (a
// kept widget opened): it fills the overlay height, and the wheel is its own.
export function MapBody({
  data,
  title,
  rows,
  big,
  onExpand,
  shareLabel,
}: {
  data: Record<string, unknown>;
  title?: string;
  rows?: number;
  big?: boolean;
  onExpand?: () => void;
  shareLabel?: string;
}) {
  const layers = useMemo(() => layersOf(data), [data]);
  const view = useMemo(() => viewOf(data), [data]);
  const [ref, near] = useNear<HTMLDivElement>();
  const [open, setOpen] = useState(false);
  const [focus, setFocus] = useState<Focus | null>(null);
  if (!layers.length) return <p className="text-meta text-ink-3">{t("Nothing to place on the map.")}</p>;
  const pickLayer = (l: number) => setFocus((f) => (f?.l === l ? { l: -1, n: f.n + 1 } : { l, n: (f?.n ?? 0) + 1 }));
  const active = focus && focus.l >= 0 ? focus.l : undefined;
  const h = big ? "min-h-0 flex-1" : rows === 2 ? "h-[420px]" : rows === 1 ? "h-[220px]" : "h-[320px]";
  return (
    <div className={big ? "flex h-full min-h-0 min-w-0 flex-col" : "min-w-0"}>
      <div ref={ref} className={`relative overflow-hidden rounded-sm bg-well ${h}`}>
        {near && !open ? (
          <Suspense fallback={null}>
            <MapView layers={layers} view={view} free={big} focus={focus} shareLabel={shareLabel} />
          </Suspense>
        ) : null}
        {big ? null : (
          <button
            type="button"
            onClick={() => (onExpand ? onExpand() : setOpen(true))}
            aria-label={t("Expand the map")}
            title={t("Expand the map")}
            className="absolute top-2 left-2 z-10 grid h-7 w-7 place-items-center rounded-control bg-surface text-ink-2 shadow-float transition-colors duration-[160ms] hover:text-ink"
          >
            <Maximize2 size={13} />
          </button>
        )}
      </div>
      <Legend layers={layers} on={active} onPick={pickLayer} all={big} />
      {open ? <Expanded layers={layers} view={view} title={title} onClose={() => setOpen(false)} /> : null}
    </div>
  );
}

// The icon every place of a layer wears, when they all wear the same one.
function sharedIcon(l: Layer): IconName | "" {
  if (l.type !== "points" || !l.items.length) return "";
  const first = l.items[0].icon;
  return first && l.items.every((p) => p.icon === first && !p.mark) ? first : "";
}

function Swatch({ l }: { l: Layer }) {
  return <span aria-hidden className={`shrink-0 ${swatch[l.tone]} ${l.type === "points" ? "h-2 w-2 rounded-full" : l.type === "area" ? "h-2 w-2 rounded-[2px] opacity-40" : "h-[3px] w-3 rounded-full"}`} />;
}

function meta(l: Layer): string {
  // A route's key says how and how far; its card says the rest.
  if (l.type === "route") return routeMeta(l).split(" · ").slice(0, 2).join(" · ");
  return l.type === "points" || l.type === "arcs" ? String(l.items.length) : "";
}

// Legend names what is drawn, as a compact wrapping strip of keys, capped in
// height so it never crowds the map. A key is a button: it brings its layer
// into view (pressing it again resets to all layers), and a route's opens its
// card, where the map apps are. One unnamed layer of places needs no key; past
// LEGEND_SHOWN the rest fold behind "+N".
function Legend({ layers, on, onPick, all, bare }: { layers: Layer[]; on?: number; onPick: (l: number) => void; all?: boolean; bare?: boolean }) {
  const [more, setMore] = useState(false);
  if (layers.length === 1 && layers[0].type !== "route" && !layers[0].name) return null;
  const shown = all || more ? layers : layers.slice(0, LEGEND_SHOWN);
  const rest = layers.length - shown.length;
  return (
    <ul className={`${bare ? "" : "mt-2 max-h-[76px] shrink-0 overflow-y-auto "}flex flex-wrap items-center gap-x-1 gap-y-0.5`}>
      {shown.map((l, i) => (
        <li key={i} className="min-w-0 max-w-[220px]">
          <button
            type="button"
            onClick={() => onPick(i)}
            aria-pressed={on === i}
            title={`${layerName(l)} — ${t("Show on the map")}`}
            className={`flex h-6 max-w-full min-w-0 items-center gap-1.5 rounded-control px-1.5 transition-colors duration-[160ms] hover:bg-well ${on === i ? "bg-well font-medium" : ""}`}
          >
            <Suspense fallback={<Swatch l={l} />}>{sharedIcon(l) ? <PinIcon name={sharedIcon(l) as IconName} tone={l.tone} size={13} /> : <Swatch l={l} />}</Suspense>
            <span className="min-w-0 truncate text-meta text-ink">{layerName(l)}</span>
            {meta(l) ? <span className="shrink-0 font-mono text-label text-ink-3">{meta(l)}</span> : null}
          </button>
        </li>
      ))}
      {rest > 0 || (more && !all && layers.length > LEGEND_SHOWN) ? (
        <li>
          <button type="button" onClick={() => setMore((m) => !m)} className="h-6 rounded-control px-1.5 font-mono text-label text-ink-3 transition-colors duration-[160ms] hover:bg-well hover:text-ink">
            {rest > 0 ? `+${rest}` : t("Less")}
          </button>
        </li>
      ) : null}
    </ul>
  );
}

// Expanded is the same map with room: over the page, closed by Escape. The
// keys sit in one scrolling row over the map, which has everything else.
function Expanded({ layers, view, title, onClose }: { layers: Layer[]; view: ReturnType<typeof viewOf>; title?: string; onClose: () => void }) {
  const [focus, setFocus] = useState<Focus | null>(null);
  const pickLayer = (l: number) => setFocus((f) => (f?.l === l ? { l: -1, n: f.n + 1 } : { l, n: (f?.n ?? 0) + 1 }));
  const active = focus && focus.l >= 0 ? focus.l : undefined;
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);
  return createPortal(
    <div role="dialog" aria-modal="true" aria-label={title || t("Map")} className="fixed inset-0 z-50 flex flex-col bg-canvas p-3">
      <div className="mb-2 flex shrink-0 items-start gap-3">
        <h2 className="max-w-[40%] shrink-0 truncate text-title leading-8 font-medium text-ink">{title || t("Map")}</h2>
        <div className="max-h-[60px] min-w-0 flex-1 overflow-y-auto py-1">
          <Legend layers={layers} all bare on={active} onPick={pickLayer} />
        </div>
        <button type="button" onClick={onClose} aria-label={t("Close")} className="grid h-8 w-8 shrink-0 place-items-center rounded-control text-ink-2 transition-colors duration-[160ms] hover:bg-well hover:text-ink">
          <X size={16} />
        </button>
      </div>
      <div className="relative min-h-0 flex-1 overflow-hidden rounded-card bg-well shadow-card">
        <Suspense fallback={null}>
          <MapView layers={layers} view={view} free focus={focus} />
        </Suspense>
      </div>
    </div>,
    document.body,
  );
}
