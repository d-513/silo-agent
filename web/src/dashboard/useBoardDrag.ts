import { type PointerEvent as ReactPointerEvent, useCallback, useEffect, useRef, useState } from "react";

export type DragState = {
  id: string;
  title: string;
  x: number;
  y: number;
  offsetX: number;
  offsetY: number;
  width: number;
};

// useBoardDrag handles smooth pointer-based drag-and-drop for Dashboard
// widgets. A small movement threshold avoids accidental drags on click,
// live-reorders as the pointer crosses other [data-widget-id] cards, and
// works uniformly across mouse, trackpad, and touch.
export function useBoardDrag({
  enabled,
  onMove,
}: {
  enabled: boolean;
  onMove: (fromId: string, toId: string) => void;
}) {
  const [drag, setDrag] = useState<DragState | null>(null);
  const onMoveRef = useRef(onMove);
  onMoveRef.current = onMove;

  const pending = useRef<{
    id: string;
    title: string;
    startX: number;
    startY: number;
    offsetX: number;
    offsetY: number;
    width: number;
    active: boolean;
    lastOver: string;
  } | null>(null);

  const stop = useCallback(() => {
    pending.current = null;
    setDrag(null);
  }, []);

  useEffect(() => {
    if (!enabled) stop();
  }, [enabled, stop]);

  useEffect(() => {
    const onPointerMove = (e: PointerEvent) => {
      const p = pending.current;
      if (!p) return;
      if (!p.active) {
        if (Math.hypot(e.clientX - p.startX, e.clientY - p.startY) < 5) return;
        p.active = true;
      }
      setDrag({
        id: p.id,
        title: p.title,
        x: e.clientX,
        y: e.clientY,
        offsetX: p.offsetX,
        offsetY: p.offsetY,
        width: p.width,
      });
      const hit = document
        .elementsFromPoint(e.clientX, e.clientY)
        .find((el) => el instanceof HTMLElement && el.dataset.widgetId && el.dataset.widgetId !== p.id) as HTMLElement | undefined;
      const overId = hit?.dataset.widgetId ?? "";
      if (overId && overId !== p.lastOver) {
        p.lastOver = overId;
        onMoveRef.current(p.id, overId);
      } else if (!overId) {
        p.lastOver = "";
      }
    };

    const onPointerUp = () => {
      if (pending.current) stop();
    };

    window.addEventListener("pointermove", onPointerMove);
    window.addEventListener("pointerup", onPointerUp);
    window.addEventListener("pointercancel", onPointerUp);
    return () => {
      window.removeEventListener("pointermove", onPointerMove);
      window.removeEventListener("pointerup", onPointerUp);
      window.removeEventListener("pointercancel", onPointerUp);
    };
  }, [stop]);

  const start = useCallback(
    (id: string, title: string) => (e: ReactPointerEvent<HTMLElement>) => {
      if (!enabled || e.button !== 0) return;
      const card = e.currentTarget.closest("[data-widget-id]") as HTMLElement | null;
      const rect = card?.getBoundingClientRect();
      pending.current = {
        id,
        title,
        startX: e.clientX,
        startY: e.clientY,
        offsetX: rect ? e.clientX - rect.left : 24,
        offsetY: rect ? e.clientY - rect.top : 18,
        width: rect ? Math.min(rect.width, 320) : 240,
        active: false,
        lastOver: "",
      };
    },
    [enabled],
  );

  return { drag, start, stop };
}
