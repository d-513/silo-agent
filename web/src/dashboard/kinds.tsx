import { Check } from "lucide-react";
import { type ReactElement, type ReactNode, useState } from "react";
import { ArmedButton, Spinner } from "../Feedback";
import { clockTime } from "../format";
import { locale, t } from "../i18n.ts";
import { apart } from "../links";
import { MapBody } from "../map/MapWidget";
import { Md } from "../Md";
import { Tip } from "../Tip";
import { Breakdown, Compare, KV } from "./extraKinds";
import { IdeaList, ideasOf } from "./Ideas";
import { type Action, type Drawn, type WidgetHandlers, bars, checked, items, nowSplit, num, numeric, obj, safeUrl, sparkPoints, text, toggle, tone } from "./widgets";

// The body of each widget kind, drawn from the data the Bot gave it. Every
// kind reads what it can and shows nothing for what it cannot.

// say is a value as the page shows it: text, a number, or a yes/no in words.
function say(v: unknown): string {
  if (typeof v === "boolean") return v ? t("Yes") : t("No");
  return text(v);
}

// HandTip explains a hand action (it opens a chat) where its button is.
export function HandTip({ hand, children }: { hand: boolean; children: ReactElement<Record<string, unknown>> }) {
  return hand ? <Tip content={t("Opens in the main chat. Ctrl/⌘-click for a new chat.")}>{children}</Tip> : children;
}

// inert stands in for a snapshot's handlers: with no actions, nothing calls it.
const inert: WidgetHandlers = { onSelect: () => {}, onRefresh: async () => {}, onState: () => {}, onAction: async () => {} };

/** Whether this widget kind fills the artifact overlay edge-to-edge (no outer scroll). */
export function isFullBleedWidget(kind: string): boolean {
  return kind === "map";
}

// Body draws a widget's kind. With no handlers it is read-only.
export function Body({
  w,
  data,
  acts,
  handlers,
  onExpand,
  shareLabel,
}: {
  w: Drawn;
  data: Record<string, unknown>;
  acts: Action[];
  handlers?: WidgetHandlers;
  // When provided (e.g. on an ArtifactCard), a kind's own expand button opens
  // the parent overlay instead of mounting a duplicate full-screen dialog.
  onExpand?: () => void;
  // When rendering a public shared widget, passed through to basemap requests.
  shareLabel?: string;
}) {
  if (!w.dataAt && Object.keys(data).length === 0) {
    return <p className="text-meta text-ink-3">{w.hasProbe ? t("Waiting for the first refresh.") : t("Nothing here yet.")}</p>;
  }
  switch (w.kind) {
    case "note":
      return say(data.text) ? (
        <div className="silo-reply text-body-lg leading-[26px]">
          <Md text={say(data.text)} />
        </div>
      ) : null;
    case "stat":
      return <Stat data={data} />;
    case "chart":
      return <Chart data={data} type={text(obj(w.specJson).type) === "bar" ? "bar" : "line"} tall={w.rows === 2} />;
    case "list":
      return <List data={data} acts={handlers ? acts : []} handlers={handlers ?? inert} />;
    case "table":
      return <Table data={data} acts={handlers ? acts : []} handlers={handlers ?? inert} />;
    case "timeline":
      return <Timeline data={data} />;
    case "status":
      return <StatusList data={data} />;
    case "checklist":
      return <Checklist w={w} data={data} onState={handlers?.onState} />;
    case "progress":
      return <Progress data={data} />;
    case "ideas":
      return <IdeaList ideas={ideasOf(data)} />;
    case "kv":
      return <KV data={data} />;
    case "breakdown":
      return <Breakdown data={data} />;
    case "compare":
      return <Compare data={data} />;
    case "map":
      return <MapBody data={data} title={w.title} rows={w.rows} big={w.big} onExpand={onExpand} shareLabel={shareLabel} />;
  }
  return null;
}

function fmtNum(v: unknown): string {
  const n = num(v);
  if (n === null || typeof v === "string") return say(v);
  return n.toLocaleString(locale(), { maximumFractionDigits: 2 });
}

function Stat({ data }: { data: Record<string, unknown> }) {
  const series = Array.isArray(data.series) ? data.series.map(num).filter((x): x is number => x !== null) : [];
  return (
    <div className="flex h-full flex-col">
      <div className="flex min-w-0 flex-wrap items-baseline gap-x-1.5">
        <span className="min-w-0 text-[clamp(18px,14cqi,34px)] leading-[1.12] font-medium tracking-[-0.025em] [overflow-wrap:anywhere] text-ink tabular-nums">
          {fmtNum(data.value)}
        </span>
        {say(data.unit) ? <span className="font-mono text-small text-ink-3">{say(data.unit)}</span> : null}
      </div>
      {say(data.caption) ? <p className="mt-1 text-meta leading-[18px] text-ink-2">{say(data.caption)}</p> : null}
      {series.length > 1 ? <Line series={series} height={36} className="mt-auto pt-3" /> : null}
    </div>
  );
}

