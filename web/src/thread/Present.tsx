import { Download } from "lucide-react";
import { useQuery } from "@connectrpc/connect-query";
import { TypeBadge } from "../Artifact";
import { Btn } from "../Btn";
import { fail, isPrecondition } from "../errors";
import { UI } from "../gen/silo/v1/ui_pb";
import { kindLabel } from "../fileKind";
import { downloadFile, FilePreview } from "../FilePreview";
import { fmtBytes } from "../format";
import { t } from "../i18n.ts";

export function isBotScratch(path: string): boolean {
  const p = path.replace(/^\/+/, "").replace(/^(workspace\/)+/, "");
  return p === "bot" || p.startsWith("bot/");
}

type LoadedFile = { name: string; content: string; data?: Uint8Array; binary: boolean; truncated: boolean };

// MACHINE_RETRY_MS is how often a file the machine could not hand over is
// asked for again (only while the page is in view).
const MACHINE_RETRY_MS = 10_000;

// useWorkspaceFile reads a file shown in the thread through the cache: drawn
// again, it shows what it read at once while it asks again. While the machine
// is down it says so and asks again until the file comes.
function useWorkspaceFile(botId: string, path: string) {
  const q = useQuery(
    UI.method.readFile,
    { botId, path },
    {
      refetchOnWindowFocus: false,
      refetchInterval: (query) => (isPrecondition(query.state.error) ? MACHINE_RETRY_MS : false),
    },
  );
  const r = q.data;
  const file: LoadedFile | null = r ? { name: r.name, content: r.content, data: r.data, binary: r.binary, truncated: r.truncated } : null;
  const down = !file && isPrecondition(q.error);
  const err = file || !q.error ? "" : down ? t("The Bot's machine is down, so this file can't be shown. It appears here once the machine is back.") : fail(q.error);
  return { file, err, down };
}

function fileSize(f: LoadedFile) {
  return f.data ? f.data.length : new TextEncoder().encode(f.content).length;
}

// What a workspace file shows while it loads, after it fails, and once it is read.
function PreviewBody({ file, err, down, path, className = "" }: { file: LoadedFile | null; err: string; down?: boolean; path: string; className?: string }) {
  return (
    <div className={`space-y-2 ${className}`.trim()}>
      {file?.truncated ? <p className="text-meta text-ink-3">{t("Showing the first 2 MB.")}</p> : null}
      {err ? <p className={`text-small ${down ? "text-ink-3" : "text-vermilion"}`}>{err}</p> : null}
      {!file && !err ? <div className="skeleton h-40 rounded-sm" /> : null}
      {file ? <FilePreview name={file.name} content={file.content} data={file.data} binary={file.binary} quote={{ source: "file", ref: path, label: path }} /> : null}
    </div>
  );
}

// `present` of a bot/… path or a `look` screenshot: the preview inside a folded row.
export function QuietPreview({ botId, path }: { botId: string; path: string }) {
  const { file, err, down } = useWorkspaceFile(botId, path);
  return <PreviewBody file={file} err={err} down={down} path={path} />;
}

// `present` of a user-facing path shows the file itself in a card.
export function PresentFile({ botId, path }: { botId: string; path: string }) {
  const { file, err, down } = useWorkspaceFile(botId, path);
  const name = file?.name || path.split("/").filter(Boolean).pop() || path;
  return (
    <div className="group my-0.5 max-w-full overflow-hidden rounded-card bg-surface ring-1 ring-line/70 shadow-card">
      <div className="flex items-center gap-2.5 px-3.5 py-2.5">
        <TypeBadge name={name} />
        <div className="flex min-w-0 flex-1 items-baseline gap-2">
          <span className="min-w-0 truncate text-small leading-5 font-medium text-ink">{name}</span>
          <span className="hidden shrink-0 truncate text-meta leading-[18px] text-ink-3 sm:inline">
            {[kindLabel(name), file ? fmtBytes(fileSize(file)) : "", t("in Files")].filter(Boolean).join(" · ")}
          </span>
        </div>
        {file ? (
          <Btn
            kind="ghost"
            size="sm"
            iconOnly
            title={t("Download")}
            aria-label={t("Download")}
            icon={<Download size={14.5} />}
            onClick={() => downloadFile(file.name, file.content, file.data)}
          />
        ) : null}
      </div>
      <PreviewBody file={file} err={err} down={down} path={path} className="border-t border-line/80 px-3.5 py-3" />
    </div>
  );
}
