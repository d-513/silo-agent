import { ArrowRight, ArrowUpRight, ChevronsUpDown, X } from "lucide-react";
import { useState } from "react";
import { Btn } from "../Btn";
import { Count } from "../Count";
import { FilterChip } from "../FilterChip";
import type { ConfigField, Provider } from "../gen/silo/v1/ui_pb";
import { t } from "../i18n.ts";
import { Tip } from "../Tip";
import { FieldRow, SourceChips } from "./FieldRow";
import { AdminHead, Group, Groups } from "./kit";
import { ModelPicker } from "./ModelPicker";
import { ProviderMark, Status } from "./ProviderMap";
import { jobName, type JobDef } from "./providerJobs";
import type { ModelKind } from "./providerModels";
import type { SectionId } from "./sections";
import {
  highlightSegments,
  type AllowlistHit,
  type FieldHit,
  type JobHit,
  type PanelHit,
  type PanelId,
  type ProviderHit,
  type SearchResult,
  type SettingsFilter,
} from "./settingsSearch";
import { useSettingsForm } from "./useAdminSettings";

export type JumpTarget =
  | { kind: "section"; section: SectionId }
  | { kind: "field"; section: SectionId; key: string; providerId?: string }
  | { kind: "provider"; providerId: string }
  | { kind: "allowlist"; modelKind: ModelKind }
  | { kind: "panel"; section: SectionId; panel: PanelId };

// Renders text with matched query terms tinted in cobalt-pale (DESIGN.md §2).
function Highlight({ text, terms }: { text: string; terms: string[] }) {
  const parts = highlightSegments(text, terms);
  if (parts.length === 1 && !parts[0].hit) return <>{text}</>;
  return (
    <>
      {parts.map((p, i) =>
        p.hit ? (
          <mark key={i} className="rounded-[2px] bg-cobalt-pale text-ink">
            {p.text}
          </mark>
        ) : (
          <span key={i}>{p.text}</span>
        ),
      )}
    </>
  );
}

function filterHeading(filter: SettingsFilter): string {
  switch (filter) {
    case "unsaved":
      return t("Unsaved changes");
    case "yaml":
      return t("In silo.yaml");
    case "env":
      return t("From environment");
    case "machine":
      return t("Machine defaults");
    case "restart":
      return t("Restart required");
    default:
      return t("Search settings");
  }
}

