import { useQuery } from "@connectrpc/connect-query";
import { AppWindow, Download, FolderTree, GitCompare, LayoutDashboard, Link2, Maximize2, Minimize2, Pin, PinOff, X } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { createPortal } from "react-dom";
import { ui } from "./api";
import { AppFrame, downloadArtifact, isLegacy, latestOf, SharePanel, VersionSwitch, versionOf, type Artifact, type ArtifactType, type ArtifactVersion } from "./Artifact";
import { artifactKey } from "./bot/layout";
import { Btn } from "./Btn";
import { Body, isFullBleedWidget } from "./dashboard/kinds";
import { obj } from "./dashboard/widgets";
import { fail } from "./errors";
import { isTextKind, kindOf } from "./fileKind";
import { FileBrowser, TypeIcon } from "./FileBrowser";
import { FilePreview } from "./FilePreview";
import { shownOf } from "./fold/lifecycle";
import { artifactSource } from "./fs";
import { UI } from "./gen/silo/v1/ui_pb";
import { Highlighted } from "./Highlighted";
import { t } from "./i18n.ts";
import { lineDiff } from "./lineDiff";

const barBtn =
  "flex h-8 w-8 shrink-0 items-center justify-center rounded-sm text-ink-2 transition-colors duration-[160ms] hover:bg-well hover:text-ink disabled:opacity-35";
const barToggle = (on: boolean) =>
  `flex h-8 items-center gap-1.5 rounded-sm px-2.5 text-meta font-medium transition-colors duration-[160ms] ${
    on ? "bg-well text-ink" : "text-ink-2 hover:bg-well hover:text-ink"
  }`;

// useTabTruncated reports whether the tab directly above this artifact is
// currently clipping its title. When the tab shows the full title, ArtifactView
// omits the redundant heading; when the tab is shortened (many tabs or a long
// title), the full title appears cleanly in the toolbar.
function useTabTruncated(tabKey: string, disabled: boolean): boolean {
  const [truncated, setTruncated] = useState(false);
  useEffect(() => {
    if (disabled || typeof document === "undefined") {
      setTruncated(false);
      return;
    }
    const sel = `[data-tab-label="${CSS.escape(tabKey)}"]`;
    const check = () => {
      const el = document.querySelector<HTMLElement>(sel);
      if (!el) {
        setTruncated(false);
        return;
      }
      setTruncated(el.scrollWidth > el.clientWidth + 1);
    };
    const raf = requestAnimationFrame(check);
    const el = document.querySelector<HTMLElement>(sel);
    const ro = el && typeof ResizeObserver !== "undefined" ? new ResizeObserver(check) : null;
    if (el && ro) ro.observe(el);
    window.addEventListener("resize", check);
    return () => {
      cancelAnimationFrame(raf);
      ro?.disconnect();
      window.removeEventListener("resize", check);
    };
  }, [tabKey, disabled]);
  return truncated;
}

