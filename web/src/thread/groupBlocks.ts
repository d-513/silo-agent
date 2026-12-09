import type { Block, NestedCall, ToolBlock } from "../fold/types.ts";
import { t } from "../i18n.ts";
import { lastLine } from "./liveRow.ts";
import { asDesktopAction, asStr, parseToolArgs, toolAction, toolMeta } from "./toolInfo.ts";

const cleanPath = (p: string) => p.replace(/^\/+/, "").replace(/^(workspace\/)+/, "").replace(/\/+$/, "");

function isBotScratchPath(path: string): boolean {
  const p = cleanPath(path);
  return p === "bot" || p.startsWith("bot/");
}

// cardFor matches renderBlock's check: an artifact tool call that already has
// a card in the thread renders nothing of its own.
export function cardFor(blocks: Block[], path: string, runId?: string): boolean {
  const want = cleanPath(path);
  return blocks.some(
    (x) =>
      (x.type === "artifact" && cleanPath(x.path) === want && x.versions.some((v) => !runId || !v.runId || v.runId === runId)) ||
      (x.type === "artifact_update" &&
        (!runId || !x.runId || x.runId === runId) &&
        blocks.some((y) => y.type === "artifact" && y.artifactId === x.artifactId && cleanPath(y.path) === want)),
  );
}

// isHiddenTool is true for tool blocks whose row renders nothing (their
// result is already shown as an offer card or an artifact card).
export function isHiddenTool(b: ToolBlock, blocks: Block[]): boolean {
  const path = asStr(parseToolArgs(b.args).path);
  const failed = !b.running && !!b.result?.startsWith("error:");
  if (b.name === "offer_setup" && !b.running && b.result && !failed) return true;
  if (b.name === "artifact" && !failed && path && cardFor(blocks, path, b.runId)) return true;
  return false;
}

// isPresentCard is true for a `present` tool call that renders as a file card
// rather than an activity row.
export function isPresentCard(b: ToolBlock): boolean {
  const path = asStr(parseToolArgs(b.args).path);
  return b.name === "present" && !b.running && !!b.result && !b.result.startsWith("error:") && !!path && !isBotScratchPath(path);
}

// isGroupable marks blocks that fold into an ActivityGroup when 2+ steps
// occur consecutively. Receipts, cards, errors and replies stay standalone.
export function isGroupable(b: Block, blocks: Block[]): boolean {
  if (b.type === "thinking" || b.type === "artifact_update") return true;
  if (b.type !== "tool") return false;
  return !isHiddenTool(b, blocks) && !isPresentCard(b);
}

// stepCount is the number of visible rows a list of activity blocks produces.
export function stepCount(group: Block[]): number {
  let n = 0;
  for (const b of group) {
    if (b.type === "tool") {
      n += b.calls?.length ?? 0;
      if (b.name !== "call") n += 1;
    } else {
      n += 1;
    }
  }
  return n;
}

export type ThreadItem =
  | { kind: "block"; block: Block }
  | { kind: "group"; key: string; blocks: Block[] };

// groupBlocks collapses consecutive runs of 2+ activity steps into a single
// group item, skips hidden tool rows so they never split a group or a reply,
// and merges any two same-run assistant blocks that end up visually adjacent.
export function groupBlocks(blocks: Block[]): ThreadItem[] {
  const out: ThreadItem[] = [];
  let run: Block[] = [];

  const flush = () => {
    if (run.length === 0) return;
    if (stepCount(run) >= 2) {
      out.push({ kind: "group", key: run[0].key, blocks: run });
    } else {
      out.push({ kind: "block", block: run[0] });
    }
    run = [];
  };

  for (const b of blocks) {
    if (b.type === "tool" && isHiddenTool(b, blocks)) continue;
    if (isGroupable(b, blocks)) {
      run.push(b);
      continue;
    }
    flush();
    // If a hidden tool sat between two assistant blocks of the same run,
    // merge them so the thread never draws a split reply.
    const prev = out[out.length - 1];
    if (
      b.type === "assistant" &&
      prev?.kind === "block" &&
      prev.block.type === "assistant" &&
      !prev.block.streaming &&
      (!b.runId || !prev.block.runId || b.runId === prev.block.runId)
    ) {
      const text = prev.block.text && b.text ? `${prev.block.text}\n\n${b.text}` : prev.block.text || b.text;
      out[out.length - 1] = {
        kind: "block",
        block: { ...prev.block, text, streaming: b.streaming, bounds: b.bounds },
      };
      continue;
    }
    out.push({ kind: "block", block: b });
  }
  flush();
  return out;
}

export type ActiveStep =
  | { kind: "waiting"; icon: string; app: string; action?: string }
  | {
      kind: "tool";
      block: ToolBlock;
      call?: NestedCall;
      icon: string;
      verb: string;
      app: string;
      action?: string;
      run?: { startedAt?: number; lastOutAt?: number; glance?: string; progress?: ToolBlock["progress"] };
    }
  | { kind: "thinking"; block: Extract<Block, { type: "thinking" }> };

