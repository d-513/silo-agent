import { AppWindow, ArrowUp, ArrowUpRight, Check, LayoutDashboard, ChevronLeft, ChevronRight, Download, Globe, History, Link2, MapPin, Play, ScrollText, Trash2 } from "lucide-react";
import { useEffect, useState } from "react";
import { ui } from "./api";
import { btnClass } from "./Btn";
import { fail } from "./errors";
import { ArmedButton, CopyButton, useArmed } from "./Feedback";
import { extOf, kindLabel } from "./fileKind";
import { Body } from "./dashboard/kinds";
import { obj } from "./dashboard/widgets";
import type { ArtifactBlock, ArtifactType, ArtifactVersion } from "./fold";
import { shownOf } from "./fold/lifecycle";
import { fmtBytes } from "./format";
import type { ArtifactItem } from "./gen/silo/v1/ui_pb";
import { t } from "./i18n.ts";
import { Tip } from "./Tip";

export type { ArtifactBlock, ArtifactType, ArtifactVersion } from "./fold";

// What opens an artifact: its card, and the version the card shows.
export type Artifact = Omit<ArtifactBlock, "key" | "type"> & { version: number };

export function latestOf(versions: ArtifactVersion[]): ArtifactVersion {
  return versions[versions.length - 1];
}

export function versionOf(a: Pick<Artifact, "versions">, n: number): ArtifactVersion {
  return a.versions.find((v) => v.n === n) ?? latestOf(a.versions);
}

// itemToBlock turns a listed ArtifactItem into the card block the thread and
// inspector use.
export function itemToBlock(item: ArtifactItem): ArtifactBlock {
  const kind: ArtifactType = item.type === "app" ? "app" : item.type === "skill" ? "skill" : item.type === "widget" ? "widget" : "file";
  const versions: ArtifactVersion[] = item.versions.map((v) => ({
    n: v.n,
    name: v.name,
    kind: v.kind || (kind === "file" ? "file" : "tree"),
    size: Number(v.size) || undefined,
    pinned: v.pinned && !v.gone,
    network: v.network,
    entry: v.entry || undefined,
    runId: v.runId || undefined,
    preview:
      v.previewText || v.previewImage || v.previewWidget
        ? { text: v.previewText || undefined, image: v.previewImage || undefined, more: v.previewMore, widget: widgetOf(v.previewWidget) }
        : undefined,
  }));
  return {
    key: `artifact-${item.id}`,
    type: "artifact",
    artifactId: item.id,
    artifactType: kind,
    title: item.title || versions[versions.length - 1]?.name || item.path,
    path: item.path,
    versions,
    saved: item.saved > 0 ? item.saved : undefined,
    runId: versions[versions.length - 1]?.runId,
  };
}

function widgetOf(json: string) {
  if (!json) return undefined;
  try {
    return shownOf(JSON.parse(json));
  } catch {
    return undefined;
  }
}

// A card from before versions has no id the server knows.
export const isLegacy = (artifactId: string) => artifactId.startsWith("path:");

export function downloadURL(botId: string, artifactId: string, n: number): string {
  const q = new URLSearchParams({ bot_id: botId, artifact_id: artifactId, v: String(n) });
  return `/artifacts/download?${q}`;
}

function downloadName(a: Artifact, v: ArtifactVersion) {
  const base = v.name || a.path.split("/").filter(Boolean).pop() || "artifact";
  return v.kind === "tree" ? `${base}.zip` : base;
}

export async function downloadArtifact(botId: string, a: Artifact): Promise<string> {
  const v = versionOf(a, a.version);
  try {
    const r = await fetch(downloadURL(botId, a.artifactId, v.n), { credentials: "include" });
    if (!r.ok) throw new Error((await r.text()).trim() || t("Download failed ({{status}})", { status: r.status }));
    const href = URL.createObjectURL(await r.blob());
    const el = document.createElement("a");
    el.href = href;
    el.download = downloadName(a, v);
    document.body.appendChild(el);
    el.click();
    el.remove();
    URL.revokeObjectURL(href);
    return "";
  } catch (e) {
    return e instanceof Error ? e.message : String(e);
  }
}

