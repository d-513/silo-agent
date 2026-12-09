import { Check, Minus } from "lucide-react";
import { CopyButton } from "../Feedback";
import { locale, t } from "../i18n.ts";
import { items, num, numeric, safeUrl, text } from "./widgets";

type Accent = "ink" | "cobalt" | "vermilion" | "emerald" | "muted";

const ACCENT_CYCLE: Accent[] = ["ink", "cobalt", "emerald", "vermilion", "muted"];

const barTone: Record<Accent, string> = {
  ink: "bg-ink",
  cobalt: "bg-cobalt",
  vermilion: "bg-vermilion",
  emerald: "bg-emerald",
  muted: "bg-ink-3/55",
};

const kvTone: Record<string, string> = {
  ok: "text-emerald",
  warn: "text-ink-2",
  down: "text-vermilion",
  muted: "text-ink-3",
};

function accentOf(v: unknown, i: number): Accent {
  if (v === "ink" || v === "cobalt" || v === "vermilion" || v === "emerald" || v === "muted") return v;
  return ACCENT_CYCLE[i % ACCENT_CYCLE.length];
}

function fmtNum(v: unknown): string {
  const n = num(v);
  if (n === null || typeof v === "string") return typeof v === "boolean" ? (v ? t("Yes") : t("No")) : text(v);
  return n.toLocaleString(locale(), { maximumFractionDigits: 2 });
}

