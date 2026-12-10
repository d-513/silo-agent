import { useCallback, useEffect, useRef, useState } from "react";
import { ui } from "./api";
import type { RunEvent } from "./gen/silo/v1/ui_pb";
import { isTransient } from "./errors";
import { STREAM_RETRY_MS, streamRetryMs } from "./queryPolicy";
import { chatBusy, type Ev, quotedFrom, runEnded } from "./fold";
import { quoteFromProto } from "./quote/model";

// window is the model's context size in tokens (0 when the server did not say).
export type Usage = { input: number; output: number; cacheRead: number; cacheWrite: number; window: number };

type Handlers = {
  onApproval?: () => void;
  onTitle?: (title: string) => void;
  onDone?: () => void;
  // Transient pings ("board", "subagents", "jobs") that say the chat's
  // taskboard, subagents or background jobs moved; never part of the thread.
  onPing?: (kind: string) => void;
};

const pings = new Set(["board", "subagents", "jobs"]);

const NONE: Ev[] = [];

function toEv(ev: RunEvent): Ev {
  return {
    id: ev.id,
    kind: ev.kind,
    body: ev.body,
    tool: ev.tool,
    runId: ev.runId,
    at: Date.now(),
    createdAt: ev.createdAt || undefined,
    attachments: ev.attachments.map((a) => ({ name: a.name, path: a.path, size: Number(a.size) })),
    quotes: ev.quotes.length ? ev.quotes.map(quoteFromProto) : undefined,
    quoted: ev.quoted ? { from: quotedFrom(ev.quoted.from), title: ev.quoted.title, widget: ev.quoted.widget } : undefined,
    card: ev.card,
    setupOffer: ev.setupOffer,
    spoken: ev.spoken ? { callId: ev.spoken.callId, seconds: ev.spoken.seconds, interrupted: ev.spoken.interrupted } : undefined,
  };
}

// FLUSH_MS is how long live events gather before they are drawn: a frame.
const FLUSH_MS = 16;
// REPLAY_MS is how long a replay gathers when the server never says it is
// over (synced): an older control plane, or one that is slow to answer.
const REPLAY_MS = 1500;
// CACHE_CHATS is how many conversations this tab keeps the thread of, so
// going back to one draws it at once and asks only for what came since.
const CACHE_CHATS = 24;

// A conversation as this tab last had it.
type Held = { events: Ev[]; earlier: boolean; prepended: number; usage: Usage | null };
const held = new Map<string, Held>();

function hold(key: string, h: Held) {
  held.delete(key);
  held.set(key, h);
  while (held.size > CACHE_CHATS) held.delete(held.keys().next().value!);
}

// AWAY_MS is how long the page may be hidden before the stream is opened
// again when it comes back: a phone suspends a hidden page's connections
// without closing them, and the done of a reply that ended meanwhile would
// never come.
const AWAY_MS = 5000;