export function SettingsSearchResults({
  query,
  result,
  onFilter,
  onClear,
  onJump,
}: {
  query: string;
  result: SearchResult<ConfigField, Provider>;
  onFilter: (next: SettingsFilter) => void;
  onClear: () => void;
  onJump: (target: JumpTarget) => void;
}) {
  const [picking, setPicking] = useState<JobDef | null>(null);
  const { counts, filter, terms } = result;
  const hasQuery = terms.length > 0;
  const displayQuery = result.rawTerms.join(" ") || query.trim();

  const title = hasQuery ? t("Search settings") : filterHeading(filter);
  const note = hasQuery
    ? t("{{count}} results for “{{search}}”", { count: result.total, search: displayQuery })
    : t("{{count}} settings", { count: result.total });

  const showChips =
    filter !== "all" ||
    counts.unsaved > 0 ||
    counts.yaml > 0 ||
    counts.env > 0 ||
    counts.machine > 0 ||
    counts.restart > 0;

  return (
    <>
      <AdminHead
        title={title}
        note={note}
        aside={
          <Btn kind="ghost" size="sm" onClick={onClear}>
            <X size={14} />
            {t("Clear search")}
          </Btn>
        }
      >
        {showChips ? (
          <div className="mt-4 flex flex-wrap gap-1.5" role="group" aria-label={t("Filter settings")}>
            <FilterChip on={filter === "all"} onClick={() => onFilter("all")}>
              {t("All")}
            </FilterChip>
            {counts.unsaved > 0 || filter === "unsaved" ? (
              <FilterChip on={filter === "unsaved"} onClick={() => onFilter(filter === "unsaved" ? "all" : "unsaved")}>
                {t("Unsaved ({{count}})", { count: counts.unsaved })}
              </FilterChip>
            ) : null}
            {counts.yaml > 0 || filter === "yaml" ? (
              <FilterChip on={filter === "yaml"} onClick={() => onFilter(filter === "yaml" ? "all" : "yaml")}>
                {t("In silo.yaml ({{count}})", { count: counts.yaml })}
              </FilterChip>
            ) : null}
            {counts.env > 0 || filter === "env" ? (
              <FilterChip on={filter === "env"} onClick={() => onFilter(filter === "env" ? "all" : "env")}>
                {t("From env ({{count}})", { count: counts.env })}
              </FilterChip>
            ) : null}
            {counts.machine > 0 || filter === "machine" ? (
              <FilterChip on={filter === "machine"} onClick={() => onFilter(filter === "machine" ? "all" : "machine")}>
                {t("Machine default ({{count}})", { count: counts.machine })}
              </FilterChip>
            ) : null}
            {counts.restart > 0 || filter === "restart" ? (
              <FilterChip on={filter === "restart"} onClick={() => onFilter(filter === "restart" ? "all" : "restart")}>
                {t("Restart ({{count}})", { count: counts.restart })}
              </FilterChip>
            ) : null}
          </div>
        ) : null}
      </AdminHead>

      {result.total === 0 ? (
        <div className="rounded-card bg-surface px-5 py-7 text-center shadow-card">
          <p className="text-small leading-5 text-ink-2">
            {hasQuery ? t("No settings match “{{search}}”.", { search: displayQuery }) : t("No settings match this filter.")}
          </p>
          <div className="mt-3 flex flex-wrap items-center justify-center gap-3">
            {hasQuery && filter !== "all" ? (
              <button type="button" className="text-label font-medium text-cobalt hover:text-cobalt-deep" onClick={() => onFilter("all")}>
                {t("Search all settings")}
              </button>
            ) : null}
            <button type="button" className="text-label font-medium text-cobalt hover:text-cobalt-deep" onClick={onClear}>
              {t("Clear search")}
            </button>
          </div>
        </div>
      ) : (
        <div data-settings-results>
          <Groups>
            {result.groups.map((g) => (
            <Group
              key={g.section}
              title={g.label}
              action={
                <button
                  type="button"
                  onClick={() => onJump({ kind: "section", section: g.section })}
                  className="flex items-center gap-1 text-small font-medium text-cobalt transition-colors duration-[160ms] ease-quiet hover:text-cobalt-deep"
                >
                  {t("Open {{section}}", { section: g.label })}
                  <ArrowRight size={13} />
                </button>
              }
            >
              {g.hits.map((hit) => {
                switch (hit.kind) {
                  case "field":
                    return (
                      <FieldHitRow
                        key={hit.id}
                        hit={hit}
                        sectionLabel={g.label}
                        terms={terms}
                        onJump={onJump}
                      />
                    );
                  case "job":
                    return (
                      <JobHitRow
                        key={hit.id}
                        hit={hit}
                        terms={terms}
                        onPick={() => setPicking(hit.job)}
                      />
                    );
                  case "provider":
                    return (
                      <ProviderHitRow
                        key={hit.id}
                        hit={hit}
                        terms={terms}
                        onJump={() => onJump({ kind: "provider", providerId: hit.provider.id })}
                      />
                    );
                  case "allowlist":
                    return (
                      <AllowlistHitRow
                        key={hit.id}
                        hit={hit}
                        terms={terms}
                        onJump={() => onJump({ kind: "allowlist", modelKind: hit.modelKind })}
                      />
                    );
                  case "panel":
                    return (
                      <PanelHitRow
                        key={hit.id}
                        hit={hit}
                        terms={terms}
                        onJump={() => onJump({ kind: "panel", section: hit.section, panel: hit.panel })}
                      />
                    );
                }
              })}
            </Group>
          ))}
          </Groups>
        </div>
      )}

      {picking ? <ModelPicker job={picking} onClose={() => setPicking(null)} /> : null}
    </>
  );
}

