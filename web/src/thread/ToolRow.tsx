import type { JSX, ReactNode } from "react";
import type { Filtered } from "../fold/types";
import { CopyButton } from "../Feedback";
import { Highlighted } from "../Highlighted";
import { codeLang } from "../fileKind";
import { resultLang } from "../highlight";
import { FoldRow, type RowState } from "./FoldRow";
import { ToolIcon, type ConnectorMarks } from "./toolIcons";
import { asStr, parseToolArgs, prettyJson } from "./toolInfo";
import { t } from "../i18n.ts";
import type { Progress } from "../fold/types";
import { elapsed, progressShare, progressWord, quietFor, terminalText } from "./liveRow";
import { useNow } from "./useNow";

function CodeBlock({ code, lang }: { code: string; lang?: string }) {
  const displayLang = lang || (resultLang(code) ?? "");
  return (
    <div className="overflow-hidden rounded-sm bg-well">
      <div className="flex h-8 items-center justify-between pr-1 pl-3 shadow-[inset_0_-1px_0_var(--color-line)]">
        <span className="text-section leading-4 text-ink-3">{displayLang || "code"}</span>
        <CopyButton text={code} title={t("Copy code")} label size={12} />
      </div>
      <Highlighted code={code} lang={lang} preClass="whitespace-pre-wrap break-words p-3 font-mono text-meta leading-5" codeClass="hljs whitespace-pre-wrap break-words" />
    </div>
  );
}

// filterWord is the one word a row carries about its filtered result.
function filterWord(f: Filtered): string {
  if (f.verdict === "withheld") return t("Withheld");
  if (f.verdict === "unchecked") return t("Unchecked");
  return f.mode === "flag" ? t("Marked untrusted") : t("Flagged");
}

// RunInfo is what a running shell command or cell shows on its line: how
// long it has run, its newest line of output, how far it says it has come.
export type RunInfo = { startedAt?: number; lastOutAt?: number; glance?: string; progress?: Progress };

export function ToolRow({
  state,
  icon,
  marks,
  verb,
  app,
  action,
  live,
  filter,
  run,
  children,
}: {
  state: RowState;
  icon: string;
  marks?: ConnectorMarks;
  verb: string;
  app: string;
  action?: string;
  live?: boolean;
  // What the owner's output rule did to this call's result.
  filter?: Filtered;
  // Set while it runs (and the thread is live): see RunInfo.
  run?: RunInfo;
  children?: ReactNode;
}) {
  const running = state === "running" && !!run;
  const share = running ? progressShare(run.progress) : null;
  return (
    <FoldRow
      live={live}
      foot={share != null ? <ProgressLine share={share} /> : undefined}
      lead={<ToolIcon name={icon} marks={marks} />}
      title={
        state === "running" ? (
          // One element, so the shimmer's clipped gradient reaches every word.
          <span className="shimmer-text shrink-0 font-medium">
            {verb} {app}
          </span>
        ) : (
          <span className="shrink-0 font-medium">
            <span className="text-ink-3">{verb}</span>{" "}
            <span className={state === "stopped" ? "text-ink-3" : "text-ink-2 transition-colors duration-[160ms] group-hover/row:text-ink"}>{app}</span>
          </span>
        )
      }
      tail={
        <>
          {state === "waiting" ? (
            <span className="flex shrink-0 items-center gap-1.5 text-meta text-vermilion">
              <span className="breathe h-[7px] w-[7px] rounded-full bg-vermilion" aria-hidden />{t("Waiting for you")}
            </span>
          ) : null}
          {running ? <RunTail run={run} /> : null}
          {filter ? <span className={`shrink-0 text-meta ${filter.verdict === "withheld" ? "text-vermilion" : "text-ink-3"}`}>{filterWord(filter)}</span> : null}
          {action && !(running && run.glance) ? <span className="min-w-0 truncate font-mono text-meta text-ink-3">{action}</span> : null}
        </>
      }
    >
      {filter?.verdict === "withheld" && filter.original ? (
        <details className="mb-2">
          <summary className="cursor-pointer text-label font-medium text-ink-3 hover:text-ink">{t("Withheld from the Bot")}</summary>
          <pre className="mt-2 whitespace-pre-wrap break-words rounded-sm bg-well p-3 font-mono text-meta leading-5 text-ink-2">{filter.original}</pre>
        </details>
      ) : null}
      {children}
    </FoldRow>
  );
}