// Compact inline type mark for cards: restrained so the card reads like an
// editorial exhibit embedded in the conversation, not a chunky file row.
export function TypeBadge({ name, kind, widgetKind }: { name: string; kind?: ArtifactType; widgetKind?: string }) {
  if (kind === "widget") {
    return (
      <span className={`flex h-6 w-6 shrink-0 items-center justify-center rounded-sm ${widgetKind === "map" ? "bg-cobalt-pale text-cobalt" : "bg-well text-ink-2"}`}>
        {widgetKind === "map" ? <MapPin size={13.5} /> : <LayoutDashboard size={13.5} />}
      </span>
    );
  }
  if (kind === "skill" || kind === "app") {
    return (
      <span className="flex h-6 w-6 shrink-0 items-center justify-center rounded-sm bg-well text-ink-2">
        {kind === "skill" ? <ScrollText size={13.5} /> : <AppWindow size={13.5} />}
      </span>
    );
  }
  const ext = extOf(name).toUpperCase().slice(0, 4) || "FILE";
  const pdf = ext === "PDF";
  return (
    <span
      className={`flex h-6 min-w-6 shrink-0 items-center justify-center rounded-sm px-1.5 text-micro leading-none font-semibold tracking-[0.03em] ${
        pdf ? "bg-vermilion-pale text-vermilion" : "bg-well text-ink-2"
      }`}
    >
      {ext}
    </span>
  );
}

const CODE_EXTS = new Set(["js", "mjs", "cjs", "ts", "tsx", "jsx", "py", "go", "rs", "c", "h", "cpp", "java", "rb", "php", "sh", "bash", "zsh", "sql", "json", "yaml", "yml", "toml", "xml", "css", "scss", "html", "htm"]);

const iconBtn =
  "flex h-7 w-7 shrink-0 items-center justify-center rounded-sm text-ink-2 transition-[background-color,color,transform] duration-[160ms] ease-quiet hover:bg-well hover:text-ink active:scale-[.94] active:duration-[70ms] disabled:pointer-events-none disabled:opacity-35";

// VersionSwitch steps through a card's versions: ‹ v2 of 3 ›.
export function VersionSwitch({ versions, n, onPick, hatch }: { versions: ArtifactVersion[]; n: number; onPick: (n: number) => void; hatch?: boolean }) {
  if (versions.length < 2) return null;
  const at = Math.max(0, versions.findIndex((v) => v.n === n));
  const btn = hatch
    ? "flex h-7 w-7 items-center justify-center rounded-sm text-on-hatch/70 hover:bg-on-hatch/10 hover:text-on-hatch disabled:opacity-30"
    : "flex h-7 w-7 items-center justify-center rounded-sm text-ink-2 hover:bg-well hover:text-ink disabled:opacity-30";
  return (
    <span className={`flex shrink-0 items-center font-mono text-label ${hatch ? "text-on-hatch/70" : "text-ink-3"}`}>
      <button type="button" className={btn} disabled={at === 0} onClick={() => onPick(versions[at - 1].n)} title={t("Older version")} aria-label={t("Older version")}>
        <ChevronLeft size={14} />
      </button>
      <span className="min-w-[3.25rem] text-center">{t("v{{n}} of {{total}}", { n: versions[at].n, total: versions.length })}</span>
      <button type="button" className={btn} disabled={at === versions.length - 1} onClick={() => onPick(versions[at + 1].n)} title={t("Newer version")} aria-label={t("Newer version")}>
        <ChevronRight size={14} />
      </button>
    </span>
  );
}

// The subtitle under a card's title: what it is, how big, which version.
function subtitle(a: Artifact, v: ArtifactVersion): string {
  const parts: string[] = [];
  if (a.artifactType === "skill") parts.push(a.saved === v.n ? t("Skill \u00b7 saved to your skills") : t("Skill"));
  else if (a.artifactType === "app") parts.push(t("App"));
  else if (a.artifactType === "widget") parts.push([t("Widget"), v.preview?.widget?.source].filter(Boolean).join(" \u00b7 "));
  else parts.push(kindLabel(v.name || a.path));
  if (v.size && a.artifactType !== "widget") parts.push(fmtBytes(v.size));
  if (a.versions.length < 2 && v.n > 1) parts.push(`v${v.n}`);
  return parts.join(" \u00b7 ");
}