function FieldHitRow({
  hit,
  sectionLabel,
  terms,
  onJump,
}: {
  hit: FieldHit<ConfigField>;
  sectionLabel: string;
  terms: string[];
  onJump: (target: JumpTarget) => void;
}) {
  const { values, engines, providers, dnsProviders, contentHost, setValue } = useSettingsForm();
  const f = hit.field;

  // Dynamic hints matching SearchSettings and HttpsSettings.
  let dynamicHint: string | undefined;
  if (f.key === "search.engine") {
    const engine = values["search.engine"] || engines[0]?.id || "";
    dynamicHint = engines.find((e) => e.id === engine)?.description || undefined;
  } else if (f.key === "caddy.dns_provider") {
    const provider = values["caddy.dns_provider"] || "";
    dynamicHint =
      dnsProviders.find((d) => d.id === provider)?.description ||
      t("With a DNS provider, Let's Encrypt needs no inbound connection, and the content domain gets one wildcard certificate.");
  }

  const placeholder = f.key === "content.host" ? contentHost || "content.example.com" : undefined;

  const inactiveTip =
    hit.inactive && hit.owner
      ? hit.owner.kind === "search"
        ? t("Shown on Search when {{name}} is picked as the engine.", { name: hit.owner.name })
        : t("Shown on HTTPS when {{name}} is picked as the DNS provider.", { name: hit.owner.name })
      : "";

  const jumpTarget: JumpTarget = {
    kind: "field",
    section: hit.section,
    key: hit.inactive
      ? hit.owner?.kind === "search"
        ? "search.engine"
        : "caddy.dns_provider"
      : f.key,
    providerId: hit.owner?.kind === "provider" ? hit.owner.id : undefined,
  };

  return (
    <FieldRow
      field={f}
      value={values[f.key] ?? ""}
      engines={engines}
      providers={providers}
      dns={dnsProviders}
      placeholder={placeholder}
      hint={dynamicHint}
      onChange={(v) => setValue(f.key, v)}
      renderLabel={(name) => (
        <>
          {hit.owner ? (
            <>
              <span className="font-normal text-ink-3">
                <Highlight text={hit.owner.name} terms={terms} />
              </span>
              <span aria-hidden className="font-normal text-ink-3">
                ·
              </span>
            </>
          ) : null}
          <Highlight text={name} terms={terms} />
          {hit.inactive && inactiveTip ? (
            <Tip content={inactiveTip}>
              <span className="rounded-xs bg-well px-1.5 py-0.5 text-micro leading-4 font-normal text-ink-3">{t("inactive")}</span>
            </Tip>
          ) : null}
        </>
      )}
      renderHint={(note) => (
        <>
          {note ? (
            <div>
              <Highlight text={note} terms={terms} />
            </div>
          ) : null}
          <div className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-micro leading-4 text-ink-3">
            {hit.groupTitle && hit.groupTitle !== sectionLabel ? <span>{hit.groupTitle}</span> : null}
            <code className="font-mono">
              <Highlight text={f.key} terms={terms} />
            </code>
          </div>
        </>
      )}
      meta={
        <Tip content={t("Show in {{section}}", { section: sectionLabel })}>
          <button
            type="button"
            aria-label={t("Show in {{section}}", { section: sectionLabel })}
            onClick={() => onJump(jumpTarget)}
            className="flex h-6 w-6 items-center justify-center rounded-xs text-ink-3 transition-colors duration-[160ms] ease-quiet hover:bg-well hover:text-ink"
          >
            <ArrowUpRight size={13} />
          </button>
        </Tip>
      }
    />
  );
}