// RunTail is a running command's line: its newest output (in place of the
// command, which the row shows once it ends), its progress, and its clock,
// or how long it has been quiet once that is long enough to matter.
export function RunTail({ run }: { run: RunInfo }) {
  const now = useNow(true);
  const quiet = quietFor(now, run.startedAt, run.lastOutAt);
  const p = progressWord(run.progress);
  return (
    <>
      {run.glance ? <span className="min-w-0 truncate font-mono text-meta text-ink-3">{run.glance}</span> : null}
      {p ? (
        <span className="shrink-0 font-mono text-meta text-ink-2">
          {p}
          {run.progress?.label ? <span className="font-sans text-ink-3"> · {run.progress.label}</span> : null}
        </span>
      ) : null}
      {quiet ? (
        <span className="shrink-0 text-meta text-ink-3">{t("No output for {{time}}", { time: elapsed(quiet) })}</span>
      ) : run.startedAt ? (
        <span className="shrink-0 font-mono text-meta text-ink-3 tabular-nums">{elapsed(now - run.startedAt)}</span>
      ) : null}
    </>
  );
}

// ProgressLine is the 2px bar under a running command's row, as the
// Taskboard's: emerald on the pressed track.
export function ProgressLine({ share }: { share: number }) {
  return (
    <div className="mx-2 h-[2px] overflow-hidden rounded-full bg-pressed" role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(share * 100)}>
      <div className="h-full bg-emerald transition-[width] duration-[260ms] ease-quiet motion-reduce:transition-none" style={{ width: `${share * 100}%` }} />
    </div>
  );
}