// useShownVersion is the version a card shows: the newest until the human
// steps to an older one; stepping back to the newest resumes following updates.
function useShownVersion(versions: ArtifactVersion[]) {
  const latest = latestOf(versions).n;
  const [picked, setPicked] = useState<number | null>(null);
  const n = picked ?? latest;
  const pick = (next: number) => setPicked(next === latest ? null : next);
  return [n, pick] as const;
}

export function ArtifactCard({
  botId,
  block,
  autoRun,
  onOpen,
  onSave,
  onDelete,
}: {
  botId: string;
  block: ArtifactBlock;
  // The newest app in the thread runs without a click.
  autoRun?: boolean;
  onOpen: (a: Artifact) => void;
  onSave?: (a: Artifact) => void;
  onDelete?: () => void;
}) {
  const [n, setN] = useShownVersion(block.versions);
  const v = versionOf(block, n);
  const a: Artifact = { ...block, version: v.n };
  const [err, setErr] = useState("");
  const [sharing, setSharing] = useState(false);
  if (block.artifactType === "app") return <AppCard botId={botId} a={a} v={v} autoRun={autoRun} onPick={setN} onOpen={onOpen} onDelete={onDelete} />;

  const skill = block.artifactType === "skill";
  const saved = skill && block.saved === v.n;
  const legacy = isLegacy(block.artifactId);
  const sub = subtitle(a, v);
  const hasBody = !!(v.preview?.widget || v.preview?.image || v.preview?.text);
  const reveal = sharing
    ? "opacity-100"
    : "opacity-0 transition-opacity duration-[160ms] group-hover:opacity-100 group-focus-within:opacity-100 [@media(hover:none)]:opacity-100";
  return (
    <div
      data-artifact-id={block.artifactId}
      className="group my-0.5 w-full overflow-hidden rounded-card bg-surface ring-1 ring-line/70 shadow-card transition-[box-shadow,ring-color] duration-[180ms] ease-quiet hover:shadow-float"
    >
      <div className="flex items-center gap-2.5 px-3.5 py-2.5">
        <button type="button" className="flex min-w-0 flex-1 items-center gap-2.5 text-left" onClick={() => onOpen(a)} disabled={legacy}>
          <TypeBadge name={v.name || block.path} kind={block.artifactType} widgetKind={v.preview?.widget?.kind} />
          <span className="flex min-w-0 flex-1 items-baseline gap-2">
            <span className="min-w-0 truncate text-small leading-5 font-medium text-ink">{block.title}</span>
            {sub ? <span className="hidden shrink-0 truncate text-meta leading-[18px] text-ink-3 sm:inline">{sub}</span> : null}
            <LiveNote v={v} />
          </span>
        </button>
        <VersionSwitch versions={block.versions} n={v.n} onPick={setN} />
        <span className={`flex shrink-0 items-center gap-0.5 ${reveal}`}>
          {!skill && !legacy ? <ShareButton on={sharing} onToggle={() => setSharing((x) => !x)} /> : null}
          <button
            type="button"
            className={iconBtn}
            title={t("Download")}
            aria-label={t("Download")}
            disabled={legacy}
            onClick={(e) => {
              e.stopPropagation();
              void downloadArtifact(botId, a).then(setErr);
            }}
          >
            <Download size={14.5} />
          </button>
          {onDelete ? (
            <ArmedButton kind="ghost" size="sm" iconOnly title={t("Delete artifact")} icon={<Trash2 size={13.5} />} onConfirm={onDelete}>
              {t("Delete")}
            </ArmedButton>
          ) : null}
        </span>
        {skill && !saved && onSave && !legacy ? (
          <button type="button" className={btnClass("primary", "", "sm")} onClick={() => onSave(a)}>
            {t("Save skill")}
          </button>
        ) : null}
        {saved ? (
          <span className="pop flex h-7 w-7 shrink-0 items-center justify-center text-emerald" title={t("Saved")}>
            <Check size={16} strokeWidth={2.25} />
          </span>
        ) : null}
        {!legacy ? (
          <button
            type="button"
            className={`${iconBtn} text-ink-3 group-hover:text-ink`}
            title={t("Open")}
            aria-label={t("Open")}
            onClick={() => onOpen(a)}
          >
            <ArrowUpRight size={15} />
          </button>
        ) : null}
      </div>
      {hasBody ? (
        <div className="border-t border-line/80">
          {v.preview?.widget ? (
            <div className="@container min-w-0 px-3.5 py-3">
              <Body w={{ ...v.preview.widget, title: block.title }} data={obj(v.preview.widget.dataJson)} acts={[]} onExpand={legacy ? undefined : () => onOpen(a)} />
            </div>
          ) : (
            <button type="button" className="block w-full text-left" onClick={() => onOpen(a)} disabled={legacy}>
              <Preview v={v} name={v.name || block.path} skill={skill} />
            </button>
          )}
        </div>
      ) : null}
      {sharing ? <SharePanel botId={botId} artifactId={a.artifactId} n={v.n} /> : null}
      {err ? <p className="px-3.5 pb-2.5 text-meta text-vermilion">{err}</p> : null}
    </div>
  );
}

