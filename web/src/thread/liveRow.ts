// What a running shell command or Python cell shows on its row while it runs,
// and how its finished output is read. Pure, so node can test it.
import type { Progress } from "../fold/types.ts";

// quietAfter is how long a command may print nothing before the row says so.
export const quietAfter = 45_000;

// terminalText is output as a terminal would be left showing it: a line
// redrawn with \r keeps what was drawn last.
export function terminalText(s: string): string {
  if (!s.includes("\r")) return s;
  return s
    .replace(/\r\n/g, "\n")
    .split("\n")
    .map((line) => {
      if (!line.includes("\r")) return line;
      const segs = line.split("\r");
      for (let i = segs.length - 1; i >= 0; i--) if (segs[i] !== "") return segs[i];
      return "";
    })
    .join("\n");
}

// lastLine is the newest line of output worth a glance.
export function lastLine(stream: string | undefined, max = 140): string {
  if (!stream) return "";
  const lines = terminalText(stream).split("\n");
  for (let i = lines.length - 1; i >= 0; i--) {
    const l = lines[i].replace(/\s+/g, " ").trim();
    if (l) return l.length > max ? `${l.slice(0, max - 1)}…` : l;
  }
  return "";
}

// elapsed is a running time as a clock reads it: 12s, 1:04, 1:02:03.
export function elapsed(ms: number): string {
  const s = Math.max(0, Math.floor(ms / 1000));
  if (s < 60) return `${s}s`;
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const ss = String(s % 60).padStart(2, "0");
  return h ? `${h}:${String(m).padStart(2, "0")}:${ss}` : `${m}:${ss}`;
}

const num = (n: number) => (Number.isInteger(n) ? String(n) : n.toFixed(1));

// progressWord is progress as numbers: 42%, 3/10, or 7 when only a count is
// known. The label is shown beside it, not in it.
export function progressWord(p: Progress | undefined): string {
  if (!p) return "";
  if (p.total === 100) return `${Math.round(p.done)}%`;
  if (p.total > 0) return `${num(p.done)}/${num(p.total)}`;
  return num(p.done);
}

// progressShare is how much of the bar is filled, or null with no total.
export function progressShare(p: Progress | undefined): number | null {
  if (!p || !(p.total > 0)) return null;
  return Math.min(1, Math.max(0, p.done / p.total));
}

// quietFor is how long a running command has printed nothing, once that is
// long enough to say; 0 otherwise.
export function quietFor(now: number, startedAt?: number, lastOutAt?: number): number {
  const since = lastOutAt ?? startedAt;
  if (!since) return 0;
  const q = now - since;
  return q >= quietAfter ? q : 0;
}

// digestLog is the log a digested result names (the Bot read a digest of a
// long output, and the whole of it is in that file), or "".
export function digestLog(result: string | undefined): string {
  if (!result || !result.startsWith("[Output:")) return "";
  const m = /Full output: (\S+\.log) /.exec(result.split("\n", 1)[0]);
  return m ? m[1] : "";
}