// Line is a hairline in ink with its last point marked: no fill, no grid.
function Line({ series, height, className = "" }: { series: number[]; height: number; className?: string }) {
  const W = 200;
  const pts = sparkPoints(series, W, height);
  if (!pts.length) return null;
  const [lx, ly] = pts[pts.length - 1];
  return (
    <div className={className}>
      <div className="relative">
        <svg viewBox={`0 0 ${W} ${height}`} preserveAspectRatio="none" className="block w-full" style={{ height }} aria-hidden>
          <line x1="0" y1={height - 0.5} x2={W} y2={height - 0.5} stroke="var(--color-line)" vectorEffect="non-scaling-stroke" />
          <polyline
            points={pts.map((p) => p.join(",")).join(" ")}
            fill="none"
            stroke="var(--color-ink)"
            strokeWidth="1.3"
            strokeLinejoin="round"
            vectorEffect="non-scaling-stroke"
          />
        </svg>
        <span
          aria-hidden
          className="absolute h-[5px] w-[5px] -translate-x-1/2 -translate-y-1/2 rounded-full bg-ink"
          style={{ left: `${(lx / W) * 100}%`, top: `${(ly / height) * 100}%` }}
        />
      </div>
    </div>
  );
}

function Chart({ data, type, tall = false }: { data: Record<string, unknown>; type: "line" | "bar"; tall?: boolean }) {
  const pts = items(data.points).map((p) => ({
    label: say(p.label),
    value: num(p.value) ?? 0,
  }));
  if (!pts.length) return null;
  const unit = say(data.unit);
  const last = pts[pts.length - 1];
  const lineH = tall ? 160 : 88;
  const barH = tall ? "h-[168px]" : "h-[96px]";
  return (
    <div className="flex h-full flex-col">
      <div className="flex items-baseline gap-1.5">
        <span className="text-heading leading-6 font-medium tracking-[-0.015em] tabular-nums">{fmtNum(last.value)}</span>
        {unit ? <span className="font-mono text-label text-ink-3">{unit}</span> : null}
        {last.label ? <span className="ml-auto font-mono text-label text-ink-3">{last.label}</span> : null}
      </div>
      {say(data.caption) ? <p className="mt-0.5 text-meta leading-[18px] text-ink-2">{say(data.caption)}</p> : null}
      {type === "line" ? (
        <Line series={pts.map((p) => p.value)} height={lineH} className="mt-auto pt-3" />
      ) : (
        <div className={`mt-auto flex ${barH} items-end gap-1 pt-3`}>
          {bars(pts.map((p) => p.value)).map((h, i) => (
            <div
              key={i}
              title={`${pts[i].label}: ${fmtNum(pts[i].value)}${unit ? " " + unit : ""}`}
              className="flex h-full min-w-0 flex-1 flex-col justify-end"
            >
              <div className={`rounded-t-[3px] ${i === pts.length - 1 ? "bg-ink" : "bg-ink-3/45"}`} style={{ height: `${Math.max(2, h * 100)}%` }} />
            </div>
          ))}
        </div>
      )}
      {pts.length > 1 ? (
        <div className="mt-1.5 flex justify-between font-mono text-micro text-ink-3">
          <span>{pts[0].label}</span>
          <span>{last.label}</span>
        </div>
      ) : null}
    </div>
  );
}

// RowActions are the buttons a list or table row carries: hidden at rest on a
// pointer device and faded in over the row, like rename on a chat row.
function RowActions({ acts, row, handlers }: { acts: Action[]; row: Record<string, unknown>; handlers: WidgetHandlers }) {
  const [busy, setBusy] = useState("");
  if (!acts.length) return null;
  return (
    <span className="flex shrink-0 items-center gap-0.5 opacity-0 transition-opacity duration-[160ms] group-hover/row:opacity-100 group-focus-within/row:opacity-100 [@media(hover:none)]:opacity-100">
      {acts.map((a) => {
        const run = (apart = false) => {
          setBusy(a.id);
          void handlers.onAction(a, row, apart).finally(() => setBusy(""));
        };
        const cls =
          "h-6 rounded-sm px-1.5 text-label font-medium text-ink-2 transition-colors duration-[160ms] hover:bg-pressed hover:text-ink disabled:opacity-50";
        return a.confirm ? (
          <ArmedButton
            key={a.id}
            kind="ghost"
            size="sm"
            className="!h-6 !px-1.5 !text-label"
            armedLabel={t("Click again")}
            onConfirm={() => run()}
            disabled={busy !== ""}
          >
            {a.label}
          </ArmedButton>
        ) : (
          <HandTip key={a.id} hand={a.kind === "hand"}>
            <button type="button" disabled={busy !== ""} onClick={(e) => run(apart(e))} className={cls}>
              {busy === a.id ? <Spinner size={11} /> : a.label}
            </button>
          </HandTip>
        );
      })}
    </span>
  );
}

