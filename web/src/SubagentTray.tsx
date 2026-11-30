import { Bot, ChevronDown, Square, SquareTerminal, X } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Link } from "@tanstack/react-router";
import { agentLink, type AgentLink } from "./links";
import type { Job, Subagent } from "./gen/silo/v1/ui_pb";
import { JobCard, JobLog } from "./JobCards";
import { jobLook, jobRunning } from "./statusLook";
import { DoingLine } from "./Doing";
import type { Bot as BotRow } from "./gen/silo/v1/ui_pb";
import { finishedLook, progress, runLook, started } from "./statusLook";
import { elapsed } from "./useSubagents";
import { t } from "./i18n.ts";

// SubagentTray sits between the thread and the composer while a chat has
// subagents or background jobs working: one card per running subagent (click
// to open its page) or job (click to read its log), plus a chip listing the
// finished ones. It disappears when none ever ran.
export function SubagentTray({
  botId,
  chatId,
  agents,
  jobs = [],
  bot,
  onStop,
  onStopAll,
  onStopJob,
}: {
  botId: string;
  chatId: string;
  agents: Subagent[];
  jobs?: Job[];
  // Runs paused on an approval slip.
  bot: BotRow;
  onStop: (id: string) => void;
  onStopAll: () => void;
  onStopJob?: (id: string) => void;
}) {
  const [now, setNow] = useState(() => Date.now());
  const [logOf, setLogOf] = useState("");
  const running = agents.filter((a) => a.running);
  const finished = agents.filter((a) => !a.running);
  const jobsRunning = jobs.filter(jobRunning);
  const jobsEnded = jobs.filter((j) => !jobRunning(j));
  const ticking = running.length + jobsRunning.length;
  useEffect(() => {
    if (ticking === 0) return;
    const t = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(t);
  }, [ticking]);
  if (agents.length === 0 && jobs.length === 0) return null;
  const href = (a: Subagent) => agentLink(botId, chatId, a.id);
  const shown = jobs.find((j) => j.id === logOf);
  const stopJob = (id: string) => onStopJob?.(id);
  return (
    <div className="shrink-0 px-3 pb-1.5 wide:px-6">
      <div className="relative mx-auto flex max-w-[760px] items-center gap-1.5">
        {shown ? <JobLog botId={botId} job={shown} onClose={() => setLogOf("")} onStop={() => stopJob(shown.id)} /> : null}
        <div className="flex min-w-0 flex-1 gap-2 overflow-x-auto px-px pt-1 pb-1 [scrollbar-width:none]">
          {running.map((a) => {
            const row = bot.activity.find((r) => r.kind === "subagent" && r.leadChatId === chatId && r.title === a.name);
            return (
              <div
                key={a.id}
                className="group relative w-[232px] shrink-0 rounded-card bg-surface shadow-card transition-[transform,box-shadow] duration-[200ms] ease-quiet hover:-translate-y-px hover:shadow-float"
              >
                <Link {...href(a)} className="flex flex-col gap-1 rounded-card px-3 py-2.5">
                  <span className="flex min-w-0 items-baseline gap-2">
                    <span className="min-w-0 flex-1 truncate text-row leading-[18px] font-medium text-ink">{a.name}</span>
                    <span className="shrink-0 font-mono text-label leading-4 text-ink-3 transition-opacity duration-[160ms] group-focus-within:opacity-0 group-hover:opacity-0 [@media(hover:none)]:mr-6">
                      {elapsed(a.createdAt, now)}
                    </span>
                  </span>
                  <DoingLine look={runLook(row ?? started)} step={progress(row)} />
                </Link>
                <button
                  type="button"
                  title={t("Stop {{name}}", { name: a.name })}
                  aria-label={t("Stop {{name}}", { name: a.name })}
                  onClick={() => onStop(a.id)}
                  className="absolute top-1.5 right-1.5 flex h-6 w-6 items-center justify-center rounded-sm text-ink-2 opacity-0 transition-[opacity,color,background-color] duration-[160ms] group-focus-within:opacity-100 group-hover:opacity-100 [@media(hover:none)]:opacity-100 hover:bg-vermilion-pale hover:text-vermilion"
                >
                  <X size={12} />
                </button>
              </div>
            );
          })}
          {jobsRunning.map((j) => (
            <JobCard key={j.id} job={j} now={now} onOpen={() => setLogOf(logOf === j.id ? "" : j.id)} onStop={() => stopJob(j.id)} />
          ))}
        </div>
        {running.length > 1 ? (
          <button
            type="button"
            onClick={onStopAll}
            title={t("Stop every running subagent")}
            className="flex h-9 shrink-0 items-center gap-1.5 rounded-control px-2.5 text-meta text-ink-2 transition-colors duration-[160ms] hover:bg-well hover:text-vermilion"
          >
            <Square size={11} />
            <span className="hidden wide:inline">{t("Stop all")}</span>
          </button>
        ) : null}
        {finished.length > 0 || jobsEnded.length > 0 ? <Finished agents={finished} jobs={jobsEnded} href={href} onJob={setLogOf} /> : null}
      </div>
    </div>
  );
}

function Finished({ agents, jobs, href, onJob }: { agents: Subagent[]; jobs: Job[]; href: (a: Subagent) => AgentLink; onJob: (id: string) => void }) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const off = (e: MouseEvent) => {
      if (!ref.current?.contains(e.target as Node)) setOpen(false);
    };
    document.addEventListener("mousedown", off);
    return () => document.removeEventListener("mousedown", off);
  }, [open]);
  return (
    <div ref={ref} className="relative shrink-0">
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
        className="flex h-9 items-center gap-1.5 rounded-control px-2.5 text-meta text-ink-2 transition-colors duration-[160ms] hover:bg-well hover:text-ink"
      >
        <Bot size={13} />
        <span>{t("{{count}} finished", { count: agents.length + jobs.length })}</span>
        <ChevronDown size={12} className={`transition-transform duration-[160ms] ${open ? "rotate-180" : ""}`} />
      </button>
      {open ? (
        <div className="rise absolute right-0 bottom-full z-30 mb-1 w-64 rounded-card bg-surface p-1 shadow-slip">
          {agents.map((a) => (
            <Link
              key={a.id}
              {...href(a)}
              onClick={() => setOpen(false)}
              className="flex items-center gap-2 rounded-control px-2.5 py-1.5 text-small hover:bg-well"
            >
              <span className="min-w-0 flex-1 truncate font-medium text-ink">{a.name}</span>
              <span className={`shrink-0 text-label ${finishedLook(a.status).tone}`}>{finishedLook(a.status).word}</span>
            </Link>
          ))}
          {jobs.map((j) => (
            <button
              key={j.id}
              type="button"
              onClick={() => {
                setOpen(false);
                onJob(j.id);
              }}
              className="flex w-full items-center gap-2 rounded-control px-2.5 py-1.5 text-left text-small hover:bg-well"
            >
              <SquareTerminal size={12} className="shrink-0 text-ink-3" />
              <span className="min-w-0 flex-1 truncate font-medium text-ink">{j.name}</span>
              <span className={`shrink-0 text-label ${jobLook(j.state, j.exitCode).tone}`}>{jobLook(j.state, j.exitCode).word}</span>
            </button>
          ))}
        </div>
      ) : null}
    </div>
  );
}
