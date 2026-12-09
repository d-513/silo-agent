import { closeThinking } from "./find.ts";
import { reportAgents, type Block, type Ev } from "./types.ts";

// Handlers for what is said: the user's turn, the model's thinking and reply,
// quotes a chat opened from and subagent reports. Each folds one event into `out`.
export type Handler = (out: Block[], e: Ev, key: string) => void;

export const user: Handler = (out, e, key) => {
  out.push({ key, type: "user", id: e.id, runId: e.runId, text: e.body, attachments: e.attachments, quotes: e.quotes, createdAt: e.createdAt, from: e.tool || undefined, author: e.author || undefined, spoken: e.spoken ? true : undefined });
};

// callStart and callEnd are where a voice call began and ended.
export const callStart: Handler = (out, e, key) => {
  out.push({ key, type: "call", edge: "start", seconds: 0, createdAt: e.createdAt });
};

export const callEnd: Handler = (out, e, key) => {
  // A call nobody said anything in is one line, not two.
  const last = out[out.length - 1];
  if (last?.type === "call" && last.edge === "start") out.pop();
  out.push({ key, type: "call", edge: "end", seconds: e.spoken?.seconds ?? 0, createdAt: e.createdAt });
};

export const subagentReport: Handler = (out, e, key) => {
  out.push({ key, type: "report", text: e.body, agents: reportAgents(e.tool), runId: e.runId, createdAt: e.createdAt });
};

export const feedQuote: Handler = (out, e, key) => {
  // A question the Bot asked from elsewhere is drawn as its card, live.
  if (e.card) {
    out.push({ key, type: "card", card: e.card, asked: true, createdAt: e.createdAt });
    return;
  }
  out.push({ key, type: "quote", text: e.body, source: e.tool, quoted: e.quoted, createdAt: e.createdAt });
};

// card is an ask the Bot showed in this chat.
export const card: Handler = (out, e, key) => {
  if (e.card) out.push({ key, type: "card", card: e.card, createdAt: e.createdAt });
};

// offer is a setup the Bot offered in this chat; offerState is the owner
// answering it.
// Offers of one run join the group before them, past the offer_setup rows
// that made them.
export const offer: Handler = (out, e, key) => {
  const o = e.setupOffer;
  if (!o) return;
  for (let i = out.length - 1; i >= 0; i--) {
    const b = out[i];
    if (b.type === "offers" && b.runId === e.runId) {
      b.offers = [...b.offers, o];
      return;
    }
    if (!(b.type === "tool" && b.name === "offer_setup")) break;
  }
  out.push({ key, type: "offers", runId: e.runId, offers: [o] });
};

export const offerState: Handler = (out, e) => {
  const o = e.setupOffer;
  if (!o) return;
  for (const b of out) if (b.type === "offers") b.offers = b.offers.map((x) => (x.id === o.id ? o : x));
};

// cardState is a card in the chat changing (answered, put away): every block
// that shows it takes the new state.
export const cardState: Handler = (out, e) => {
  const c = e.card;
  if (!c) return;
  for (const b of out) if (b.type === "card" && b.card.id === c.id) b.card = c;
};

export const thinkingChunk: Handler = (out, e, key) => {
  const last = out[out.length - 1];
  if (last?.type === "thinking") {
    last.text += e.body;
    last.streaming = true;
  } else {
    out.push({ key, type: "thinking", text: e.body, streaming: true, startAt: e.at, pending: true });
  }
};

// The turn's whole reasoning, once it is over. It settles the blocks that
// turn's chunks made: one block takes the full text; several (reasoning broken
// up by the reply) already hold its parts, so none takes all of it. A turn
// with no chunks is a block of its own, never an earlier turn's.
export const thinking: Handler = (out, e, key) => {
  const mine = out.filter((b) => b.type === "thinking" && b.pending);
  if (mine.length === 0) {
    out.push({ key, type: "thinking", text: e.body, streaming: false });
    return;
  }
  for (const t of mine) {
    if (t.type !== "thinking") continue;
    if (mine.length === 1) t.text = e.body || t.text;
    if (t.streaming && t.startAt && e.at) t.ms = e.at - t.startAt;
    t.streaming = false;
    delete t.pending;
  }
};

// A streamed piece of the reply: it extends the open assistant block, noting
// where each delta began.
export const chunk: Handler = (out, e, key) => {
  closeThinking(out, e.at);
  const last = out[out.length - 1];
  if (last?.type === "assistant" && last.streaming) {
    (last.bounds ??= [0]).push(last.text.length);
    last.text += e.body;
    if (e.runId) last.runId = e.runId;
  } else if (last?.type === "assistant" && (!e.runId || !last.runId || last.runId === e.runId)) {
    const sep = last.text && e.body && !/\s$/.test(last.text) && !/^\s/.test(e.body) ? "\n\n" : "";
    (last.bounds ??= [0]).push(last.text.length + sep.length);
    last.text += sep + e.body;
    last.streaming = true;
    if (e.runId) last.runId = e.runId;
  } else {
    out.push({ key, type: "assistant", text: e.body, streaming: true, bounds: [0], runId: e.runId });
  }
};

// The finished reply (or a delivered section): it settles a streaming block,
// merges consecutive sections of the same run so a single reply never splits
// in two, or starts a new block when it has text.
export const assistant: Handler = (out, e, key) => {
  closeThinking(out, e.at);
  const last = out[out.length - 1];
  if (last?.type === "assistant" && last.streaming) {
    last.text = e.body || last.text;
    last.streaming = false;
    last.bounds = undefined;
    if (e.runId) last.runId = e.runId;
    return;
  }
  // A section_live arrives after the tool-call event that interrupted its turn;
  // settle that turn's streaming reply in place rather than duplicating it
  // after the tool row.
  if (e.kind === "section_live") {
    for (let j = out.length - 1; j >= 0; j--) {
      const b = out[j];
      if (b.type === "user") break;
      if (b.type === "assistant" && b.streaming && (!e.runId || !b.runId || b.runId === e.runId)) {
        b.text = e.body || b.text;
        b.streaming = false;
        b.bounds = undefined;
        if (e.runId) b.runId = e.runId;
        return;
      }
    }
  }
  if (!e.body.trim()) return;
  if (last?.type === "assistant" && (!e.runId || !last.runId || last.runId === e.runId)) {
    last.text = last.text ? `${last.text}\n\n${e.body}` : e.body;
    if (e.runId) last.runId = e.runId;
    return;
  }
  out.push({ key, type: "assistant", text: e.body, runId: e.runId });
};