export function ToolInput({ name, args, running }: { name: string; args: string; running?: boolean }) {
  if (!args) return null;
  const a = parseToolArgs(args);
  const path = asStr(a.path);
  const command = asStr(a.command);
  const content = asStr(a.content);
  const code = asStr(a.code);
  const pattern = asStr(a.pattern);
  const include = asStr(a.include);
  const oldText = asStr(a.old_text);
  const newText = asStr(a.new_text);
  const offset = a.offset;
  const limit = a.limit;
  const x = a.x;
  const y = a.y;
  const button = asStr(a.button);
  const typeText = asStr(a.text);
  const keyName = asStr(a.name);
  const dy = a.dy;

  let body: JSX.Element | null = null;
  if (name === "exec_python" && code) {
    body = <CodeBlock code={code} lang="python" />;
  } else if (name === "terminal" && command) {
    body = <CodeBlock code={command} lang="bash" />;
  } else if (name === "patch" && (path || oldText || newText)) {
    const lines = [
      ...(oldText ? oldText.split("\n").map((l) => `-${l}`) : []),
      ...(newText ? newText.split("\n").map((l) => `+${l}`) : []),
    ].join("\n");
    body = (
      <div className="space-y-2">
        {path ? <div className="font-mono text-meta">{path}</div> : null}
        {oldText || newText ? <CodeBlock code={lines} lang="diff" /> : null}
      </div>
    );
  } else if (name === "write" && (path || content)) {
    body = (
      <div className="space-y-2">
        {path ? <div className="font-mono text-meta">{path}</div> : null}
        {content ? <CodeBlock code={content} lang={codeLang(path)} /> : null}
      </div>
    );
  } else if (name === "read" && (path || offset != null || limit != null)) {
    body = (
      <div className="space-y-1 rounded-sm bg-well p-3 font-mono text-meta leading-5">
        {path ? <div>{path}</div> : null}
        {offset != null ? <div className="text-ink-3">offset {asStr(offset)}</div> : null}
        {limit != null ? <div className="text-ink-3">limit {asStr(limit)}</div> : null}
      </div>
    );
  } else if (name === "soul" && (content || oldText || newText)) {
    if (oldText || newText) {
      const lines = [
        ...(oldText ? oldText.split("\n").map((l) => `-${l}`) : []),
        ...(newText ? newText.split("\n").map((l) => `+${l}`) : []),
      ].join("\n");
      body = <CodeBlock code={lines} lang="diff" />;
    } else {
      body = <div className="whitespace-pre-wrap rounded-sm bg-well p-3 font-mono text-meta leading-5">{content}</div>;
    }
  } else if (name === "skill") {
    const skillName = asStr(a.name);
    body = (
      <div className="font-mono text-meta">
        {skillName || path}
      </div>
    );
  } else if (name === "artifact" && path) {
    body = <div className="font-mono text-meta">{path}</div>;
  } else if (name === "present" && path) {
    body = <div className="font-mono text-meta">{path}</div>;
  } else if (name === "click" && (x != null || y != null)) {
    body = (
      <div className="font-mono text-meta">
        {asStr(x)},{asStr(y)}
        {button && button !== "left" ? ` ${button}` : ""}
      </div>
    );
  } else if (name === "scroll" && (x != null || y != null || dy != null)) {
    body = (
      <div className="font-mono text-meta">
        {asStr(x)},{asStr(y)} dy {asStr(dy)}
      </div>
    );
  } else if (name === "type" && typeText) {
    body = <div className="whitespace-pre-wrap rounded-sm bg-well p-3 font-mono text-meta leading-5">{typeText}</div>;
  } else if (name === "key" && keyName) {
    body = <div className="font-mono text-meta">{keyName}</div>;
  } else if (name === "grep" && (pattern || path || include)) {
    body = (
      <div className="space-y-1 rounded-sm bg-well p-3 font-mono text-meta leading-5">
        {pattern ? <div>{pattern}</div> : null}
        {path ? <div className="text-ink-3">{path}</div> : null}
        {include ? <div className="text-ink-3">{include}</div> : null}
      </div>
    );
  } else if (name === "web_search" && asStr(a.query)) {
    body = <div className="font-mono text-meta">{asStr(a.query)}</div>;
  } else if (path || command) {
    body = (
      <div className="space-y-2">
        {path ? <div className="font-mono text-meta">{path}</div> : null}
        {command ? <CodeBlock code={command} lang="bash" /> : null}
      </div>
    );
  }

  if (body) return body;
  if (running && !Object.keys(a).length) return null;
  const dump = Object.keys(a).length ? JSON.stringify(a, null, 2) : prettyJson(args);
  if (!dump) return null;
  return <pre className="overflow-x-auto whitespace-pre-wrap rounded-sm bg-well p-3 font-mono text-meta leading-5">{dump}</pre>;
}

// Live output shows its tail (that is what is changing); finished output its
// head, or its tail with `tail` (a long command's end is what it came to).
export function ToolResult({ text: raw, live, tail }: { text: string; live?: boolean; tail?: boolean }) {
  const text = terminalText(raw);
  const sliced = text.length > 4000 ? (live || tail ? `…${text.slice(-4000)}` : `${text.slice(0, 4000)}…`) : text;
  const lang = resultLang(sliced);
  const inner = lang ? (
    <Highlighted code={sliced} lang={lang} preClass="whitespace-pre-wrap break-words font-mono text-meta leading-5 text-ink-2" />
  ) : (
    <pre className="whitespace-pre-wrap font-mono text-meta leading-5 text-ink-2">{sliced}</pre>
  );
  const long = sliced.length > 800 || sliced.split("\n").length > 16;
  if (!long || live) return inner;
  return (
    <details>
      <summary className="cursor-pointer text-label font-medium text-ink-3 hover:text-ink">{t("Result")}</summary>
      <div className="mt-2">{inner}</div>
    </details>
  );
}