// useRunStream is the one reader of a conversation's run log: it replays the
// persisted events, follows the live bus, reconnects with after_event_id (no
// duplicates), and resets on a history truncation. A conversation this tab
// had open before is drawn from what it held at once, and the stream asks
// only for what came after it. Chats and automation logs
// both render through it. A long thread replays its newest turns only:
// `earlier` says there is more and loadEarlier puts the page before in front
// (`prepended` counts those events, so the fold keeps its keys).
export function useRunStream(botId: string | undefined, chatId: string | undefined, handlers: Handlers = {}) {
  const [events, setEvents] = useState<Ev[]>([]);
  const [sending, setSending] = useState(false);
  const [usage, setUsage] = useState<Usage | null>(null);
  const [nonce, setNonce] = useState(0);
  // User messages sent from this tab glide in; history does not animate.
  const sentAt = useRef(0);
  const [fresh, setFresh] = useState<ReadonlySet<string>>(() => new Set());
  const [earlier, setEarlier] = useState(false);
  const [prepended, setPrepended] = useState(0);
  const [loadingEarlier, setLoadingEarlier] = useState(false);
  const first = useRef<string | undefined>(undefined);
  first.current = events[0]?.id;
  // gen moves whenever the thread starts over (another chat, a reset), so a
  // page of earlier events asked for before that is dropped.
  const gen = useRef(0);
  const earlierBusy = useRef(false);
  // streamed counts the events the stream pushed. It is state, set in the
  // same batch as the event, so it always commits with the events it counts.
  const [streamed, setStreamed] = useState(0);
  // loaded says the thread holds what the server has (or what this tab had):
  // until then an empty thread is not yet known to be empty.
  const [loaded, setLoaded] = useState(false);
  const on = useRef(handlers);
  on.current = handlers;

  // shownFor is the conversation `events` belong to: until the stream's
  // effect has run for another one, they are the last one's, and the thread
  // must not draw them as this one's (nor animate this one's in after them).
  const [shownFor, setShownFor] = useState("");
  const key = botId && chatId ? `${botId}/${chatId}` : "";
  // What is drawn is kept for the conversation it belongs to.
  const entry = useRef<{ key: string; held: Held } | null>(null);
  useEffect(() => {
    const e = entry.current;
    if (!e || e.key !== shownFor) return;
    e.held.events = events;
    e.held.earlier = earlier;
    e.held.prepended = prepended;
    e.held.usage = usage;
  }, [events, earlier, prepended, usage, shownFor]);

  useEffect(() => {
    if (!botId || !chatId) {
      entry.current = null;
      setShownFor("");
      setEvents([]);
      setSending(false);
      setUsage(null);
      setLoaded(false);
      return;
    }
    let dead = false;
    gen.current++;
    let ac = new AbortController();
    // kicked says the current stream was closed on purpose to open it again
    // at once (the page came back, the network did).
    let kicked = false;
    // wake cuts a back-off short.
    let wake: (() => void) | undefined;
    const had = held.get(key);
    const mine: Held = had ?? { events: [], earlier: false, prepended: 0, usage: null };
    hold(key, mine);
    entry.current = { key, held: mine };
    setShownFor(key);
    // The stream goes on from the newest event this tab holds.
    const seen = new Set<string>();
    let after = "";
    for (const e of mine.events) {
      if (!e.id) continue;
      seen.add(e.id);
      after = e.id;
    }
    setEvents(mine.events);
    setSending(chatBusy(mine.events));
    setEarlier(mine.earlier);
    setPrepended(mine.prepended);
    setUsage(mine.usage);
    setLoaded(!!had);
    // What the server replays (on opening, and after a reconnect) is held
    // until it says the replay is over (synced) and drawn in one commit:
    // drawn as it came, a long chat replayed its every streamed word down the
    // page. Live events are committed a frame's worth at a time.
    let waiting: Ev[] = [];
    let timer: ReturnType<typeof setTimeout> | undefined;
    let live = false;
    const flush = () => {
      clearTimeout(timer);
      timer = undefined;
      const add = waiting;
      waiting = [];
      if (!dead) setLoaded(true);
      if (dead || add.length === 0) return;
      setEvents((xs) => xs.concat(add));
      setStreamed((n) => n + add.length);
    };
    const push = (ev: Ev) => {
      waiting.push(ev);
      timer ??= setTimeout(flush, live ? FLUSH_MS : REPLAY_MS);
    };
    (async () => {
      // Reconnect quickly after a clean end, back off while the CP is down.
      let backoff = STREAM_RETRY_MS;
      while (!dead) {
        ac = new AbortController();
        kicked = false;
        live = false;
        try {
          for await (const ev of ui.streamRun({ botId, chatId, afterEventId: after }, { signal: ac.signal })) {
            backoff = STREAM_RETRY_MS;
            if (ev.kind === "synced") {
              live = true;
              flush();
              continue;
            }
            if (ev.id) {
              if (seen.has(ev.id)) continue;
              seen.add(ev.id);
              after = ev.id;
            }
            if (ev.kind === "earlier") {
              if (!dead) setEarlier(true);
              continue;
            }
            if (pings.has(ev.kind)) {
              on.current.onPing?.(ev.kind);
              continue;
            }
            if (ev.kind === "approval") on.current.onApproval?.();
            if (ev.kind === "chat_title" && ev.body) on.current.onTitle?.(ev.body);
            if (ev.kind === "usage" && ev.body) {
              try {
                const u = JSON.parse(ev.body) as Record<string, number>;
                if (!dead) {
                  setUsage({ input: u.input ?? 0, output: u.output ?? 0, cacheRead: u.cache_read ?? 0, cacheWrite: u.cache_write ?? 0, window: u.window ?? 0 });
                }
              } catch {
                /* ignore malformed usage */
              }
            }
            if (ev.kind === "done") on.current.onDone?.();
            if (ev.kind === "reset") {
              // History was truncated by an edit/delete elsewhere (or what
              // this tab held is gone); drop the events and replay from
              // scratch.
              held.delete(key);
              gen.current++;
              waiting = [];
              clearTimeout(timer);
              timer = undefined;
              setEvents([]);
              setSending(false);
              setEarlier(false);
              setPrepended(0);
              setNonce((n) => n + 1);
              return;
            }
            if (ev.kind === "user" && ev.id && sentAt.current && Date.now() - sentAt.current < 15000) {
              sentAt.current = 0;
              const sid = ev.id;
              setFresh((xs) => new Set(xs).add(sid));
            }
            if (!dead) push(toEv(ev));
          }
        } catch (e) {
          // A dropped stream is not a finished run: the reconnect replays what
          // was missed, done included. A chat that is gone (deleted, or no
          // longer ours) is not asked again.
          if (dead) return;
          if (kicked) continue;
          const next = streamRetryMs(e, backoff);
          if (next === false) {
            setSending(false);
            return;
          }
          backoff = next;
        }
        if (dead) return;
        await new Promise<void>((r) => {
          const t = setTimeout(r, backoff);
          wake = () => {
            clearTimeout(t);
            r();
          };
        });
        wake = undefined;
      }
    })();
    // Back from being hidden a while, or back online: open the stream again
    // from the last event, since the one held open may be dead without
    // knowing it.
    let hiddenAt = 0;
    const kick = () => {
      if (dead) return;
      kicked = true;
      ac.abort();
      wake?.();
    };
    const onVisible = () => {
      if (document.visibilityState === "hidden") {
        hiddenAt = Date.now();
        return;
      }
      if (hiddenAt && Date.now() - hiddenAt > AWAY_MS) kick();
      hiddenAt = 0;
    };
    const onShow = (e: PageTransitionEvent) => {
      if (e.persisted) kick();
    };
    document.addEventListener("visibilitychange", onVisible);
    window.addEventListener("online", kick);
    window.addEventListener("pageshow", onShow);
    return () => {
      dead = true;
      clearTimeout(timer);
      ac.abort();
      document.removeEventListener("visibilitychange", onVisible);
      window.removeEventListener("online", kick);
      window.removeEventListener("pageshow", onShow);
    };
  }, [botId, chatId, key, nonce]);

  // The run is busy as the events say, worked out after they are set (never
  // inside their updater), and only when the stream pushed one: a page of
  // earlier events must not clear a send still waiting for its first event.
  // A ref flag cannot say that: an event pushed between a commit and its
  // effect would be spent on the older events, and the done after it would
  // never be counted.
  const latest = useRef(events);
  latest.current = events;
  useEffect(() => {
    if (streamed) setSending(chatBusy(latest.current));
  }, [streamed]);

  // markSent flags the next user event as this tab's own (it glides in) and
  // shows the run as busy before the first event arrives. Told after the
  // fact which run it started, it leaves one that already ended alone: its
  // events can beat the answer that names it.
  const markSent = useCallback((runId?: string) => {
    sentAt.current = Date.now();
    if (runId && runEnded(latest.current, runId)) return;
    setSending(true);
  }, []);

  const resync = useCallback(() => {
    if (botId && chatId) held.delete(`${botId}/${chatId}`);
    gen.current++;
    setEvents([]);
    setSending(false);
    setNonce((n) => n + 1);
  }, [botId, chatId]);

  // loadEarlier puts the page before the oldest loaded event in front.
  const loadEarlier = useCallback(async () => {
    const before = first.current;
    if (!botId || !chatId || !before || earlierBusy.current) return;
    const mine = gen.current;
    earlierBusy.current = true;
    setLoadingEarlier(true);
    try {
      const page = await ui.listChatEvents({ botId, chatId, beforeEventId: before });
      // Another chat, a reset, or another page put in front meanwhile: this
      // page no longer sits before the thread.
      if (gen.current !== mine || first.current !== before) return;
      const older = page.events.map(toEv);
      setEvents((xs) => (xs[0]?.id === before ? [...older, ...xs] : xs));
      setPrepended((n) => n + older.length);
      setEarlier(page.more);
    } catch (e) {
      // The anchor went (a wipe or an edit elsewhere): start over.
      if (gen.current === mine && !isTransient(e)) resync();
    } finally {
      earlierBusy.current = false;
      setLoadingEarlier(false);
    }
  }, [botId, chatId, resync]);

  const mineNow = shownFor === key;
  return {
    events: mineNow ? events : NONE,
    sending: mineNow && sending,
    setSending,
    usage: mineNow ? usage : null,
    fresh,
    markSent,
    resync,
    earlier: mineNow && earlier,
    prepended: mineNow ? prepended : 0,
    loadEarlier,
    loadingEarlier,
    loaded: mineNow && loaded,
  };
}
