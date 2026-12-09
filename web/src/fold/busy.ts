import type { Ev } from "./types.ts";

// What opens a run in the thread: a message, a manual compaction, a subagent's
// report, a retry.
const opens = new Set(["user", "compacting", "subagent_report", "retrying"]);

// chatBusy says a reply is running: some run that opened has not ended. An
// error closes it until the run reads another message (a turn that failed
// with one waiting answers it in the same run); its done closes it for good,
// whatever comes after with its id.
export function chatBusy(events: Ev[]): boolean {
  const open = new Set<string>();
  const ended = new Set<string>();
  for (const ev of events) {
    const run = ev.runId;
    if (!run) continue;
    if (ev.kind === "done") {
      ended.add(run);
      open.delete(run);
    } else if (ev.kind === "error") open.delete(run);
    else if (opens.has(ev.kind) && !ended.has(run)) open.add(run);
  }
  return open.size > 0;
}

// runEnded says the run has its done among the events.
export function runEnded(events: Ev[], runId: string): boolean {
  return events.some((e) => e.runId === runId && e.kind === "done");
}
