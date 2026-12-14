import { ArrowDownWideNarrow, GripVertical } from "lucide-react";
import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent, type PointerEvent, type ReactNode } from "react";
import { t } from "../i18n.ts";
import { Tip } from "../Tip";
import { arranged, landing, moved } from "./botOrder";
import { hit } from "./chrome";
import { setOrder, useOrder, type Kind } from "./orderStore";

// The sidebar's lists, put in the reader's own order by a grip on each row.

// A drag this near the list's edge scrolls it.
const edge = 36;

type Drag = {
  id: string;
  // The rows as they stood when one was picked up. The list keeps this order
  // until the drop, whatever message comes in meanwhile.
  ids: string[];
  rows: { top: number; bottom: number }[];
  from: number;
  to: number;
  dy: number;
};

function scroller(el: HTMLElement | null): HTMLElement | null {
  for (let p = el?.parentElement ?? null; p; p = p.parentElement) {
    if (/auto|scroll/.test(getComputedStyle(p).overflowY)) return p;
  }
  return null;
}

/** NewestFirst puts a dragged list back by its newest message; there only while it is dragged. */
export function NewestFirst({ spaceId, kind }: { spaceId: string; kind: Kind }) {
  if (!useOrder(spaceId, kind).length) return null;
  return (
    <Tip content={t("Sort by newest message")}>
      <button type="button" onClick={() => setOrder(spaceId, kind, [])} aria-label={t("Sort by newest message")} className={hit(false)}>
        <ArrowDownWideNarrow size={16} />
      </button>
    </Tip>
  );
}

/**
 * ReorderList draws the rows (given newest first) in the reader's order, each
 * with a grip in its left gutter: dragged, the row follows the pointer and the
 * others make room; focused, the arrow keys move it. Escape puts it back.
 */