function List({ data, acts, handlers }: { data: Record<string, unknown>; acts: Action[]; handlers: WidgetHandlers }) {
  const rows = items(data.items);
  if (!rows.length) return <p className="text-meta text-ink-3">{t("Nothing here.")}</p>;
  return (
    <ul className="-mx-2">
      {rows.map((r, i) => {
        const url = safeUrl(r.url);
        const title = say(r.title);
        return (
          <li
            key={i}
            className="group/row flex min-w-0 items-center gap-2 rounded-sm px-2 py-1.5 shadow-[inset_0_-1px_0_var(--color-line)] last:shadow-none hover:bg-well"
          >
            <div className="min-w-0 flex-1">
              {url ? (
                <a
                  href={url}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="block truncate text-small leading-[18px] text-ink hover:text-cobalt hover:underline"
                >
                  {title}
                </a>
              ) : (
                <div className="truncate text-small leading-[18px] text-ink">{title}</div>
              )}
              {say(r.detail) ? <div className="truncate text-label leading-4 text-ink-3">{say(r.detail)}</div> : null}
            </div>
            <RowActions acts={acts} row={r} handlers={handlers} />
            {say(r.meta) ? <span className="shrink-0 font-mono text-label text-ink-3">{say(r.meta)}</span> : null}
          </li>
        );
      })}
    </ul>
  );
}

