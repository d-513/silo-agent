// How the sidebar lists a Workspace's Bots. Pure, so node can test it
// (botOrder_test.ts).

type Listed = { lastMessageAt: string };

/**
 * Bots by their newest message, newest first. A Bot nobody has written to
 * keeps the order it came in (newest made first), after the ones with a
 * conversation.
 */
export function byLastMessage<T extends Listed>(bots: readonly T[]): T[] {
  const at = (b: T) => Date.parse(b.lastMessageAt) || 0;
  return bots
    .map((b, i) => ({ b, i }))
    .sort((x, y) => at(y.b) - at(x.b) || x.i - y.i)
    .map((x) => x.b);
}

/**
 * The rows in the order the reader dragged them into (`order`, ids). A row it
 * does not name (a Bot or room made since) comes first, where it is seen. With
 * no order the rows stay as they came.
 */
export function arranged<T extends { id: string }>(rows: readonly T[], order: readonly string[]): T[] {
  if (!order.length) return [...rows];
  const at = new Map(order.map((id, i) => [id, i]));
  return [...rows].sort((a, b) => (at.get(a.id) ?? -1) - (at.get(b.id) ?? -1));
}

/** The list with the item at `from` moved to `to`. */
export function moved<T>(list: readonly T[], from: number, to: number): T[] {
  const out = [...list];
  out.splice(to, 0, ...out.splice(from, 1));
  return out;
}

/**
 * Where a row dragged by `dy` would land: past every row whose middle its
 * leading edge has crossed. `rows` are the rows as they stood when it was
 * picked up, top to bottom; they may differ in height.
 */
export function landing(rows: readonly { top: number; bottom: number }[], from: number, dy: number): number {
  const me = rows[from];
  let to = from;
  if (dy > 0) while (to + 1 < rows.length && me.bottom + dy > (rows[to + 1].top + rows[to + 1].bottom) / 2) to++;
  else while (to > 0 && me.top + dy < (rows[to - 1].top + rows[to - 1].bottom) / 2) to--;
  return to;
}

/** A time as a list row has room for it: 14:05 today, Mon this week, 3 Nov, or 3 Nov 2024. */
export function shortWhen(iso: string, now = new Date(), lang?: string): string {
  const ms = Date.parse(iso);
  if (!Number.isFinite(ms)) return "";
  const d = new Date(ms);
  const day = (x: Date) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime();
  const days = Math.round((day(now) - day(d)) / 86_400_000);
  if (days <= 0) return d.toLocaleTimeString(lang, { hour: "2-digit", minute: "2-digit" });
  if (days < 7) return d.toLocaleDateString(lang, { weekday: "short" });
  return d.toLocaleDateString(lang, d.getFullYear() === now.getFullYear() ? { day: "numeric", month: "short" } : { day: "numeric", month: "short", year: "numeric" });
}