export function ReorderList<T extends { id: string }>({
  spaceId,
  kind,
  rows,
  name,
  children,
}: {
  spaceId: string;
  kind: Kind;
  rows: readonly T[];
  name: (row: T) => string;
  children: (row: T) => ReactNode;
}) {
  const order = useOrder(spaceId, kind);
  const list = useRef<HTMLDivElement>(null);
  const [drag, setDrag] = useState<Drag | null>(null);
  // The same drag for handlers that run between renders.
  const live = useRef<Drag | null>(null);
  const put = (d: Drag | null) => {
    live.current = d;
    setDrag(d);
  };
  const pointer = useRef({ y: 0, startY: 0, startScroll: 0, box: null as HTMLElement | null });
  // What the next render finishes: a dropped row slides from where it was let
  // go, a row moved by key keeps the focus (moving its node loses it).
  const after = useRef<{ id: string; top?: number; focus?: boolean } | null>(null);

  const shown = arranged(rows, drag ? drag.ids : order);
  const el = (id: string) => list.current?.querySelector<HTMLElement>(`[data-row="${CSS.escape(id)}"]`) ?? null;

  function track() {
    const d = live.current;
    if (!d) return;
    const p = pointer.current;
    const raw = p.y - p.startY + ((p.box?.scrollTop ?? 0) - p.startScroll);
    const me = d.rows[d.from];
    // The row stays within its own list.
    const dy = Math.max(d.rows[0].top - me.top, Math.min(d.rows[d.rows.length - 1].bottom - me.bottom, raw));
    if (dy !== d.dy) put({ ...d, dy, to: landing(d.rows, d.from, dy) });
  }

  function finish(keep: boolean) {
    const d = live.current;
    if (!d) return;
    after.current = { id: d.id, top: el(d.id)?.getBoundingClientRect().top };
    put(null);
    if (keep && d.to !== d.from) setOrder(spaceId, kind, moved(d.ids, d.from, d.to));
  }

  const on = !!drag;
  useEffect(() => {
    if (!on) return;
    const onKey = (e: globalThis.KeyboardEvent) => {
      if (e.key !== "Escape") return;
      // Spent on the drag, not on the sheet around it.
      e.preventDefault();
      e.stopPropagation();
      finish(false);
    };
    let frame = requestAnimationFrame(function tick() {
      const p = pointer.current;
      const d = live.current;
      const r = p.box?.getBoundingClientRect();
      if (p.box && d && r) {
        const up = p.y < r.top + edge && d.to > 0;
        const down = p.y > r.bottom - edge && d.to < d.rows.length - 1;
        if (up || down) {
          p.box.scrollTop += up ? -8 : 8;
          track();
        }
      }
      frame = requestAnimationFrame(tick);
    });
    window.addEventListener("keydown", onKey, true);
    return () => {
      cancelAnimationFrame(frame);
      window.removeEventListener("keydown", onKey, true);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [on]);

  useLayoutEffect(() => {
    const a = after.current;
    if (!a || drag) return;
    after.current = null;
    const row = el(a.id);
    if (!row) return;
    if (a.focus) row.querySelector<HTMLElement>("[data-grip]")?.focus();
    if (a.top === undefined || matchMedia("(prefers-reduced-motion: reduce)").matches) return;
    const from = a.top - row.getBoundingClientRect().top;
    if (from) row.animate([{ transform: `translateY(${from}px)`, zIndex: 10 }, { transform: "none", zIndex: 10 }], { duration: 160, easing: "ease-out" });
  });

  function pick(e: PointerEvent<HTMLButtonElement>, id: string) {
    if (e.button !== 0 || !e.isPrimary || live.current) return;
    const ids = shown.map((r) => r.id);
    const rects = ids.map((x) => el(x)?.getBoundingClientRect());
    if (rects.some((r) => !r)) return;
    e.currentTarget.setPointerCapture(e.pointerId);
    const box = scroller(list.current);
    pointer.current = { y: e.clientY, startY: e.clientY, startScroll: box?.scrollTop ?? 0, box };
    const from = ids.indexOf(id);
    put({ id, ids, rows: rects.map((r) => ({ top: r!.top, bottom: r!.bottom })), from, to: from, dy: 0 });
  }

  function step(e: KeyboardEvent, id: string) {
    if (e.key !== "ArrowUp" && e.key !== "ArrowDown") return;
    e.preventDefault();
    const ids = shown.map((r) => r.id);
    const from = ids.indexOf(id);
    const to = from + (e.key === "ArrowUp" ? -1 : 1);
    if (live.current || to < 0 || to >= ids.length) return;
    after.current = { id, focus: true };
    setOrder(spaceId, kind, moved(ids, from, to));
  }

  // How far a row stands from its place while another is dragged past it.
  function shift(id: string): number {
    if (!drag) return 0;
    if (id === drag.id) return drag.dy;
    const i = drag.ids.indexOf(id);
    const { rows: rs, from, to } = drag;
    const room = rs[from].bottom - rs[from].top + (rs.length > 1 ? rs[1].top - rs[0].bottom : 0);
    if (i > from && i <= to) return -room;
    if (i >= 0 && i < from && i >= to) return room;
    return 0;
  }

  return (
    <div ref={list} className={`space-y-0.5 ${drag ? "select-none" : ""}`}>
      {shown.map((r) => {
        const mine = drag?.id === r.id;
        const y = shift(r.id);
        return (
          <div
            key={r.id}
            data-row={r.id}
            style={y ? { transform: `translateY(${y}px)` } : undefined}
            className={`group/row relative rounded-control ${
              mine ? "z-10 bg-surface shadow-float" : drag ? "transition-transform duration-[160ms] ease-quiet motion-reduce:transition-none" : ""
            }`}
          >
            {children(r)}
            {shown.length > 1 ? (
              // A finger has no hover: in the sheet the grip is always there,
              // with a gutter of its own. data-scroll-x keeps the sheet from
              // taking the drag for a swipe.
              <button
                type="button"
                data-grip
                data-scroll-x
                title={drag ? undefined : t("Drag to reorder")}
                aria-label={t("Reorder {{name}}: drag, or press the up and down arrows", { name: name(r) })}
                onPointerDown={(e) => pick(e, r.id)}
                onPointerMove={(e) => {
                  if (!live.current) return;
                  pointer.current.y = e.clientY;
                  track();
                }}
                onPointerUp={() => finish(true)}
                onPointerCancel={() => finish(false)}
                onLostPointerCapture={() => finish(false)}
                onKeyDown={(e) => step(e, r.id)}
                onContextMenu={(e) => drag && e.preventDefault()}
                className={`absolute top-0 left-0 flex h-[52px] w-3.5 touch-none items-center justify-center rounded-xs transition-opacity duration-[160ms] ease-quiet hover:text-ink focus-visible:opacity-100 pointer-coarse:opacity-100 in-data-drawer:h-14 in-data-drawer:w-7 in-data-drawer:opacity-100 ${
                  mine ? "cursor-grabbing text-ink opacity-100" : `cursor-grab text-ink-3 opacity-0 ${drag ? "" : "group-hover/row:opacity-100"}`
                }`}
              >
                <GripVertical size={13} aria-hidden className="shrink-0" />
              </button>
            ) : null}
          </div>
        );
      })}
    </div>
  );
}