function Table({ data, acts, handlers }: { data: Record<string, unknown>; acts: Action[]; handlers: WidgetHandlers }) {
  const columns = Array.isArray(data.columns) ? data.columns.map(text) : [];
  const rows = Array.isArray(data.rows) ? data.rows.filter(Array.isArray) : [];
  if (!rows.length) return <p className="text-meta text-ink-3">{t("Nothing here.")}</p>;
  const asObject = (r: unknown[]) => Object.fromEntries(r.map((v, i) => [columns[i] || String(i), v]));
  return (
    <div className="-mx-1 max-h-[420px] overflow-auto">
      <table className="w-full border-collapse text-meta">
        {columns.length ? (
          <thead>
            <tr>
              {columns.map((c, i) => (
                <th
                  key={i}
                  className={`sticky top-0 bg-surface px-1 pb-1.5 text-section leading-4 font-medium text-ink-3 ${numeric(rows[0]?.[i]) ? "text-right" : "text-left"}`}
                >
                  {c}
                </th>
              ))}
              {acts.length ? <th className="bg-surface" /> : null}
            </tr>
          </thead>
        ) : null}
        <tbody>
          {rows.map((r, i) => (
            <tr key={i} className="group/row shadow-[inset_0_1px_0_var(--color-line)] hover:bg-well">
              {r.map((v, j) => (
                <td
                  key={j}
                  className={`h-8 max-w-[240px] truncate px-1 ${numeric(v) ? "text-right font-mono text-label text-ink-2 tabular-nums" : "text-ink"}`}
                >
                  {say(v)}
                </td>
              ))}
              {acts.length ? (
                <td className="px-1 text-right">
                  <RowActions acts={acts} row={asObject(r)} handlers={handlers} />
                </td>
              ) : null}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function when(s: string): string {
  const ms = Date.parse(s);
  return Number.isFinite(ms) ? clockTime(new Date(ms)) : s;
}

// Timeline is the day's events on a rail of times. The "now" rule is cobalt:
// it is the one place on the board that says "you are here".
function Timeline({ data }: { data: Record<string, unknown> }) {
  const rows = items(data.items);
  if (!rows.length) return <p className="text-meta text-ink-3">{t("Nothing here.")}</p>;
  const split = nowSplit(rows.map((r) => say(r.time)));
  const now = (
    <li key="now" aria-label={t("Now")} className="relative my-1 h-0 border-t border-cobalt">
      <span className="absolute top-[-4px] left-[-4px] h-[7px] w-[7px] rounded-full bg-cobalt" />
      <span className="absolute top-[-9px] left-[-68px] w-16 font-mono text-label font-medium whitespace-nowrap text-cobalt">{clockTime(new Date())}</span>
    </li>
  );
  const out: ReactNode[] = [];
  rows.forEach((r, i) => {
    if (i === split) out.push(now);
    const past = split >= 0 && i < split;
    out.push(
      <li key={i} className="relative py-1.5">
        <span className="absolute top-1.5 left-[-68px] w-16 font-mono text-label whitespace-nowrap text-ink-3">{when(say(r.time))}</span>
        <div className={`text-small leading-[18px] font-medium ${past ? "text-ink-3" : "text-ink"}`}>{say(r.title)}</div>
        {say(r.detail) ? <div className="text-label leading-4 text-ink-3">{say(r.detail)}</div> : null}
      </li>,
    );
  });
  if (split === rows.length) out.push(now);
  return <ol className="pl-[68px]">{out}</ol>;
}

const statusWords = {
  ok: () => t("Up"),
  warn: () => t("Degraded"),
  down: () => t("Down"),
  off: () => t("Off"),
};

// StatusList is lamp + name + word: green is alive, vermilion needs you, and
// nothing else gets a colour.
function StatusList({ data }: { data: Record<string, unknown> }) {
  const rows = items(data.items);
  if (!rows.length) return <p className="text-meta text-ink-3">{t("Nothing here.")}</p>;
  return (
    <ul>
      {rows.map((r, i) => {
        const tn = tone(r.state);
        const dot = tn === "ok" ? "bg-lamp" : tn === "down" ? "bg-vermilion" : tn === "warn" ? "bg-ink-2" : "shadow-[inset_0_0_0_1.5px_var(--color-ink-3)]";
        const word = tn === "ok" ? "text-emerald" : tn === "down" ? "text-vermilion" : tn === "warn" ? "text-ink-2" : "text-ink-3";
        return (
          <li key={i} className="flex h-[30px] min-w-0 items-center gap-2.5 shadow-[inset_0_-1px_0_var(--color-line)] last:shadow-none">
            <span className={`h-[7px] w-[7px] shrink-0 rounded-full ${dot}`} />
            <span className="min-w-0 flex-1 truncate font-mono text-meta text-ink">{say(r.label)}</span>
            <span className={`shrink-0 text-label font-medium ${word}`}>{say(r.word) || statusWords[tn]()}</span>
            {say(r.meta) ? <span className="min-w-14 shrink-0 text-right font-mono text-label whitespace-nowrap text-ink-3">{say(r.meta)}</span> : null}
          </li>
        );
      })}
    </ul>
  );
}

function Checklist({ w, data, onState }: { w: Drawn; data: Record<string, unknown>; onState?: (s: string) => void }) {
  const rows = items(data.items);
  const on = new Set(checked(w.stateJson ?? ""));
  if (!rows.length) return <p className="text-meta text-ink-3">{t("Nothing here.")}</p>;
  return (
    <ul>
      {rows.map((r, i) => {
        const id = text(r.id) || String(i);
        const done = on.has(id);
        return (
          <li key={id} className="shadow-[inset_0_-1px_0_var(--color-line)] last:shadow-none">
            <button
              type="button"
              role="checkbox"
              aria-checked={done}
              disabled={!onState}
              onClick={() => onState?.(toggle(w.stateJson ?? "", id))}
              className="flex min-h-[30px] w-full items-center gap-2.5 py-1 text-left"
            >
              <span
                className={`grid h-[15px] w-[15px] shrink-0 place-items-center rounded-[4px] transition-colors duration-[200ms] ease-quiet ${
                  done ? "bg-emerald text-on-accent" : "shadow-[inset_0_0_0_1px_var(--color-line-strong)]"
                }`}
              >
                {done ? <Check size={11} strokeWidth={3} /> : null}
              </span>
              <span className={`min-w-0 flex-1 text-small leading-[18px] transition-colors duration-[200ms] ${done ? "text-ink-3 line-through" : "text-ink"}`}>
                {say(r.text)}
              </span>
            </button>
          </li>
        );
      })}
    </ul>
  );
}

function Progress({ data }: { data: Record<string, unknown> }) {
  const v = num(data.value) ?? 0;
  const max = num(data.max) ?? 100;
  const pct = max > 0 ? Math.max(0, Math.min(1, v / max)) : 0;
  return (
    <div className="flex h-full flex-col">
      <div className="flex items-baseline gap-1.5">
        <span className="text-figure leading-[38px] font-medium tracking-[-0.025em] tabular-nums">{Math.round(pct * 100)}</span>
        <span className="font-mono text-small text-ink-3">%</span>
      </div>
      <p className="mt-1 text-meta leading-[18px] text-ink-2">{say(data.caption) || `${fmtNum(v)} / ${fmtNum(max)}`}</p>
      <div className="mt-auto pt-3">
        <div className="h-[3px] overflow-hidden rounded-full bg-pressed">
          <div className="h-full rounded-full bg-ink transition-[width] duration-[420ms] ease-settle" style={{ width: `${pct * 100}%` }} />
        </div>
      </div>
    </div>
  );
}