// ArtifactView is the modular viewer for any artifact (file, widget, app, or
// skill). It runs identically in a Bot tab, a split pane, or fullscreen, and
// always tracks the latest version unless the reader explicitly picks an older
// one.
export function ArtifactView({
  botId,
  artifactId,
  initialVersion,
  initialArtifact,
  pinned,
  onTogglePin,
  onSave,
  onClose,
  fullscreen,
}: {
  botId: string;
  artifactId: string;
  initialVersion?: number;
  initialArtifact?: Artifact;
  pinned?: boolean;
  onTogglePin?: () => void;
  onSave?: (a: Artifact) => void;
  onClose?: () => void;
  fullscreen?: boolean;
}) {
  const legacy = isLegacy(artifactId);
  const live = useQuery(UI.method.getArtifact, { botId, artifactId, version: 0 }, { enabled: !legacy });

  const artifact = useMemo<Artifact | null>(() => {
    const remote = live.data;
    if (!remote && !initialArtifact) return null;
    const kind: ArtifactType =
      remote?.type === "app" || remote?.type === "skill" || remote?.type === "widget"
        ? remote.type
        : initialArtifact?.artifactType ?? "file";
    const byN = new Map((initialArtifact?.versions ?? []).map((v) => [v.n, v]));
    const versions: ArtifactVersion[] = remote?.versions.length
      ? remote.versions.map((rv) => {
          const existing = byN.get(rv.n);
          let widget = existing?.preview?.widget;
          if (!widget && rv.previewWidget) {
            try {
              widget = shownOf(JSON.parse(rv.previewWidget));
            } catch {
              /* ignore */
            }
          }
          const preview =
            rv.previewText || rv.previewImage || widget
              ? { text: rv.previewText || undefined, image: rv.previewImage || undefined, more: rv.previewMore, widget }
              : existing?.preview;
          return {
            n: rv.n,
            name: rv.name,
            kind: rv.kind || existing?.kind || (kind === "file" ? "file" : "tree"),
            size: Number(rv.size) || undefined,
            pinned: rv.pinned && !rv.gone,
            note: existing?.note,
            network: rv.network,
            entry: rv.entry || undefined,
            runId: rv.runId || existing?.runId,
            preview,
          };
        })
      : (initialArtifact?.versions ?? []);
    if (!versions.length) return null;
    const latest = latestOf(versions).n;
    return {
      artifactId,
      artifactType: kind,
      title: remote?.title || initialArtifact?.title || versions[versions.length - 1]?.name || remote?.path || "",
      path: remote?.path || initialArtifact?.path || "",
      versions,
      saved: initialArtifact?.saved,
      version: initialVersion && initialVersion > 0 ? initialVersion : latest,
    };
  }, [artifactId, initialArtifact, initialVersion, live.data]);

  const [picked, setPicked] = useState<number | null>(initialVersion && initialVersion > 0 ? initialVersion : null);
  useEffect(() => {
    setPicked(initialVersion && initialVersion > 0 ? initialVersion : null);
  }, [artifactId, initialVersion]);

  const [expanded, setExpanded] = useState(false);
  const [mode, setMode] = useState<"app" | "files">("app");
  const [diff, setDiff] = useState(false);
  const [sharing, setSharing] = useState(false);
  const [err, setErr] = useState("");
  const tabTruncated = useTabTruncated(artifactKey(artifactId), !!fullscreen);

  useEffect(() => {
    if (!fullscreen && !expanded) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      if (expanded) setExpanded(false);
      else onClose?.();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [expanded, fullscreen, onClose]);

  if (!artifact) {
    if (live.error) {
      return (
        <div className="grid min-h-0 flex-1 place-items-center bg-canvas p-6 text-center">
          <p className="text-small text-ink-2">{fail(live.error)}</p>
        </div>
      );
    }
    return (
      <div className="flex min-h-0 flex-1 flex-col bg-canvas p-4">
        <div className="skeleton h-full w-full rounded-card" />
      </div>
    );
  }

  const latest = latestOf(artifact.versions).n;
  const n = picked ?? latest;
  const setN = (next: number) => setPicked(next === latest ? null : next);
  const v = versionOf(artifact, n);
  const a: Artifact = { ...artifact, version: v.n };
  const app = artifact.artifactType === "app";
  const tree = v.kind === "tree";
  const pdf = !tree && kindOf(v.name || artifact.path) === "pdf";
  const activeMode = app && v.pinned ? mode : "files";
  const prev = artifact.versions[artifact.versions.findIndex((x) => x.n === v.n) - 1];
  const canDiff = !tree && !!prev && isTextKind(v.name || artifact.path);
  const source = artifactSource(botId, artifact.artifactId, v.n, artifact.path);
  const skillPending = artifact.artifactType === "skill" && artifact.saved !== v.n && !!onSave;

  const showTitle = !!fullscreen || tabTruncated;

  const content = (
    <div className={`flex min-h-0 flex-1 flex-col overflow-hidden bg-surface text-ink ${fullscreen ? "rounded-none wide:rounded-[10px] shadow-float ring-1 ring-line" : ""}`}>
      <header className="flex shrink-0 items-center gap-2 border-b border-line bg-surface px-3.5 py-1.5">
        {showTitle ? (
          <>
            <span className="shrink-0 text-ink-2">
              {artifact.artifactType === "widget" ? (
                <LayoutDashboard size={16} />
              ) : (
                <TypeIcon name={v.name || artifact.path} dir={tree && !app} size={16} />
              )}
            </span>
            <div className="min-w-0 flex-1">
              <h2 className="truncate text-row leading-5 font-medium text-ink">{artifact.title}</h2>
            </div>
          </>
        ) : (
          <div className="flex min-w-0 flex-1 items-center gap-2">
            {v.preview?.widget?.source ? (
              <span className="truncate text-meta text-ink-3">{v.preview.widget.source}</span>
            ) : null}
          </div>
        )}
        <VersionSwitch versions={artifact.versions} n={v.n} onPick={setN} />
        {app ? (
          <span className="flex items-center gap-0.5">
            <button type="button" className={barToggle(activeMode === "app")} onClick={() => setMode("app")} disabled={!v.pinned}>
              <AppWindow size={14} />
              {t("App")}
            </button>
            <button type="button" className={barToggle(activeMode === "files")} onClick={() => setMode("files")}>
              <FolderTree size={14} />
              {t("Files")}
            </button>
          </span>
        ) : null}
        {canDiff ? (
          <button type="button" className={barToggle(diff)} onClick={() => setDiff((x) => !x)} aria-pressed={diff}>
            <GitCompare size={14} />
            <span className="hidden sm:inline">{t("Changes since v{{n}}", { n: prev.n })}</span>
          </button>
        ) : null}
        {skillPending ? (
          <Btn kind="primary" type="button" className="h-8" onClick={() => onSave?.(a)}>
            {t("Save skill")}
          </Btn>
        ) : null}
        {onTogglePin && !fullscreen ? (
          <button
            type="button"
            className={`${barBtn} ${pinned ? "bg-well text-cobalt" : ""}`}
            title={pinned ? t("Unpin from the tab bar") : t("Pin to the tab bar")}
            aria-label={pinned ? t("Unpin from the tab bar") : t("Pin to the tab bar")}
            aria-pressed={pinned}
            onClick={onTogglePin}
          >
            {pinned ? <PinOff size={15} /> : <Pin size={15} />}
          </button>
        ) : null}
        {artifact.artifactType !== "skill" && !legacy ? (
          <button
            type="button"
            className={`${barBtn} ${sharing ? "bg-well text-ink" : ""}`}
            title={t("Share a public link")}
            aria-label={t("Share a public link")}
            aria-pressed={sharing}
            onClick={() => setSharing((x) => !x)}
          >
            <Link2 size={15} />
          </button>
        ) : null}
        <button
          type="button"
          className={barBtn}
          title={t("Download")}
          aria-label={t("Download")}
          disabled={legacy}
          onClick={() => void downloadArtifact(botId, a).then(setErr)}
        >
          <Download size={15} />
        </button>
        {!fullscreen ? (
          <button
            type="button"
            className={barBtn}
            title={t("Open full screen")}
            aria-label={t("Open full screen")}
            onClick={() => setExpanded(true)}
          >
            <Maximize2 size={15} />
          </button>
        ) : onClose ? (
          <button type="button" className={barBtn} title={t("Close")} aria-label={t("Close")} onClick={onClose}>
            {expanded ? <Minimize2 size={15} /> : <X size={16} />}
          </button>
        ) : null}
      </header>
      {sharing ? <SharePanel botId={botId} artifactId={artifact.artifactId} n={v.n} /> : null}
      {err ? <p className="border-b border-line px-3.5 py-1.5 text-meta text-vermilion">{err}</p> : null}
      <div className="flex min-h-0 flex-1 flex-col">
        {app && activeMode === "app" ? (
          <AppFrame key={v.n} botId={botId} artifactId={artifact.artifactId} n={v.n} title={artifact.title} className="h-full flex-1" />
        ) : tree ? (
          <FileBrowser key={v.n} source={source} chrome="surface" initialFile={app ? v.entry || "index.html" : "SKILL.md"} />
        ) : v.preview?.widget && !(diff && prev) ? (
          <div
            className={`@container min-h-0 flex-1 bg-surface text-ink ${
              isFullBleedWidget(v.preview.widget.kind) ? "flex flex-col overflow-hidden p-3" : "overflow-auto p-4 sm:p-5"
            }`}
          >
            <Body w={{ ...v.preview.widget, title: artifact.title, rows: 2, big: true }} data={obj(v.preview.widget.dataJson)} acts={[]} />
          </div>
        ) : (
          <div className={`flex min-h-0 flex-1 flex-col bg-surface text-ink ${pdf ? "overflow-hidden" : "overflow-auto p-4 sm:p-5"}`}>
            <FileVersion botId={botId} a={a} diffWith={diff && prev ? prev.n : 0} full />
          </div>
        )}
      </div>
    </div>
  );

  if (expanded && !fullscreen) {
    return (
      <>
        {content}
        {createPortal(
          <div className="fixed inset-0 z-50 flex flex-col bg-canvas/90 p-0 backdrop-blur-[2px] wide:p-3">
            <ArtifactView
              botId={botId}
              artifactId={artifactId}
              initialVersion={v.n}
              initialArtifact={a}
              onSave={onSave}
              onClose={() => setExpanded(false)}
              fullscreen
            />
          </div>,
          document.body,
        )}
      </>
    );
  }

  return content;
}

// ArtifactOverlay is the fullscreen portal wrapper around ArtifactView (used
// for legacy path-only artifacts or explicit fullscreen launches).
export function ArtifactOverlay({
  botId,
  artifact,
  onSave,
  onClose,
}: {
  botId: string;
  artifact: Artifact;
  onSave?: (a: Artifact) => void;
  onClose: () => void;
}) {
  return createPortal(
    <div className="fixed inset-0 z-50 flex flex-col bg-canvas/90 p-0 backdrop-blur-[2px] wide:p-3">
      <ArtifactView
        botId={botId}
        artifactId={artifact.artifactId}
        initialVersion={artifact.version}
        initialArtifact={artifact}
        onSave={onSave}
        onClose={onClose}
        fullscreen
      />
    </div>,
    document.body,
  );
}

type Loaded = { name: string; data: Uint8Array };

function useVersionFile(botId: string, artifactId: string, n: number) {
  const [file, setFile] = useState<Loaded | null>(null);
  const [err, setErr] = useState("");
  useEffect(() => {
    if (!n) return;
    let dead = false;
    setFile(null);
    setErr("");
    ui.readArtifactFile({ botId, artifactId, version: n })
      .then((r) => !dead && setFile({ name: r.name, data: r.data }))
      .catch((e) => !dead && setErr(fail(e)));
    return () => {
      dead = true;
    };
  }, [botId, artifactId, n]);
  return { file, err };
}

// FileVersion is one version of a file artifact, or what changed in it since
// the version diffWith.
function FileVersion({ botId, a, diffWith, full }: { botId: string; a: Artifact; diffWith: number; full?: boolean }) {
  const { file, err } = useVersionFile(botId, a.artifactId, a.version);
  const before = useVersionFile(botId, a.artifactId, diffWith);
  const pdf = kindOf(file?.name || a.path) === "pdf";
  if (err) return <p className={`${pdf ? "p-4 " : ""}text-small text-vermilion`}>{err}</p>;
  if (!file) return <div className={pdf ? "skeleton min-h-0 flex-1" : "skeleton h-40 rounded-sm"} />;
  const name = file.name || a.path;
  const text = isTextKind(name);
  if (diffWith) {
    if (before.err) return <p className="text-small text-vermilion">{before.err}</p>;
    if (!before.file) return <div className="skeleton h-40 rounded-sm" />;
    const d = lineDiff(new TextDecoder().decode(before.file.data), new TextDecoder().decode(file.data));
    return (
      <div className="space-y-2">
        <p className="font-mono text-label text-ink-3">
          <span className="text-emerald">+{d.stat.added}</span>{" "}
          <span className="text-vermilion">
            {"\u2212"}
            {d.stat.removed}
          </span>
        </p>
        {d.text ? (
          <Highlighted code={d.text} lang="diff" preClass="whitespace-pre-wrap break-words rounded-sm bg-well p-3 font-mono text-meta leading-5" />
        ) : (
          <p className="text-ink-2">{t("No changes.")}</p>
        )}
      </div>
    );
  }
  return (
    <FilePreview
      name={name}
      content={text ? new TextDecoder().decode(file.data) : ""}
      data={file.data}
      binary={!text}
      full={full}
      quote={{ source: "artifact", ref: `${a.artifactId}@${a.version}`, label: `${a.path} \u00b7 v${a.version}` }}
    />
  );
}
