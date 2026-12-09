// The marks a place on a map can wear. A closed set: Silo draws each one, so a
// map reads the same whoever made it. internal/app/dashboard/mapdata.go holds
// the same list (TestMapIconsMatchTheWeb).
export const ICON_NAMES = [
  "pin", "flag", "home", "building", "factory", "warehouse", "landmark", "church", "school", "hospital",
  "shop", "hotel", "tent", "plane", "ship", "anchor", "train", "car", "truck", "fuel",
  "person", "people", "camera", "eye", "target", "phone", "antenna", "wifi", "server", "satellite",
  "alert", "fire", "blast", "shield", "lock", "key", "money", "document", "mail", "globe",
  "star", "question", "check", "cross", "mountain", "tree", "water", "power", "package",
] as const;

export type IconName = (typeof ICON_NAMES)[number];

export function iconName(v: unknown): IconName | "" {
  return typeof v === "string" && (ICON_NAMES as readonly string[]).includes(v) ? (v as IconName) : "";
}

export type PinSize = "s" | "m" | "l";

export function pinSize(v: unknown, fallback: PinSize = "m"): PinSize {
  return v === "s" || v === "m" || v === "l" ? v : fallback;
}

/** A pin's width in pixels: a badge when it wears an icon or a mark, a dot when it wears neither. */
export function pinPx(size: PinSize, badge: boolean): number {
  return badge ? { s: 22, m: 28, l: 36 }[size] : { s: 10, m: 14, l: 20 }[size];
}

/** The least a pin answers a press on, however small it is drawn. */
export const PIN_HIT = 28;

/** A map draws its places as pins while there are at most this many; past it they are plain dots on the canvas. */
export const PINS_MAX = 300;

/** A mark is a letter or number on the pin instead of an icon: at most three characters. */
export function pinMark(v: unknown): string {
  const s = typeof v === "number" && Number.isFinite(v) ? String(v) : typeof v === "string" ? v.trim() : "";
  return [...s].slice(0, 3).join("");
}