// findActiveStep picks the single most relevant live step in a group so the
// collapsed header can show what is happening right now.
export function findActiveStep(group: Block[], sending: boolean): ActiveStep | undefined {
  if (!sending) return undefined;

  // 1. An approval pause always wins.
  for (let i = group.length - 1; i >= 0; i--) {
    const b = group[i];
    if (b.type !== "tool") continue;
    for (let k = (b.calls?.length ?? 0) - 1; k >= 0; k--) {
      const c = b.calls![k];
      if (c.waiting) {
        return { kind: "waiting", icon: c.name || "call", app: c.title, action: c.name && c.name !== c.title ? c.name : undefined };
      }
    }
    if (b.waiting) {
      const d = asDesktopAction(b);
      return { kind: "waiting", icon: d.name, app: toolMeta(d.name).app, action: toolAction(d.name, d.args) || undefined };
    }
  }

  // 2. A running tool (preferring an active nested call inside Python).
  for (let i = group.length - 1; i >= 0; i--) {
    const b = group[i];
    if (b.type !== "tool") continue;
    for (let k = (b.calls?.length ?? 0) - 1; k >= 0; k--) {
      const c = b.calls![k];
      if (c.running) {
        return {
          kind: "tool",
          block: b,
          call: c,
          icon: c.name || "call",
          verb: t("Using"),
          app: c.title,
          action: c.name && c.name !== c.title ? c.name : undefined,
        };
      }
    }
    if (b.running && b.name !== "call") {
      const d = asDesktopAction(b);
      const path = asStr(parseToolArgs(d.args).path);
      if (d.name === "look" || (d.name === "present" && path && isBotScratchPath(path))) {
        const what = d.name === "look" ? t("screen") : path.split("/").filter(Boolean).pop() || path;
        return { kind: "tool", block: d, icon: d.name, verb: t("Looking at"), app: what };
      }
      const program = d.name === "terminal" || d.name === "exec_python";
      const bg = d.name === "terminal" && parseToolArgs(d.args).background === true;
      const app = bg ? t("a background job") : toolMeta(d.name).app;
      const verb = bg ? t("Starting") : t("Using");
      const run = program ? { startedAt: d.startedAt, lastOutAt: d.lastOutAt, glance: lastLine(d.stream), progress: d.progress } : undefined;
      return { kind: "tool", block: d, icon: d.name, verb, app, action: toolAction(d.name, d.args) || undefined, run };
    }
  }

  // 3. Streaming reasoning.
  for (let i = group.length - 1; i >= 0; i--) {
    const b = group[i];
    if (b.type === "thinking" && b.streaming) return { kind: "thinking", block: b };
  }
  return undefined;
}

export type GroupSummary = {
  steps: number;
  icons: string[];
  verb: string;
  label: string;
  withheld: boolean;
  cut?: "stopped" | "denied";
};

// summarizeGroup builds the one-line settled summary of a collapsed group:
// up to 3 distinct icons, the apps used, step count, and any withheld/cut note.
export function summarizeGroup(group: Block[]): GroupSummary {
  const steps = stepCount(group);
  const apps: string[] = [];
  const seenApps = new Set<string>();
  const toolIcons: string[] = [];
  const seenIcons = new Set<string>();
  let thinkingMs = 0;
  let hasThinking = false;
  let hasArtifactUpdate = false;
  let withheld = false;
  let cut: "stopped" | "denied" | undefined;

  const pushApp = (app: string) => {
    if (!app || seenApps.has(app)) return;
    seenApps.add(app);
    apps.push(app);
  };
  const pushIcon = (icon: string) => {
    if (!icon || seenIcons.has(icon)) return;
    seenIcons.add(icon);
    if (toolIcons.length < 3) toolIcons.push(icon);
  };

  for (const b of group) {
    if (b.type === "thinking") {
      hasThinking = true;
      if (b.ms) thinkingMs += b.ms;
      continue;
    }
    if (b.type === "artifact_update") {
      hasArtifactUpdate = true;
      continue;
    }
    if (b.type !== "tool") continue;
    const d = asDesktopAction(b);
    if (d.filter?.verdict === "withheld") withheld = true;
    if (d.outcome) cut = d.outcome;
    for (const c of d.calls ?? []) {
      if (c.filter?.verdict === "withheld") withheld = true;
      if (c.outcome) cut = c.outcome;
      pushApp(c.title);
      pushIcon(c.name || "call");
    }
    if (d.name !== "call") {
      const path = asStr(parseToolArgs(d.args).path);
      if (d.name === "look" || (d.name === "present" && path && isBotScratchPath(path))) {
        pushApp(t("Desktop"));
      } else {
        pushApp(toolMeta(d.name).app);
      }
      pushIcon(d.name);
    }
  }

  if (apps.length > 0) {
    const label =
      apps.length <= 3
        ? apps.join(", ")
        : t("{{shown}} +{{count}} more", { shown: apps.slice(0, 2).join(", "), count: apps.length - 2 });
    return {
      steps,
      icons: toolIcons,
      verb: t("Used", { context: "tool" }),
      label,
      withheld,
      cut,
    };
  }

  if (hasThinking) {
    const secs = thinkingMs >= 1000 ? Math.round(thinkingMs / 1000) : 0;
    return {
      steps,
      icons: ["thinking"],
      verb: "",
      label: secs ? t("Thought for {{seconds}}s", { seconds: secs }) : t("Thought"),
      withheld,
      cut,
    };
  }

  return {
    steps,
    icons: hasArtifactUpdate ? ["artifact"] : [],
    verb: "",
    label: t("Updated artifacts"),
    withheld,
    cut,
  };
}
