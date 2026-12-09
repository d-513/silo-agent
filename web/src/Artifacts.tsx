import { useQuery } from "@connectrpc/connect-query";
import {
  AppWindow,
  BarChart3,
  Check,
  Columns3,
  Download,
  FileText,
  Globe,
  LayoutDashboard,
  List,
  MapPin,
  Package,
  Pin,
  PinOff,
  ScrollText,
  Search,
  Table2,
  Trash2,
  X,
} from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { ui } from "./api";
import { downloadArtifact, itemToBlock, latestOf, type Artifact, type ArtifactBlock, type ArtifactType, type ArtifactVersion } from "./Artifact";
import { artifactKey, type TabKey } from "./bot/layout";
import { items as listItems, num, obj, text } from "./dashboard/widgets";
import { fail } from "./errors";
import { ArmedButton } from "./Feedback";
import { extOf, kindLabel } from "./fileKind";
import { feedStamp, fmtBytes } from "./format";
import { UI, type ArtifactItem } from "./gen/silo/v1/ui_pb";
import { t } from "./i18n.ts";
import { layersOf, type Tone } from "./map/mapData";
import { patch, recheck, reload } from "./query";

type Filter = "all" | ArtifactType;

const mapDotTone: Record<Tone, string> = {
  ink: "bg-ink",
  cobalt: "bg-cobalt",
  vermilion: "bg-vermilion",
  emerald: "bg-emerald",
  muted: "bg-ink-3",
};

const barToneCycle = ["bg-ink", "bg-cobalt", "bg-emerald", "bg-vermilion", "bg-ink-3/55"];

function sourceName(item: ArtifactItem): string {
  switch (item.sourceKind) {
    case "automation":
      return item.sourceName || t("Automation");
    case "channel":
      return item.sourceName || t("Channel");
    case "subagent":
      return item.sourceName || t("Subagent");
    case "chat":
      return item.sourceName || t("Chat");
    default:
      return "";
  }
}

function widgetKindWord(kind: string): string {
  switch (kind) {
    case "map":
      return t("Map");
    case "chart":
      return t("Chart");
    case "table":
      return t("Table");
    case "compare":
      return t("Comparison");
    case "breakdown":
      return t("Breakdown");
    case "kv":
      return t("Summary");
    case "timeline":
      return t("Timeline");
    case "status":
      return t("Status");
    case "stat":
      return t("Metric");
    case "progress":
      return t("Progress");
    case "list":
      return t("List");
    default:
      return t("Widget");
  }
}

function cardKindWord(block: ArtifactBlock, v: ArtifactVersion): string {
  if (block.artifactType === "widget") return widgetKindWord(v.preview?.widget?.kind ?? "");
  if (block.artifactType === "app") return t("App");
  if (block.artifactType === "skill") return t("Skill");
  return kindLabel(v.name || block.path);
}