function Preview({ v, name, skill }: { v: ArtifactVersion; name: string; skill: boolean }) {
  const p = v.preview!;
  if (p.image) {
    return (
      <div className="flex max-h-72 justify-center overflow-hidden bg-well">
        <img src={p.image} alt="" className="max-h-72 w-full object-cover object-top" />
      </div>
    );
  }
  if (skill) return <p className="line-clamp-3 px-3.5 py-2.5 text-small leading-5 text-ink-2">{p.text}</p>;
  const isCode = CODE_EXTS.has(extOf(name).toLowerCase());
  return (
    <div className="relative max-h-36 overflow-hidden bg-well/40 px-3.5 py-2.5">
      <div className={`${isCode ? "font-mono text-label leading-[18px]" : "text-small leading-5"} whitespace-pre-wrap break-words text-ink-2`}>
        {p.text}
        {p.more ? "\n\u2026" : ""}
      </div>
      <div aria-hidden className="pointer-events-none absolute inset-x-0 bottom-0 h-7 bg-gradient-to-t from-surface/90 to-transparent" />
    </div>
  );
}

// LiveNote marks a version too large to keep: the card shows the live file.
function LiveNote({ v }: { v: ArtifactVersion }) {
  if (v.pinned) return null;
  return (
    <Tip content={<span className="text-meta">{t("This version was too large to keep ({{why}}), so the card shows the file as it is now.", { why: v.note || "" })}</span>}>
      <span className="rounded-xs bg-well px-1.5 text-micro font-medium text-ink-2">{t("live file")}</span>
    </Tip>
  );
}

// --- apps -------------------------------------------------------------------

export const APP_SANDBOX = "allow-scripts allow-forms allow-popups allow-modals allow-downloads allow-pointer-lock";

// AppFrame runs one app version: the owner's pass to it is minted on the
// content host, and the page there is sandboxed by its own headers too.
export function AppFrame({ botId, artifactId, n, title, className }: { botId: string; artifactId: string; n: number; title: string; className: string }) {
  const [url, setUrl] = useState("");
  const [err, setErr] = useState("");
  useEffect(() => {
    let dead = false;
    setUrl("");
    setErr("");
    ui.openArtifactApp({ botId, artifactId, version: n })
      .then((r) => !dead && setUrl(r.url))
      .catch((e) => !dead && setErr(fail(e)));
    return () => {
      dead = true;
    };
  }, [botId, artifactId, n]);
  if (err) return <div className={`flex items-center justify-center bg-well p-6 text-center text-small text-ink-2 ${className}`}>{err}</div>;
  if (!url) return <div className={`skeleton ${className}`} />;
  return <iframe key={url} src={url} title={title} sandbox={APP_SANDBOX} referrerPolicy="no-referrer" className={`block w-full border-0 bg-surface ${className}`} />;
}

