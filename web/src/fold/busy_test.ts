import { chatBusy, runEnded } from "./busy.ts";
import type { Ev } from "./types.ts";

const ev = (kind: string, runId = "r1", body = ""): Ev => ({ kind, body, tool: "", runId });

function eq(got: boolean, want: boolean, what: string) {
  if (got !== want) throw new Error(`${what}: got ${got}, want ${want}`);
}

eq(chatBusy([]), false, "empty");
eq(chatBusy([ev("user")]), true, "asked");
eq(chatBusy([ev("user"), ev("chunk"), ev("done", "r1", "done")]), false, "answered");
eq(chatBusy([ev("user"), ev("error")]), false, "failed turn");
// A failed turn with a message waiting answers it in the same run.
eq(chatBusy([ev("user"), ev("error"), ev("user")]), true, "answers the next message");
// Nothing after a done opens the run again.
eq(chatBusy([ev("user"), ev("done", "r1", "stopped"), ev("user")]), false, "done is final");
eq(chatBusy([ev("user"), ev("done"), ev("user", "r2")]), true, "next run");
eq(chatBusy([ev("compacting", "r3"), ev("done", "r3")]), false, "compaction");
eq(chatBusy([ev("retrying", "r4")]), true, "retry");
// Rows a command or a quote writes open nothing.
eq(chatBusy([ev("context_cleared", "r5"), ev("feed_quote", "r6")]), false, "no opener");
eq(runEnded([ev("user"), ev("done")], "r1"), true, "ended");
eq(runEnded([ev("user")], "r1"), false, "not ended");
console.log("busy ok");