// Snapshot draws a lightweight, inviting preview of one artifact — never
// mounting WebGL or iframes in the gallery so browsing stays instant.
function Snapshot({ block, v }: { block: ArtifactBlock; v: ArtifactVersion }) {
  const w = v.preview?.widget;
  if (block.artifactType === "widget" && w) {
    const data = obj(w.dataJson);
    if (w.kind === "map") {
      const layers = layersOf(data);
      const count = layers.reduce((acc, l) => acc + (l.type === "points" || l.type === "arcs" ? l.items.length : l.type === "route" ? l.stops.length : 1), 0);
      return (
        <div className="relative flex h-full flex-col justify-between overflow-hidden bg-[radial-gradient(var(--color-line-strong)_1px,transparent_1px)] bg-[length:14px_14px] p-3.5">
          <div className="flex items-center gap-2">
            <span className="grid h-8 w-8 place-items-center rounded-full bg-cobalt-pale text-cobalt">
              <MapPin size={16} />
            </span>
            <div className="min-w-0">
              <p className="truncate text-small font-medium text-ink">
                {layers.length === 1 ? layers[0].name || t("Map") : t("{{n}} layers", { n: layers.length })}
              </p>
              {count > 0 ? <p className="text-meta text-ink-3">{t("{{n}} items", { n: count })}</p> : null}
            </div>
          </div>
          {layers.length > 0 ? (
            <div className="flex flex-wrap items-center gap-1.5">
              {layers.slice(0, 4).map((l, i) => (
                <span key={i} className="inline-flex max-w-[120px] items-center gap-1 rounded-full bg-surface/90 px-2 py-0.5 text-label text-ink-2 shadow-card">
                  <span className={`h-1.5 w-1.5 shrink-0 rounded-full ${mapDotTone[l.tone]}`} />
                  <span className="truncate">{l.name || widgetKindWord(l.type)}</span>
                </span>
              ))}
            </div>
          ) : null}
        </div>
      );
    }
    if (w.kind === "stat") {
      const val = text(data.value);
      const unit = text(data.unit);
      const cap = text(data.caption);
      return (
        <div className="flex h-full flex-col justify-center bg-well/45 px-4 py-3">
          <div className="flex items-baseline gap-1.5">
            <span className="truncate text-figure leading-none font-medium tracking-[-0.025em] text-ink tabular-nums">{val || "—"}</span>
            {unit ? <span className="text-small text-ink-3">{unit}</span> : null}
          </div>
          {cap ? <p className="mt-1.5 line-clamp-2 text-meta text-ink-2">{cap}</p> : null}
        </div>
      );
    }
    if (w.kind === "breakdown") {
      const rows = listItems(data.items)
        .map((r) => ({ label: text(r.label), value: Math.max(0, num(r.value) ?? 0) }))
        .filter((r) => r.label);
      const sum = rows.reduce((a, r) => a + r.value, 0) || 1;
      return (
        <div className="flex h-full flex-col justify-center gap-2.5 bg-well/45 px-4 py-3">
          <div className="flex h-2.5 w-full gap-[2px] overflow-hidden rounded-full bg-well">
            {rows.slice(0, 5).map((r, i) => (
              <div key={i} className={barToneCycle[i % barToneCycle.length]} style={{ width: `${(r.value / sum) * 100}%` }} />
            ))}
          </div>
          <div className="flex flex-wrap gap-x-3 gap-y-1 text-label text-ink-2">
            {rows.slice(0, 3).map((r, i) => (
              <span key={i} className="inline-flex items-center gap-1.5 truncate">
                <span className={`h-1.5 w-1.5 shrink-0 rounded-full ${barToneCycle[i % barToneCycle.length]}`} />
                <span className="truncate">{r.label}</span>
              </span>
            ))}
          </div>
        </div>
      );
    }
    if (w.kind === "compare") {
      const opts = listItems(data.options).slice(0, 3);
      return (
        <div className="flex h-full flex-col justify-center gap-2 bg-well/45 px-4 py-3">
          <div className="flex items-center gap-1.5 text-label text-ink-3">
            <Columns3 size={13} />
            <span>{t("Comparison")}</span>
          </div>
          <div className="flex flex-wrap gap-1.5">
            {opts.map((o, i) => (
              <span
                key={i}
                className={`max-w-[130px] truncate rounded-control px-2 py-1 text-meta font-medium ${
                  o.highlight === true ? "bg-cobalt-pale text-cobalt" : "bg-surface text-ink shadow-card"
                }`}
              >
                {text(o.name)}
              </span>
            ))}
          </div>
        </div>
      );
    }
    if (w.kind === "kv") {
      const flat = listItems(data.items);
      const secs = listItems(data.sections);
      const rows = (flat.length ? flat : listItems(secs[0]?.items)).slice(0, 3);
      return (
        <div className="flex h-full flex-col justify-center gap-1 bg-well/45 px-4 py-3">
          {rows.map((r, i) => (
            <div key={i} className="flex items-baseline justify-between gap-2 text-meta">
              <span className="truncate text-ink-3">{text(r.label)}</span>
              <span className="truncate font-medium text-ink">{text(r.value)}</span>
            </div>
          ))}
        </div>
      );
    }
    const Icon = w.kind === "chart" ? BarChart3 : w.kind === "table" ? Table2 : w.kind === "list" ? List : LayoutDashboard;
    return (
      <div className="flex h-full items-center gap-3 bg-well/45 px-4 py-3">
        <span className="grid h-9 w-9 shrink-0 place-items-center rounded-sm bg-surface text-ink-2 shadow-card">
          <Icon size={17} />
        </span>
        <div className="min-w-0">
          <p className="truncate text-small font-medium text-ink">{widgetKindWord(w.kind)}</p>
          {w.source ? <p className="truncate text-meta text-ink-3">{w.source}</p> : null}
        </div>
      </div>
    );
  }

  if (block.artifactType === "app") {
    return (
      <div className="flex h-full items-center justify-between gap-3 bg-well/55 px-4 py-3">
        <div className="flex min-w-0 items-center gap-3">
          <span className="grid h-9 w-9 shrink-0 place-items-center rounded-sm bg-surface text-ink shadow-card">
            <AppWindow size={18} />
          </span>
          <div className="min-w-0">
            <p className="truncate text-small font-medium text-ink">{t("Interactive app")}</p>
            {v.network ? (
              <span className="mt-0.5 inline-flex items-center gap-1 text-label text-ink-3">
                <Globe size={11} />
                {t("Network")}
              </span>
            ) : null}
          </div>
        </div>
      </div>
    );
  }

  if (block.artifactType === "skill") {
    const saved = block.saved === v.n;
    return (
      <div className="flex h-full flex-col justify-between bg-well/45 px-4 py-3">
        <div className="flex items-center justify-between gap-2">
          <span className="grid h-7 w-7 place-items-center rounded-sm bg-surface text-ink-2 shadow-card">
            <ScrollText size={14} />
          </span>
          {saved ? (
            <span className="inline-flex items-center gap-1 rounded-full bg-surface px-2 py-0.5 text-label font-medium text-emerald shadow-card">
              <Check size={11} strokeWidth={2.5} />
              {t("Saved")}
            </span>
          ) : null}
        </div>
        {v.preview?.text ? <p className="line-clamp-2 text-meta leading-[18px] text-ink-2">{v.preview.text}</p> : null}
      </div>
    );
  }

  if (v.preview?.image) {
    return (
      <div className="h-full w-full overflow-hidden bg-well">
        <img src={v.preview.image} alt="" className="h-full w-full object-cover object-top transition-transform duration-[260ms] ease-quiet group-hover:scale-[1.02]" />
      </div>
    );
  }

  if (v.preview?.text) {
    return (
      <div className="relative h-full overflow-hidden bg-well/45 px-4 py-3">
        <p className="line-clamp-4 text-meta leading-[18px] whitespace-pre-wrap break-words text-ink-2">{v.preview.text}</p>
        <div aria-hidden className="pointer-events-none absolute inset-x-0 bottom-0 h-7 bg-gradient-to-t from-surface/90 to-transparent" />
      </div>
    );
  }

  const ext = extOf(v.name || block.path).toUpperCase().slice(0, 4);
  const pdf = ext === "PDF";
  return (
    <div className="flex h-full items-center gap-3 bg-well/45 px-4 py-3">
      <span
        className={`grid h-10 w-10 shrink-0 place-items-center rounded-sm text-label font-semibold ${
          pdf ? "bg-vermilion-pale text-vermilion" : "bg-surface text-ink-2 shadow-card"
        }`}
      >
        {ext || <FileText size={18} />}
      </span>
      <div className="min-w-0">
        <p className="truncate text-small font-medium text-ink">{kindLabel(v.name || block.path)}</p>
        {v.size ? <p className="text-meta text-ink-3">{fmtBytes(v.size)}</p> : null}
      </div>
    </div>
  );
}

