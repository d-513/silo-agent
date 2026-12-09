import { useEffect, useRef, useState, type TouchEvent, type WheelEvent } from "react";
import type { Block, Ev } from "../fold";

const reduceMotion = () => typeof window !== "undefined" && window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;

// useStickyScroll keeps a thread glued to its newest item while the reader is at
// the bottom, lets go the moment they scroll up, and says which items arrived
// after the chat opened (those rise in; replayed history does not).
export function useStickyScroll({
  chatId,
  events,
  sending,
  fresh,
  blocks,
}: {
  chatId?: string;
  events: Ev[];
  sending: boolean;
  fresh?: ReadonlySet<string>;
  blocks: Block[];
}) {
  const containerRef = useRef<HTMLDivElement>(null);
  const innerRef = useRef<HTMLDivElement>(null);
  const pinned = useRef(true);
  const lastTop = useRef(0);
  const conversation = useRef(chatId);
  const lastKey = useRef<string | undefined>(undefined);
  const arrived = useRef(new Map<string, boolean>());
  const [showScrollBottom, setShowScrollBottom] = useState(false);

  // The history a chat opens with is drawn in one commit (useRunStream holds
  // the replay until it is all there) and simply appears. What comes after
  // it at the end rises in; a page of earlier messages put in front does not.
  // Each key decides once.
  if (conversation.current !== chatId || blocks.length === 0) arrived.current = new Map();
  if (blocks.length > 0) {
    const opening = arrived.current.size === 0;
    let lastKnown = -1;
    blocks.forEach((b, i) => {
      if (arrived.current.has(b.key)) lastKnown = i;
    });
    blocks.forEach((b, i) => {
      if (!arrived.current.has(b.key)) arrived.current.set(b.key, !opening && i > lastKnown);
    });
  }
  const rises = (key: string) => (arrived.current.get(key) ? "rise" : "");

  const scrollToBottom = (smooth: boolean) => {
    const el = containerRef.current;
    if (!el) return;
    pinned.current = true;
    el.scrollTo({ top: el.scrollHeight, behavior: smooth && !reduceMotion() ? "smooth" : "auto" });
  };

  useEffect(() => {
    const switched = chatId !== conversation.current;
    const last = blocks[blocks.length - 1];
    const sent = last?.type === "user" && last.key !== lastKey.current && !!last.id && !!fresh?.has(last.id);
    conversation.current = chatId;
    lastKey.current = last?.key;
    if (switched) {
      scrollToBottom(false);
      return;
    }
    if (sent) {
      scrollToBottom(true);
      return;
    }
    // Follow new items only when the reader was already at the bottom. Instant:
    // a smooth scroll restarted on every token judders.
    if (pinned.current) scrollToBottom(false);
  }, [events, sending, chatId]);

  // Rows opening and folding shut change the height without a new event;
  // stay glued to the bottom through those too.
  useEffect(() => {
    const el = containerRef.current;
    const inner = innerRef.current;
    if (!el || !inner) return;
    const ro = new ResizeObserver(() => {
      if (pinned.current) el.scrollTop = el.scrollHeight;
    });
    ro.observe(inner);
    return () => ro.disconnect();
  }, []);

  const onScroll = () => {
    const el = containerRef.current;
    if (!el) return;
    const distanceToBottom = el.scrollHeight - el.scrollTop - el.clientHeight;
    // Scrolling up lets go; reaching the bottom again re-pins. Our own scrolls
    // only ever move down.
    if (distanceToBottom <= 24) pinned.current = true;
    else if (el.scrollTop < lastTop.current - 1) pinned.current = false;
    lastTop.current = el.scrollTop;
    setShowScrollBottom(distanceToBottom > 160);
  };

  const onWheel = (e: WheelEvent<HTMLDivElement>) => {
    if (e.deltaY < 0) pinned.current = false;
  };

  // A finger pulling the thread down (to read up) lets go at once, before
  // the scroll it starts is reported: a reply streaming meanwhile would
  // otherwise pull the thread back under the finger and its momentum.
  const touchY = useRef(0);
  const onTouchStart = (e: TouchEvent<HTMLDivElement>) => {
    touchY.current = e.touches[0]?.clientY ?? 0;
  };
  const onTouchMove = (e: TouchEvent<HTMLDivElement>) => {
    const y = e.touches[0]?.clientY ?? 0;
    if (y > touchY.current + 2) pinned.current = false;
    touchY.current = y;
  };

  return { containerRef, innerRef, onScroll, onWheel, onTouchStart, onTouchMove, showScrollBottom, scrollToBottom, rises };
}
