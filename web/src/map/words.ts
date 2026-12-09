import { t } from "../i18n.ts";
import { distanceText, durationText, lengthM, type Layer, type RouteLayer } from "./mapData.ts";

/** How a route is travelled, in a word. */
export function modeWord(mode: RouteLayer["mode"]): string {
  return { drive: t("By car"), walk: t("On foot"), cycle: t("By bike"), transit: t("By transit") }[mode];
}

/** "Drive · 293 km · 3 h 10 min". A length nobody gave is measured along the line and marked so. */
export function routeMeta(l: RouteLayer): string {
  const dist = l.distanceM !== null ? distanceText(l.distanceM) : `~${distanceText(lengthM(l.line))}`;
  return [modeWord(l.mode), dist, l.durationS !== null ? durationText(l.durationS) : "", l.drawn ? "" : t("straight between the stops")].filter(Boolean).join(" · ");
}

/** What a layer is called when the Bot gave it no name. */
export function layerName(l: Layer): string {
  if (l.name) return l.name;
  if (l.type === "route") return [l.stops[0].label, l.stops[l.stops.length - 1].label].filter(Boolean).join(" → ") || t("Route");
  if (l.type === "area") return l.label || t("Area");
  return l.type === "arcs" ? t("Connections") : t("Places");
}