// ArtifactsPane is the browsable gallery of everything this Bot has handed
// over: lightweight visual snapshots that open in their own tab on click, with
// search, type filters, and one-click pinning.
export function ArtifactsPane({
  botId,
  pinnedTabs = [],
  onTogglePin,
  onInspectArtifact,
  onError,
}: {
  botId: string;
  pinnedTabs?: readonly TabKey[];
  onTogglePin?: (k: TabKey) => void;
  onInspectArtifact: (a: Artifact) => void;
  onSaveSkill?: (a: Artifact) => void;
  onError: (s: string) => void;
}) {
  const q = useQuery(UI.method.listArtifacts, { botId });
  const items = q.data?.artifacts ?? null;
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<Filter>("all");

  useEffect(() => {
    void recheck(UI.method.listArtifacts, { botId });
  }, [botId]);
  useEffect(() => {
    if (q.error) onError(fail(q.error));
  }, [q.error, onError]);

  const entries = useMemo(() => {
    if (!items) return [];
    return items.map((item) => {
      const block = itemToBlock(item);
      const v = latestOf(block.versions);
      return { item, block, v, source: sourceName(item), kindWord: cardKindWord(block, v) };
    });
  }, [items]);

  const types = useMemo(() => {
    const present = new Set<ArtifactType>(entries.map((e) => e.block.artifactType));
    return (["widget", "app", "file", "skill"] as ArtifactType[]).filter((k) => present.has(k));
  }, [entries]);

  const filtered = useMemo(() => {
    const needle = query.trim().toLowerCase();
    return entries.filter((e) => {
      if (filter !== "all" && e.block.artifactType !== filter) return false;
      if (!needle) return true;
      return (
        e.block.title.toLowerCase().includes(needle) ||
        e.kindWord.toLowerCase().includes(needle) ||
        e.source.toLowerCase().includes(needle)
      );
    });
  }, [entries, filter, query]);

  async function remove(id: string) {
    onError("");
    try {
      await ui.deleteArtifact({ botId, id });
      patch(UI.method.listArtifacts, { botId }, (r) => ({ ...r, artifacts: r.artifacts.filter((a) => a.id !== id) }));
      void reload(UI.method.listArtifactShares, { botId });
    } catch (e) {
      onError(fail(e));
    }
  }

  const filterLabel = (f: Filter) => {
    switch (f) {
      case "all":
        return t("All");
      case "widget":
        return t("Widgets");
      case "app":
        return t("Apps");
      case "file":
        return t("Files");
      case "skill":
        return t("Skills");
    }
  };

  return (
    <div className="silo-page max-w-[1040px]">
      <div className="mb-4 flex flex-wrap items-baseline justify-between gap-2">
        <div className="flex items-baseline gap-2.5">
          <h2 className="text-title">{t("Artifacts")}</h2>
          {items && items.length > 0 ? <span className="text-meta text-ink-3 tabular-nums">{items.length}</span> : null}
        </div>
      </div>

      {items && items.length > 0 ? (
        <div className="mb-5 flex flex-wrap items-center gap-2">
          <div className="relative min-w-[200px] flex-1 max-w-[340px]">
            <Search size={14} className="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-ink-3" />
            <input
              type="search"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder={t("Search artifacts")}
              className="h-8 w-full rounded-control bg-surface pr-7 pl-8 text-small text-ink shadow-card placeholder:text-ink-3 focus:outline-none focus:ring-1 focus:ring-cobalt"
            />
            {query ? (
              <button
                type="button"
                onClick={() => setQuery("")}
                aria-label={t("Clear")}
                className="absolute top-1/2 right-1.5 grid h-5 w-5 -translate-y-1/2 place-items-center rounded-sm text-ink-3 hover:text-ink"
              >
                <X size={12} />
              </button>
            ) : null}
          </div>
          {types.length > 1 ? (
            <div className="flex flex-wrap items-center gap-1">
              {(["all", ...types] as Filter[]).map((f) => (
                <button
                  key={f}
                  type="button"
                  onClick={() => setFilter(f)}
                  aria-pressed={filter === f}
                  className={`h-8 rounded-control px-2.5 text-meta font-medium transition-colors duration-[160ms] ${
                    filter === f ? "bg-ink text-on-ink" : "bg-surface text-ink-2 shadow-card hover:bg-well hover:text-ink"
                  }`}
                >
                  {filterLabel(f)}
                </button>
              ))}
            </div>
          ) : null}
        </div>
      ) : null}

      {items === null ? (
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          {[0, 1, 2].map((i) => (
            <div key={i} className="skeleton h-[184px] rounded-card" />
          ))}
        </div>
      ) : items.length === 0 ? (
        <div className="flex flex-col items-center gap-2 rounded-card bg-well px-5 py-10 text-center">
          <Package size={22} className="text-ink-3" />
          <p className="text-row font-medium text-ink">{t("No artifacts yet.")}</p>
          <p className="max-w-sm text-meta text-ink-3">{t("Files, widgets, apps, and skills this Bot creates will appear here.")}</p>
        </div>
      ) : filtered.length === 0 ? (
        <div className="rounded-card bg-well px-5 py-8 text-center">
          <p className="text-small text-ink-2">{t("No matching artifacts.")}</p>
        </div>
      ) : (
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          {filtered.map(({ item, block, v, source, kindWord }) => {
            const a: Artifact = { ...block, version: v.n };
            const tabKey = artifactKey(item.id);
            const isPinned = pinnedTabs.includes(tabKey);
            const stamp = feedStamp(item.updatedAt || item.createdAt);
            const metaParts = [kindWord, stamp, source].filter(Boolean);
            return (
              <div
                key={item.id}
                className="group relative flex flex-col overflow-hidden rounded-card bg-surface shadow-card transition-[box-shadow,transform] duration-[180ms] ease-quiet hover:-translate-y-0.5 hover:shadow-float"
              >
                <button
                  type="button"
                  onClick={() => onInspectArtifact(a)}
                  className="flex flex-1 flex-col text-left focus:outline-none focus-visible:ring-2 focus-visible:ring-cobalt"
                >
                  <div className="h-[116px] w-full overflow-hidden border-b border-line">
                    <Snapshot block={block} v={v} />
                  </div>
                  <div className="flex flex-1 flex-col justify-between gap-1 px-3.5 py-3">
                    <div className="flex items-center gap-2">
                      <span className="min-w-0 flex-1 truncate text-row leading-5 font-medium text-ink">{block.title}</span>
                      {block.versions.length > 1 ? (
                        <span className="shrink-0 rounded-xs bg-well px-1.5 py-0.5 text-micro font-medium text-ink-2">
                          v{v.n}
                        </span>
                      ) : null}
                    </div>
                    <p className="truncate text-meta leading-[18px] text-ink-3">{metaParts.join(" · ")}</p>
                  </div>
                </button>
                <div
                  className={`absolute top-2 right-2 flex items-center gap-0.5 rounded-control bg-surface/90 p-0.5 shadow-float backdrop-blur-xs transition-opacity duration-[160ms] ${
                    isPinned ? "opacity-100" : "opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 [@media(hover:none)]:opacity-100"
                  }`}
                >
                  {onTogglePin ? (
                    <button
                      type="button"
                      onClick={(e) => {
                        e.stopPropagation();
                        onTogglePin(tabKey);
                      }}
                      title={isPinned ? t("Unpin from the tab bar") : t("Pin to the tab bar")}
                      aria-label={isPinned ? t("Unpin from the tab bar") : t("Pin to the tab bar")}
                      aria-pressed={isPinned}
                      className={`grid h-7 w-7 place-items-center rounded-sm transition-colors duration-[160ms] hover:bg-well ${
                        isPinned ? "text-cobalt" : "text-ink-2 hover:text-ink"
                      }`}
                    >
                      {isPinned ? <PinOff size={13} /> : <Pin size={13} />}
                    </button>
                  ) : null}
                  <button
                    type="button"
                    onClick={(e) => {
                      e.stopPropagation();
                      void downloadArtifact(botId, a).then((err) => err && onError(err));
                    }}
                    title={t("Download")}
                    aria-label={t("Download")}
                    className="grid h-7 w-7 place-items-center rounded-sm text-ink-2 transition-colors duration-[160ms] hover:bg-well hover:text-ink"
                  >
                    <Download size={13} />
                  </button>
                  <ArmedButton kind="ghost" size="sm" iconOnly title={t("Delete artifact")} icon={<Trash2 size={13} />} onConfirm={() => void remove(item.id)}>
                    {t("Delete")}
                  </ArmedButton>
                </div>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}
