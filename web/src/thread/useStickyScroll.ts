import { useEffect, useRef, useState, type WheelEvent } from "react";
import type { Block, Ev } from "../fold";

const reduceMotion = () => typeof window !== "undefined" && window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;

// A chat's opening history is over once nothing came for SETTLE_MS, and is
// taken for over SETTLE_MAX_MS after it opened (a reply streaming as the chat
// opens never rests).
const SETTLE_MS = 500;
const SETTLE_MAX_MS = 6000;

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
  const openedAt = useRef(Date.now());
  const arrived = useRef(new Map<string, boolean>());
  const [showScrollBottom, setShowScrollBottom] = useState(false);

  // settled says the history a chat opens with is all drawn: it came to rest
  // (nothing new for SETTLE_MS), or the chat has been open SETTLE_MAX_MS.
  const settled = useRef(false);
  const lastArrival = useRef(Date.now());
  if (conversation.current !== chatId) {
    openedAt.current = Date.now();
    lastArrival.current = Date.now();
    settled.current = false;
    arrived.current = new Map();
  }
  // History replays in a burst when a chat opens, a long one over seconds;
  // only items that show up after it rise in. Each key decides once.
  const rises = (key: string) => {
    let v = arrived.current.get(key);
    if (v === undefined) {
      const now = Date.now();
      // Not before anything was drawn: a slow first page is still history.
      if (!settled.current && arrived.current.size > 0 && (now - lastArrival.current > SETTLE_MS || now - openedAt.current > SETTLE_MAX_MS)) settled.current = true;
      v = settled.current;
      arrived.current.set(key, v);
    }
    return v ? "rise" : "";
  };

  const scrollToBottom = (smooth: boolean) => {
    const el = containerRef.current;
    if (!el) return;
    pinned.current = true;
    el.scrollTo({ top: el.scrollHeight, behavior: smooth && !reduceMotion() ? "smooth" : "auto" });
  };

  useEffect(() => {
    lastArrival.current = Date.now();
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

  return { containerRef, innerRef, onScroll, onWheel, showScrollBottom, scrollToBottom, rises };
}