function JobHitRow({ hit, terms, onPick }: { hit: JobHit<ConfigField>; terms: string[]; onPick: () => void }) {
  const { job, field } = hit;
  return (
    <button
      type="button"
      data-hit-action
      aria-haspopup="dialog"
      onClick={onPick}
      className="grid w-full gap-x-8 gap-y-2 px-5 py-4 text-left transition-colors duration-[160ms] ease-quiet hover:bg-well @2xl/page:grid-cols-[minmax(0,1fr)_minmax(0,340px)] @2xl/page:items-center"
    >
      <div className="min-w-0">
        <div className="inline-flex flex-wrap items-center gap-x-2 gap-y-1 text-row leading-5 font-medium text-ink">
          <span className="font-normal text-ink-3">{t("Jobs")}</span>
          <span aria-hidden className="font-normal text-ink-3">
            ·
          </span>
          <Highlight text={hit.label} terms={terms} />
          {field ? <SourceChips field={field} /> : null}
        </div>
        <p className="mt-0.5 text-meta leading-[18px] text-ink-2">
          <Highlight text={hit.hint} terms={terms} />
        </p>
        <code className="mt-1 block font-mono text-micro leading-4 text-ink-3">
          <Highlight text={job.key} terms={terms} />
        </code>
      </div>
      <div className="flex min-w-0 items-center justify-between gap-2 rounded-control bg-canvas px-3 py-2 shadow-card @2xl/page:w-full">
        <span className="min-w-0 flex-1">
          <span className={`block truncate text-small leading-5 ${job.model ? "font-mono text-ink" : "text-ink-3"}`}>
            {job.model ? <Highlight text={job.model} terms={terms} /> : t(job.idle)}
          </span>
          {job.inherited ? (
            <span className="block truncate text-micro leading-4 text-ink-3">{t("from {{job}}", { job: t(jobName(job.inherited)) })}</span>
          ) : null}
        </span>
        <ChevronsUpDown size={14} className="shrink-0 text-ink-3" />
      </div>
    </button>
  );
}

function ProviderHitRow({ hit, terms, onJump }: { hit: ProviderHit<Provider>; terms: string[]; onJump: () => void }) {
  const p = hit.provider;
  return (
    <button
      type="button"
      data-hit-action
      onClick={onJump}
      className="flex w-full items-center gap-3 px-5 py-3.5 text-left transition-colors duration-[160ms] ease-quiet hover:bg-well"
    >
      <ProviderMark id={p.id} name={p.name} />
      <span className="min-w-0 flex-1">
        <span className="block truncate text-row leading-5 font-medium text-ink">
          <Highlight text={p.name} terms={terms} />
        </span>
        {p.description ? (
          <span className="block truncate text-meta leading-[18px] text-ink-2">
            <Highlight text={p.description} terms={terms} />
          </span>
        ) : null}
      </span>
      <Status ok={hit.ready} />
      <ArrowRight size={14} className="shrink-0 text-ink-3" />
    </button>
  );
}

function AllowlistHitRow({ hit, terms, onJump }: { hit: AllowlistHit; terms: string[]; onJump: () => void }) {
  return (
    <button
      type="button"
      data-hit-action
      onClick={onJump}
      className="flex w-full items-center gap-4 px-5 py-3.5 text-left transition-colors duration-[160ms] ease-quiet hover:bg-well"
    >
      <span className="min-w-0 flex-1">
        <span className="flex items-center gap-2 text-row leading-5 font-medium text-ink">
          <Highlight text={hit.label} terms={terms} />
          <Count n={hit.totalModels} />
        </span>
        <span className="mt-0.5 block text-meta leading-[18px] text-ink-2">
          <Highlight text={hit.hint} terms={terms} />
        </span>
        {hit.matchedModels.length > 0 ? (
          <span className="mt-2 flex flex-wrap gap-1.5">
            {hit.matchedModels.map((id) => (
              <code key={id} className="rounded-xs bg-well px-1.5 py-0.5 font-mono text-micro leading-4 text-ink-2">
                <Highlight text={id} terms={terms} />
              </code>
            ))}
          </span>
        ) : null}
      </span>
      <ArrowRight size={14} className="shrink-0 text-ink-3" />
    </button>
  );
}

function PanelHitRow({ hit, terms, onJump }: { hit: PanelHit; terms: string[]; onJump: () => void }) {
  return (
    <button
      type="button"
      data-hit-action
      onClick={onJump}
      className="flex w-full items-center gap-4 px-5 py-3.5 text-left transition-colors duration-[160ms] ease-quiet hover:bg-well"
    >
      <span className="min-w-0 flex-1">
        <span className="block text-row leading-5 font-medium text-ink">
          <Highlight text={hit.label} terms={terms} />
        </span>
        <span className="mt-0.5 block text-meta leading-[18px] text-ink-2">
          <Highlight text={hit.hint} terms={terms} />
        </span>
        {hit.detail ? (
          <code className="mt-1 block truncate font-mono text-micro leading-4 text-ink-3">
            <Highlight text={hit.detail} terms={terms} />
          </code>
        ) : null}
      </span>
      <ArrowRight size={14} className="shrink-0 text-ink-3" />
    </button>
  );
}