// KV is a structured fact sheet / dossier: flat items or titled sections, with
// optional links, copy buttons, and restrained status tones.
export function KV({ data }: { data: Record<string, unknown> }) {
  const flat = items(data.items);
  const rawSections = items(data.sections);
  const sections =
    rawSections.length > 0
      ? rawSections.map((s) => ({ title: text(s.title), rows: items(s.items) })).filter((s) => s.rows.length > 0)
      : flat.length > 0
        ? [{ title: "", rows: flat }]
        : [];
  if (!sections.length) return <p className="text-meta text-ink-3">{t("Nothing here.")}</p>;
  return (
    <div className="space-y-3">
      {sections.map((sec, si) => (
        <div key={si}>
          {sec.title ? <h4 className="mb-1 text-section leading-4 font-medium text-ink-3">{sec.title}</h4> : null}
          <dl>
            {sec.rows.map((r, ri) => {
              const label = text(r.label);
              const val = fmtNum(r.value);
              const detail = text(r.detail);
              const url = safeUrl(r.url);
              const toneCls = kvTone[text(r.tone)] ?? "text-ink";
              const mono = r.mono === true || (typeof r.value === "number" && !url);
              return (
                <div
                  key={ri}
                  className="grid grid-cols-[minmax(88px,34%)_1fr] items-baseline gap-x-3 py-1.5 shadow-[inset_0_-1px_0_var(--color-line)] last:shadow-none"
                >
                  <dt className="min-w-0 truncate text-meta leading-[18px] text-ink-3" title={label}>
                    {label}
                  </dt>
                  <dd className="min-w-0">
                    <div className="flex items-center gap-1.5">
                      {url ? (
                        <a
                          href={url}
                          target="_blank"
                          rel="noopener noreferrer"
                          className="min-w-0 truncate text-small leading-[18px] font-medium text-cobalt hover:underline"
                        >
                          {val || url.replace(/^https?:\/\//, "")}
                        </a>
                      ) : (
                        <span className={`min-w-0 break-words leading-[18px] font-medium ${mono ? "font-mono text-meta tabular-nums" : "text-small"} ${toneCls}`}>
                          {val}
                        </span>
                      )}
                      {r.copy === true && val ? <CopyButton text={val} title={t("Copy")} size={11} /> : null}
                    </div>
                    {detail ? <p className="mt-0.5 text-label leading-4 text-ink-3">{detail}</p> : null}
                  </dd>
                </div>
              );
            })}
          </dl>
        </div>
      ))}
    </div>
  );
}

// Breakdown is a proportional split: a single segmented bar with hairline rows
// showing each share's value and percentage.
export function Breakdown({ data }: { data: Record<string, unknown> }) {
  const rows = items(data.items)
    .map((r, i) => ({
      label: text(r.label),
      value: Math.max(0, num(r.value) ?? 0),
      detail: text(r.detail),
      tone: accentOf(r.tone, i),
    }))
    .filter((r) => r.label);
  if (!rows.length) return <p className="text-meta text-ink-3">{t("Nothing here.")}</p>;
  const sum = rows.reduce((acc, r) => acc + r.value, 0);
  const explicitTotal = num(data.total);
  const total = explicitTotal !== null && explicitTotal > 0 ? Math.max(explicitTotal, sum) : sum;
  const unit = text(data.unit);
  const caption = text(data.caption);
  return (
    <div className="space-y-2.5">
      <div className="flex flex-wrap items-baseline gap-x-1.5">
        <span className="text-heading leading-6 font-medium tracking-[-0.015em] text-ink tabular-nums">{fmtNum(total)}</span>
        {unit ? <span className="font-mono text-label text-ink-3">{unit}</span> : null}
        {caption ? <span className="ml-auto text-meta text-ink-3">{caption}</span> : null}
      </div>
      <div className="flex h-2 w-full gap-[2px] overflow-hidden rounded-full bg-well" role="img" aria-label={rows.map((r) => `${r.label}: ${fmtNum(r.value)}`).join(", ")}>
        {rows.map((r, i) => {
          const pct = total > 0 ? (r.value / total) * 100 : 0;
          if (pct <= 0) return null;
          return <div key={i} className={`h-full first:rounded-l-full last:rounded-r-full ${barTone[r.tone]}`} style={{ width: `${pct}%` }} title={`${r.label}: ${fmtNum(r.value)}${unit ? ` ${unit}` : ""}`} />;
        })}
      </div>
      <ul>
        {rows.map((r, i) => {
          const pct = total > 0 ? Math.round((r.value / total) * 100) : 0;
          return (
            <li key={i} className="flex min-w-0 items-center gap-2 py-1.5 shadow-[inset_0_-1px_0_var(--color-line)] last:shadow-none">
              <span aria-hidden className={`h-2 w-2 shrink-0 rounded-full ${barTone[r.tone]}`} />
              <div className="min-w-0 flex-1">
                <div className="truncate text-small leading-[18px] text-ink">{r.label}</div>
                {r.detail ? <div className="truncate text-label leading-4 text-ink-3">{r.detail}</div> : null}
              </div>
              <span className="shrink-0 font-mono text-meta text-ink tabular-nums">
                {fmtNum(r.value)}
                {unit ? ` ${unit}` : ""}
              </span>
              <span className="w-9 shrink-0 text-right font-mono text-label text-ink-3 tabular-nums">{pct}%</span>
            </li>
          );
        })}
      </ul>
    </div>
  );
}

// Compare is a side-by-side matrix for 2–6 options across shared criteria.
export function Compare({ data }: { data: Record<string, unknown> }) {
  const options = items(data.options)
    .map((o) => ({
      name: text(o.name),
      subtitle: text(o.subtitle),
      verdict: text(o.verdict),
      badge: text(o.badge),
      highlight: o.highlight === true,
    }))
    .filter((o) => o.name);
  const rows = items(data.rows).map((r) => ({
    label: text(r.label),
    values: Array.isArray(r.values) ? r.values : [],
  }));
  if (options.length < 2 || !rows.length) return <p className="text-meta text-ink-3">{t("Nothing here.")}</p>;
  return (
    <div className="-mx-1 overflow-x-auto">
      <table className="w-full border-collapse text-left">
        <thead>
          <tr>
            <th className="w-[26%] min-w-[100px] px-2 pb-2 align-bottom text-section leading-4 font-medium text-ink-3" />
            {options.map((o, i) => (
              <th
                key={i}
                className={`min-w-[120px] px-2 pt-2 pb-2 align-top ${o.highlight ? "rounded-t-sm bg-well/60 shadow-[inset_0_2px_0_var(--color-cobalt)]" : ""}`}
              >
                <div className="flex items-center gap-1.5">
                  <span className="truncate text-small leading-[18px] font-medium text-ink">{o.name}</span>
                  {o.badge ? (
                    <span className={`shrink-0 rounded-xs px-1.5 py-0.5 text-micro leading-none font-medium ${o.highlight ? "bg-cobalt-pale text-cobalt" : "bg-well text-ink-2"}`}>
                      {o.badge}
                    </span>
                  ) : null}
                </div>
                {o.subtitle ? <div className="mt-0.5 truncate text-label leading-4 font-normal text-ink-3">{o.subtitle}</div> : null}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((r, ri) => (
            <tr key={ri} className="shadow-[inset_0_1px_0_var(--color-line)]">
              <td className="px-2 py-2 align-top text-meta leading-[18px] text-ink-3">{r.label}</td>
              {options.map((o, ci) => {
                const v = r.values[ci];
                const isBool = typeof v === "boolean";
                const isNum = !isBool && numeric(v);
                return (
                  <td
                    key={ci}
                    className={`px-2 py-2 align-top leading-[18px] ${o.highlight ? "bg-well/60" : ""} ${isNum ? "font-mono text-meta text-ink tabular-nums" : "text-small text-ink"}`}
                  >
                    {isBool ? (
                      v ? (
                        <Check size={14} strokeWidth={2.4} className="text-emerald" aria-label={t("Yes")} />
                      ) : (
                        <Minus size={14} className="text-ink-3" aria-label={t("No")} />
                      )
                    ) : (
                      <span className="break-words">{fmtNum(v) || "—"}</span>
                    )}
                  </td>
                );
              })}
            </tr>
          ))}
          {options.some((o) => o.verdict) ? (
            <tr className="shadow-[inset_0_1px_0_var(--color-line)]">
              <td className="px-2 pt-2 pb-1 text-label text-ink-3" />
              {options.map((o, ci) => (
                <td key={ci} className={`px-2 pt-2 pb-1.5 text-label font-medium ${o.highlight ? "rounded-b-sm bg-well/60 text-cobalt" : "text-ink-2"}`}>
                  {o.verdict}
                </td>
              ))}
            </tr>
          ) : null}
        </tbody>
      </table>
    </div>
  );
}