function AppCard({
  botId,
  a,
  v,
  autoRun,
  onPick,
  onOpen,
  onDelete,
}: {
  botId: string;
  a: Artifact;
  v: ArtifactVersion;
  autoRun?: boolean;
  onPick: (n: number) => void;
  onOpen: (a: Artifact) => void;
  onDelete?: () => void;
}) {
  const [run, setRun] = useState(!!autoRun);
  const [err, setErr] = useState("");
  const [sharing, setSharing] = useState(false);
  const legacy = isLegacy(a.artifactId);
  const reveal = sharing
    ? "opacity-100"
    : "opacity-0 transition-opacity duration-[160ms] group-hover:opacity-100 group-focus-within:opacity-100 [@media(hover:none)]:opacity-100";
  return (
    <div data-artifact-id={a.artifactId} className="group my-0.5 w-full overflow-hidden rounded-card bg-surface ring-1 ring-line/70 shadow-card transition-shadow duration-[180ms] hover:shadow-float">
      <div className="flex items-center gap-2.5 px-3.5 py-2.5">
        <button type="button" className="flex min-w-0 flex-1 items-center gap-2.5 text-left" onClick={() => onOpen(a)} disabled={legacy}>
          <TypeBadge name={v.name} kind="app" />
          <span className="flex min-w-0 flex-1 items-baseline gap-2">
            <span className="min-w-0 truncate text-small leading-5 font-medium text-ink">{a.title}</span>
            {v.network ? (
              <Tip content={<span className="text-meta">{t("This app may load from and talk to the internet.")}</span>}>
                <span className="inline-flex shrink-0 items-center gap-1 rounded-xs bg-well px-1.5 text-micro font-medium text-ink-2">
                  <Globe size={10.5} />
                  {t("Network")}
                </span>
              </Tip>
            ) : null}
            <LiveNote v={v} />
          </span>
        </button>
        <VersionSwitch versions={a.versions} n={v.n} onPick={onPick} />
        <span className={`flex shrink-0 items-center gap-0.5 ${reveal}`}>
          {!legacy ? <ShareButton on={sharing} onToggle={() => setSharing((x) => !x)} /> : null}
          <button type="button" className={iconBtn} title={t("Download")} aria-label={t("Download")} disabled={legacy} onClick={() => void downloadArtifact(botId, a).then(setErr)}>
            <Download size={14.5} />
          </button>
          {onDelete ? (
            <ArmedButton kind="ghost" size="sm" iconOnly title={t("Delete artifact")} icon={<Trash2 size={13.5} />} onConfirm={onDelete}>
              {t("Delete")}
            </ArmedButton>
          ) : null}
        </span>
        {!legacy ? (
          <button type="button" className={`${iconBtn} text-ink-3 group-hover:text-ink`} title={t("Open")} aria-label={t("Open")} onClick={() => onOpen(a)}>
            <ArrowUpRight size={15} />
          </button>
        ) : null}
      </div>
      {sharing ? <SharePanel botId={botId} artifactId={a.artifactId} n={v.n} /> : null}
      {!v.pinned || legacy ? (
        <p className="border-t border-line px-4 py-6 text-center text-small text-ink-2">{t("This app was too large to keep, so it cannot run here. Download it instead.")}</p>
      ) : run ? (
        <AppFrame botId={botId} artifactId={a.artifactId} n={v.n} title={a.title} className="h-[420px] border-t border-line" />
      ) : (
        <button
          type="button"
          onClick={() => setRun(true)}
          className="flex h-36 w-full items-center justify-center gap-2 border-t border-line bg-well/60 text-small font-medium text-ink transition-colors duration-[160ms] hover:bg-well"
        >
          <Play size={14} />
          {t("Run app")}
        </button>
      )}
      {err ? <p className="px-3.5 py-2 text-meta text-vermilion">{err}</p> : null}
    </div>
  );
}

// --- shared links -----------------------------------------------------------

function ShareButton({ on, onToggle }: { on: boolean; onToggle: () => void }) {
  return (
    <button
      type="button"
      className={`${iconBtn} ${on ? "bg-well text-ink" : ""}`}
      title={t("Share a public link")}
      aria-label={t("Share a public link")}
      aria-pressed={on}
      onClick={(e) => {
        e.stopPropagation();
        onToggle();
      }}
    >
      <Link2 size={15} />
    </button>
  );
}

type Share = { id: string; url: string; version: number };

