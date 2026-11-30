import { useQuery } from "@connectrpc/connect-query";
import { SquareTerminal, X } from "lucide-react";
import { useEffect, useRef } from "react";
import { UI, type Job } from "./gen/silo/v1/ui_pb";
import { Status } from "./Lamp";
import { jobLook, jobRunning } from "./statusLook";
import { elapsed as clock, lastLine, progressShare, progressWord, terminalText } from "./thread/liveRow";
import { t } from "./i18n.ts";

// A chat's background jobs in the tray: one card per running job, the same
// folio as a subagent's (name, clock, a status line), with the job's newest
// output line and a 2px progress bar. A card opens the end of its log above
// the tray.

const since = (iso: string, now: number) => {
  const t0 = Date.parse(iso);
  return Number.isFinite(t0) ? clock(now - t0) : "";
};

export function JobCard({ job, now, onOpen, onStop }: { job: Job; now: number; onOpen: () => void; onStop: () => void }) {
  const p = job.hasProgress ? { done: job.progressDone, total: job.progressTotal, label: job.progressLabel } : undefined;
  const share = progressShare(p);
  const word = progressWord(p);
  return (
    <div className="group relative w-[232px] shrink-0 overflow-hidden rounded-card bg-surface shadow-card transition-[transform,box-shadow] duration-[200ms] ease-quiet hover:-translate-y-px hover:shadow-float">
      <button type="button" onClick={onOpen} className="flex w-full flex-col gap-1 rounded-card px-3 py-2.5 text-left">
        <span className="flex min-w-0 items-baseline gap-2">
          <SquareTerminal size={12} className="shrink-0 self-center text-ink-3" />
          <span className="min-w-0 flex-1 truncate text-row leading-[18px] font-medium text-ink">{job.name}</span>
          <span className="shrink-0 font-mono text-label leading-4 text-ink-3 tabular-nums transition-opacity duration-[160ms] group-focus-within:opacity-0 group-hover:opacity-0 [@media(hover:none)]:mr-6">
            {since(job.startedAt, now)}
          </span>
        </span>
        <span className="flex min-w-0 items-center gap-1.5">
          {word ? <span className="shrink-0 font-mono text-label leading-4 text-ink-2">{word}</span> : <Status look={jobLook(job.state, job.exitCode)} />}
          <span className="min-w-0 truncate font-mono text-label leading-4 text-ink-3">{job.progressLabel || job.lastLine}</span>
        </span>
      </button>
      {share != null ? (
        <div className="absolute right-0 bottom-0 left-0 h-[2px] bg-pressed">
          <div className="h-full bg-emerald transition-[width] duration-[260ms] ease-quiet motion-reduce:transition-none" style={{ width: `${share * 100}%` }} />
        </div>
      ) : null}
      <button
        type="button"
        title={t("Stop {{name}}", { name: job.name })}
        aria-label={t("Stop {{name}}", { name: job.name })}
        onClick={onStop}
        className="absolute top-1.5 right-1.5 flex h-6 w-6 items-center justify-center rounded-sm text-ink-2 opacity-0 transition-[opacity,color,background-color] duration-[160ms] group-focus-within:opacity-100 group-hover:opacity-100 [@media(hover:none)]:opacity-100 hover:bg-vermilion-pale hover:text-vermilion"
      >
        <X size={12} />
      </button>
    </div>
  );
}

// JobLog is the end of a job's log over the tray, asked again every two
// seconds while the job runs, pinned to its newest line.
export function JobLog({ botId, job, onClose, onStop }: { botId: string; job: Job; onClose: () => void; onStop: () => void }) {
  const running = jobRunning(job);
  const q = useQuery(UI.method.getJobLog, { botId, id: job.id }, { refetchInterval: running ? 2000 : false });
  const ref = useRef<HTMLPreElement>(null);
  const text = terminalText(q.data?.text ?? "");
  useEffect(() => {
    const el = ref.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [text]);
  useEffect(() => {
    const off = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    document.addEventListener("keydown", off);
    return () => document.removeEventListener("keydown", off);
  }, [onClose]);
  const look = jobLook(job.state, job.exitCode);
  return (
    <div className="rise absolute right-0 bottom-full left-0 z-30 mb-1 overflow-hidden rounded-card bg-surface shadow-slip" role="dialog" aria-label={job.name}>
      <div className="flex items-center gap-2 px-3 py-2 shadow-[inset_0_-1px_0_var(--color-line)]">
        <SquareTerminal size={13} className="shrink-0 text-ink-3" />
        <span className="min-w-0 truncate text-row font-medium text-ink">{job.name}</span>
        <Status look={look} />
        <span className="min-w-0 flex-1 truncate font-mono text-label text-ink-3">{job.log}</span>
        {running ? (
          <button type="button" onClick={onStop} className="rounded-control px-2 py-1 text-meta text-ink-2 transition-colors duration-[160ms] hover:bg-vermilion-pale hover:text-vermilion">
            {t("Stop")}
          </button>
        ) : null}
        <button type="button" onClick={onClose} aria-label={t("Close")} className="flex h-6 w-6 items-center justify-center rounded-sm text-ink-3 hover:bg-well hover:text-ink">
          <X size={13} />
        </button>
      </div>
      <pre ref={ref} className="max-h-[40vh] overflow-auto bg-well px-3 py-2 font-mono text-meta leading-5 whitespace-pre-wrap break-words text-ink-2">
        {q.data?.truncated ? `…\n${text}` : text || (q.isLoading ? "" : t("No output yet."))}
      </pre>
      <div className="truncate px-3 py-1.5 font-mono text-label text-ink-3">$ {lastLine(job.command, 200)}</div>
    </div>
  );
}
