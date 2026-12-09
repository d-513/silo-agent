import type { Block } from "../fold/types.ts";
import { findActiveStep, groupBlocks, stepCount, summarizeGroup } from "./groupBlocks.ts";

function assert(cond: unknown, msg: string) {
  if (!cond) throw new Error(msg);
}

// Single tool stays a plain block; 2+ consecutive activity blocks form a group.
{
  const blocks: Block[] = [
    { key: "u1", type: "user", text: "hi" },
    { key: "t1", type: "tool", name: "read", args: '{"path":"a.ts"}', result: "ok" },
    { key: "a1", type: "assistant", text: "done", runId: "r1" },
  ];
  const items = groupBlocks(blocks);
  assert(items.length === 3 && items[1].kind === "block", `single tool should stay standalone: ${JSON.stringify(items)}`);
}

// Consecutive thinking + tools collapse into one group; receipts split groups.
{
  const blocks: Block[] = [
    { key: "th1", type: "thinking", text: "plan", ms: 2400 },
    { key: "t1", type: "tool", name: "read", args: '{"path":"a.ts"}', result: "ok" },
    { key: "t2", type: "tool", name: "terminal", args: '{"command":"ls"}', result: "ok" },
    { key: "rc1", type: "receipt", decision: "allow_once", title: "Run", target: "ls" },
    { key: "t3", type: "tool", name: "patch", args: '{"path":"a.ts"}', result: "ok" },
    { key: "t4", type: "tool", name: "terminal", args: '{"command":"npm test"}', result: "ok" },
  ];
  const items = groupBlocks(blocks);
  assert(items.length === 3, `want 3 items (group, receipt, group), got ${items.length}`);
  assert(items[0].kind === "group" && items[0].blocks.length === 3 && items[0].key === "th1", "first group");
  assert(items[1].kind === "block" && items[1].block.type === "receipt", "receipt stays visible");
  assert(items[2].kind === "group" && items[2].blocks.length === 2, "second group");

  const sum = summarizeGroup(items[0].blocks);
  assert(sum.steps === 3, `steps ${sum.steps}`);
  assert(sum.label === "Files, Terminal", `label ${sum.label}`);
  assert(sum.icons.length === 2 && sum.icons[0] === "read" && sum.icons[1] === "terminal", `icons ${JSON.stringify(sum.icons)}`);
}

// Hidden tools (offer_setup, artifact with card) do not split a group or a reply.
{
  const blocks: Block[] = [
    { key: "a1", type: "assistant", text: "Part one", runId: "r1" },
    { key: "t1", type: "tool", name: "offer_setup", args: "{}", result: '{"offered":"Email"}', runId: "r1" },
    { key: "a2", type: "assistant", text: "Part two", runId: "r1" },
  ];
  const items = groupBlocks(blocks);
  assert(items.length === 1 && items[0].kind === "block" && items[0].block.type === "assistant", `hidden tool split reply: ${JSON.stringify(items)}`);
  assert(items[0].block.text === "Part one\n\nPart two", `merged text: ${items[0].block.text}`);
}

// A single Python tool with nested connector calls counts all rows and groups.
{
  const blocks: Block[] = [
    {
      key: "py1",
      type: "tool",
      name: "exec_python",
      args: '{"code":"x"}',
      result: "ok",
      calls: [
        { key: "c1", title: "GitHub · list", name: "github.list", result: "[]" },
        { key: "c2", title: "Slack · post", name: "slack.post", result: "ok" },
      ],
    },
  ];
  assert(stepCount(blocks) === 3, "nested calls counted");
  const items = groupBlocks(blocks);
  assert(items.length === 1 && items[0].kind === "group", "python with nested calls groups");
}

// Active step priority: waiting > running tool > streaming thinking.
{
  const blocks: Block[] = [
    { key: "th1", type: "thinking", text: "hmm", streaming: true },
    { key: "t1", type: "tool", name: "terminal", args: '{"command":"sleep 5"}', running: true, startedAt: 1000, stream: "line 1\nline 2\n" },
  ];
  const active = findActiveStep(blocks, true);
  assert(active?.kind === "tool" && active.app === "Terminal" && active.run?.glance === "line 2", `active tool: ${JSON.stringify(active)}`);
  assert(findActiveStep(blocks, false) === undefined, "settled when not sending");

  const waitingBlocks: Block[] = [
    ...blocks,
    { key: "t2", type: "tool", name: "write", args: '{"path":"x"}', running: true, waiting: true },
  ];
  const w = findActiveStep(waitingBlocks, true);
  assert(w?.kind === "waiting" && w.app === "Files", `waiting priority: ${JSON.stringify(w)}`);
}

// Withheld filter and >3 apps summary.
{
  const blocks: Block[] = [
    { key: "t1", type: "tool", name: "read", args: '{"path":"a"}', result: "ok" },
    { key: "t2", type: "tool", name: "terminal", args: '{"command":"x"}', result: "ok" },
    { key: "t3", type: "tool", name: "exec_python", args: '{"code":"1"}', result: "ok" },
    { key: "t4", type: "tool", name: "web_search", args: '{"query":"q"}', result: "ok", filter: { verdict: "withheld", mode: "check" } },
  ];
  const s = summarizeGroup(blocks);
  assert(s.withheld === true, "withheld surfaced");
  assert(s.label === "Files, Terminal +2 more", `label: ${s.label}`);
  assert(s.icons.length === 3, `capped at 3 icons: ${s.icons.length}`);
}

console.log("activityGroup ok");