// SharePanel makes, shows and removes the public link to one version.
export function SharePanel({ botId, artifactId, n, hatch }: { botId: string; artifactId: string; n: number; hatch?: boolean }) {
  const [share, setShare] = useState<Share | null | undefined>(undefined);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  // No link can be made here: no content host, or the list did not load.
  const [blocked, setBlocked] = useState(false);
  const del = useArmed();
  useEffect(() => {
    let dead = false;
    setShare(undefined);
    setErr("");
    setBlocked(false);
    ui.listArtifactShares({ botId, artifactId })
      .then((r) => {
        if (dead) return;
        const s = r.shares.find((x) => x.version === n);
        setShare(s ? { id: s.id, url: s.url, version: s.version } : null);
        if (!r.available) {
          setBlocked(true);
          setErr(t("Public links require a content host (content.host) to be configured."));
        }
      })
      .catch((e) => {
        if (dead) return;
        setBlocked(true);
        setErr(fail(e));
      });
    return () => {
      dead = true;
    };
  }, [botId, artifactId, n]);
  const make = () => {
    if (busy) return;
    setBusy(true);
    setErr("");
    ui.shareArtifact({ botId, artifactId, version: n })
      .then((s) => setShare({ id: s.id, url: s.url, version: s.version }))
      .catch((e) => setErr(fail(e)))
      .finally(() => setBusy(false));
  };
  const remove = () =>
    del.fire(() => {
      if (!share) return;
      ui.deleteArtifactShare({ botId, id: share.id })
        .then(() => setShare(null))
        .catch((e) => setErr(fail(e)));
    });
  const tone = hatch ? "text-on-hatch" : "text-ink";
  return (
    <div className={`border-t px-3 py-2.5 text-small ${hatch ? "border-on-hatch/10" : "border-line bg-canvas"} ${tone}`}>
      {share === undefined && !err ? <div className="skeleton h-6 rounded-xs" /> : null}
      {/* A failed Create link stays offered, to try again. */}
      {share === null && !blocked ? (
        <div className="flex flex-wrap items-center gap-2">
          <span className={`min-w-0 flex-1 ${hatch ? "text-on-hatch/70" : "text-ink-2"}`}>{t("Anyone with the link can view version {{n}}.", { n })}</span>
          <button type="button" className={btnClass("primary", "", "sm")} disabled={busy} onClick={make}>
            {t("Create link")}
          </button>
        </div>
      ) : null}
      {share ? (
        <div className="flex flex-wrap items-center gap-2">
          <a href={share.url} target="_blank" rel="noreferrer" className="min-w-0 flex-1 truncate font-mono text-meta underline-offset-2 hover:underline">
            {share.url}
          </a>
          <CopyButton text={share.url} title={t("Copy link")} size={13} />
          <button type="button" onClick={remove} className={btnClass(del.armed ? "deny" : "ghost", "", "sm")}>
            {del.armed ? t("Click again to remove") : t("Remove link")}
          </button>
        </div>
      ) : null}
      {err ? <p className="text-meta text-vermilion">{err}</p> : null}
    </div>
  );
}

// ArtifactUpdateRow marks where a card further up gained a version, letting
// the reader open that version directly or jump back to the card.
export function ArtifactUpdateRow({
  title,
  version,
  onOpen,
  onJump,
}: {
  title: string;
  version: number;
  onOpen?: () => void;
  onJump?: () => void;
}) {
  const label = t("Updated {{title}} to version {{n}}", { title, n: version });
  return (
    <div className="flex min-h-8 items-center gap-1.5 text-small text-ink-3">
      {onOpen ? (
        <button
          type="button"
          onClick={onOpen}
          className="inline-flex min-w-0 items-center gap-2 rounded-control px-2 py-1 text-left transition-colors duration-[160ms] hover:bg-well hover:text-ink"
          title={t("Open full screen")}
        >
          <History size={14} className="shrink-0" />
          <span className="min-w-0 truncate">{label}</span>
          <span className="shrink-0 font-medium text-cobalt">{t("Open")}</span>
        </button>
      ) : (
        <span className="inline-flex min-w-0 items-center gap-2 px-1">
          <History size={14} className="shrink-0" />
          <span className="min-w-0 truncate">{label}</span>
        </span>
      )}
      {onJump ? (
        <button
          type="button"
          onClick={onJump}
          className="grid h-7 w-7 shrink-0 place-items-center rounded-sm text-ink-3 transition-colors duration-[160ms] hover:bg-well hover:text-ink"
          title={t("Jump to card")}
          aria-label={t("Jump to card")}
        >
          <ArrowUp size={13} />
        </button>
      ) : null}
    </div>
  );
}
