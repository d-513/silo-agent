import { closeThinking, isPartialArgs, lastRunning, runOk } from "./find.ts";
import type { Handler } from "./text.ts";
import type { Block, Ev, Filtered, NestedCall, ToolBlock } from "./types.ts";

// Handlers for tool rows and the connector calls a Python tool makes inside one.

// upsertTool is how a streaming tool event finds its row: the running call with
// the event's own name, else the latest running call `fallback` accepts, else a
// new running row. `setArgs` applies the event's body to a call that exists.
function upsertTool(out: Block[], e: Ev, key: string, fallback: (b: ToolBlock) => boolean, setArgs: (t: ToolBlock) => void) {
  const named = e.tool ? lastRunning(out, (b) => b.name === e.tool && runOk(b, e.runId)) : undefined;
  const t = named || lastRunning(out, (b) => fallback(b) && runOk(b, e.runId));
  if (!t) {
    out.push({ key, type: "tool", name: e.tool || "tool", args: e.body, running: true, runId: e.runId, startedAt: evTime(e) });
    return;
  }
  setArgs(t);
  if (e.tool) t.name = e.tool;
  if (e.runId) t.runId = e.runId;
}

export const toolArgsChunk: Handler = (out, e, key) => {
  closeThinking(out, e.at);
  upsertTool(out, e, key, () => true, (t) => {
    t.args += e.body;
  });
};

export const tool: Handler = (out, e, key) => {
  closeThinking(out, e.at);
  upsertTool(out, e, key, (b) => isPartialArgs(b.args), (t) => {
    if (e.body) t.args = e.body;
  });
};

// evTime is when an event happened: its stored time, else when it arrived.
function evTime(e: Ev): number | undefined {
  const t = e.createdAt ? Date.parse(e.createdAt) : NaN;
  return Number.isNaN(t) ? e.at : t;
}

// streamMax is how much streamed output a row keeps (its end).
const streamMax = 200_000;

export const toolChunk: Handler = (out, e) => {
  closeThinking(out, e.at);
  for (let j = out.length - 1; j >= 0; j--) {
    const b = out[j];
    if (b.type === "tool" && b.running && (!e.runId || b.runId === e.runId)) {
      b.result = (b.result || "") + e.body;
      const s = (b.stream || "") + e.body;
      b.stream = s.length > streamMax ? s.slice(-streamMax) : s;
      b.lastOutAt = evTime(e);
      break;
    }
  }
};

// toolProgress is how far a running command says it has come.
export const toolProgress: Handler = (out, e) => {
  let p: { done?: number; total?: number; label?: string };
  try {
    p = JSON.parse(e.body);
  } catch {
    return;
  }
  for (let j = out.length - 1; j >= 0; j--) {
    const b = out[j];
    if (b.type === "tool" && b.running && (!e.runId || b.runId === e.runId)) {
      b.progress = { done: p.done ?? 0, total: p.total ?? 0, label: p.label ?? "" };
      break;
    }
  }
};

export const toolResult: Handler = (out, e) => {
  closeThinking(out, e.at);
  for (let j = out.length - 1; j >= 0; j--) {
    const b = out[j];
    if (b.type === "tool" && b.running && (b.name === e.tool || !e.tool) && (!e.runId || b.runId === e.runId)) {
      b.result = e.body;
      b.running = false;
      break;
    }
  }
};

export const call: Handler = (out, e, key) => {
  closeThinking(out, e.at);
  const item: NestedCall = { key, title: e.body || e.tool || "call", name: e.tool, running: true };
  const t = lastRunning(out, (b) => runOk(b, e.runId));
  if (t) {
    t.calls = t.calls || [];
    t.calls.push(item);
  } else {
    out.push({ key, type: "tool", name: "call", args: "", running: true, runId: e.runId, calls: [item] });
  }
};

export const callResult: Handler = (out, e) => {
  closeThinking(out, e.at);
  for (let j = out.length - 1; j >= 0; j--) {
    const b = out[j];
    if (b.type !== "tool" || (e.runId && b.runId && b.runId !== e.runId)) continue;
    const cs = b.calls;
    if (!cs?.length) continue;
    for (let k = cs.length - 1; k >= 0; k--) {
      if (cs[k].running && (cs[k].name === e.tool || !e.tool)) {
        cs[k].result = e.body;
        cs[k].running = false;
        break;
      }
    }
    break;
  }
};

// filtered arrives while the call it is about is still running, just before
// its result: the output rule's verdict on that result. e.tool is the rule's
// connector.action, which is how a call made from Python is named; a chat
// tool has its own name, so there it is the running row.
export const filtered: Handler = (out, e) => {
  let f: Filtered;
  try {
    const raw = JSON.parse(e.body);
    if (raw?.verdict !== "flagged" && raw?.verdict !== "withheld" && raw?.verdict !== "unchecked") return;
    f = { verdict: raw.verdict, mode: String(raw.mode ?? ""), original: raw.original ? String(raw.original) : undefined };
  } catch {
    return;
  }
  const t = lastRunning(out, (b) => runOk(b, e.runId));
  if (!t) return;
  const cs = t.calls;
  for (let k = (cs?.length ?? 0) - 1; k >= 0; k--) {
    if (cs![k].running && cs![k].name === e.tool) {
      cs![k].filter = f;
      return;
    }
  }
  t.filter = f;
};
