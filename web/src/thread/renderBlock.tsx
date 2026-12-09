import type { AgentLink } from "../links";
import { RotateCcw } from "lucide-react";
import { useState, type ReactNode } from "react";
import { ArtifactCard, ArtifactUpdateRow, type Artifact } from "../Artifact";
import { WidgetSnapshot } from "../dashboard/Widget";
import type { Attachment, Block, Quote } from "../fold";
import { Boundary, CallMark, Compaction, InterviewMark, Receipt, Thinking } from "./ActivityRows";
import { LeadNote, Opened, Reply, RunMark, SubagentReport, UserBubble } from "./Bubbles";
import { rowState, rowVerb } from "./FoldRow";
import { isBotScratch, PresentFile, QuietPreview } from "./Present";
import type { ConnectorMarks } from "./toolIcons";
import { asDesktopAction, asStr, parseToolArgs, toolAction, toolMeta } from "./toolInfo";
import { OfferGroup } from "../setup/OfferCard";
import { ThreadCard } from "./ThreadCard";
import { ToolInput, ToolResult, ToolRow } from "./ToolRow";
import { digestLog, lastLine } from "./liveRow";
import { t } from "../i18n.ts";
import { isPass, passSoFar } from "../room/roomText.ts";

// Everything a block needs to know about the thread it sits in.
export type BlockCtx = {
  botId: string;
  blocks: Block[];
  sending: boolean;
  fresh?: ReadonlySet<string>;
  userAs: "bubble" | "run";
  marks: ConnectorMarks;
  // speech offers Read aloud on the Bot's replies.
  speech?: boolean;
  lastUserKey?: string;
  lastAssistantKey?: string;
  // Re-sends the last user message; offered on the last reply only.
  retry?: () => void;
  // Answers again after the last reply failed; offered on its error row
  // (failedKey).
  failedKey?: string;
  onRetryFailed?: () => void;
  agentHref?: (name: string) => AgentLink | undefined;
  onInspectArtifact?: (a: Artifact) => void;
  onSaveSkill?: (a: Artifact) => void;
  onEditMessage?: (eventId: string, text: string, attachments?: Attachment[], quotes?: Quote[]) => void;
  onDeleteMessage?: (eventId: string) => void;
  onDivergeChat?: (eventId: string) => void;
};

type ToolBlock = Extract<Block, { type: "tool" }>;

// One tool call: a Files/Desktop row, a presented file card, or a Python row
// with the connector calls it made stacked above it.
function renderTool(block: ToolBlock, c: BlockCtx): ReactNode {
  const b = asDesktopAction(block);
  const { blocks, sending, botId, marks } = c;
  const state = rowState(b);
  const live = sending && !!b.running;
  const path = asStr(parseToolArgs(b.args).path);
  const failed = !b.running && b.result?.startsWith("error:");
  // An offer that was made is its card, too.
  if (b.name === "offer_setup" && !b.running && b.result && !failed) return null;
  // An artifact call that worked is its card: the row would only repeat it.
  if (b.name === "artifact" && !failed && path && cardFor(blocks, path, b.runId)) return null;
  if (b.name === "look" || (b.name === "present" && path && isBotScratch(path))) {
    const what = b.name === "look" ? t("screen") : path.split("/").filter(Boolean).pop() || path;
    return (
      <ToolRow state={state} icon={b.name} verb={rowVerb(state, b.outcome, t("Looking at"), t("Looked at"))} app={what} live={live}>
        {!b.running && b.result && !failed ? (
          <QuietPreview botId={botId} path={b.name === "look" ? "bot/screen.jpg" : path} />
        ) : b.result ? (
          <ToolResult text={b.result} live={live} />
        ) : null}
      </ToolRow>
    );
  }
  if (b.name === "present" && !b.running && b.result && !failed && path) {
    return <PresentFile botId={botId} path={path} />;
  }
  let { app } = toolMeta(b.name);
  let verb = rowVerb(state, b.outcome, t("Using"), t("Used", { context: "tool" }));
  // A program's output: a terminal command or a cell.
  const program = b.name === "terminal" || b.name === "exec_python";
  if (b.name === "terminal" && parseToolArgs(b.args).background === true) {
    app = t("a background job");
    verb = rowVerb(state, b.outcome, t("Starting"), t("Started"));
  }
  // The Bot read a digest of a long output; the human sees what streamed,
  // and the whole of it is in the log the digest names.
  const log = program && !b.running ? digestLog(b.result) : "";
  const shown = log && b.stream ? b.stream : b.result;
  const body =
    b.args || b.result ? (
      <>
        <ToolInput name={b.name} args={b.args} running={b.running} />
        {shown ? <ToolResult text={shown} live={live} tail={!!log} /> : null}
        {log ? <DigestNote botId={botId} path={log} /> : null}
      </>
    ) : undefined;
  const run = program && live ? { startedAt: b.startedAt, lastOutAt: b.lastOutAt, glance: lastLine(b.stream), progress: b.progress } : undefined;
  const python =
    b.name === "call" ? null : (
      <ToolRow state={state} icon={b.name} verb={verb} app={app} action={toolAction(b.name, b.args)} live={live} filter={b.filter} run={run}>
        {body}
      </ToolRow>
    );
  if (!b.calls?.length) return python;
  // Connector calls made from Python sit above that Python row.
  return (
    <div className="space-y-0.5">
      {b.calls.map((call) => {
        const cs = rowState(call);
        return (
          <ToolRow
            key={call.key}
            state={cs}
            icon={call.name || "call"}
            marks={marks}
            verb={rowVerb(cs, call.outcome, t("Using"), t("Used", { context: "tool" }))}
            app={call.title}
            action={call.name && call.name !== call.title ? call.name : undefined}
            live={sending && !!call.running}
            filter={call.filter}
          >
            {call.result ? <ToolResult text={call.result} live={sending && !!call.running} /> : undefined}
          </ToolRow>
        );
      })}
      {python}
    </div>
  );
}

// DigestNote says the Bot read a shortened output and opens the full log.
function DigestNote({ botId, path }: { botId: string; path: string }) {
  const [open, setOpen] = useState(false);
  return (
    <div className="space-y-2">
      <div className="flex min-w-0 flex-wrap items-baseline gap-x-2 text-meta text-ink-3">
        <span>{t("The Bot read a digest of this output.")}</span>
        <button type="button" onClick={() => setOpen((v) => !v)} className="font-medium text-ink-2 hover:text-ink" aria-expanded={open}>
          {open ? t("Hide the full log") : t("Show the full log")}
        </button>
        <span className="min-w-0 truncate font-mono">{path}</span>
      </div>
      {open ? <QuietPreview botId={botId} path={path} /> : null}
    </div>
  );
}

const cleanPath = (p: string) => p.replace(/^\/+/, "").replace(/^(workspace\/)+/, "").replace(/\/+$/, "");

// cardFor is the artifact card (or update row) a run made for path.
function cardFor(blocks: Block[], path: string, runId?: string) {
  const want = cleanPath(path);
  return blocks.some(
    (x) =>
      (x.type === "artifact" && cleanPath(x.path) === want && x.versions.some((v) => !runId || !v.runId || v.runId === runId)) ||
      (x.type === "artifact_update" && (!runId || !x.runId || x.runId === runId) && blocks.some((y) => y.type === "artifact" && y.artifactId === x.artifactId && cleanPath(y.path) === want)),
  );
}

// renderBlock turns one folded block into its row, bubble or card.
export function renderBlock(b: Block, c: BlockCtx): ReactNode {
  if (b.type === "user" && c.userAs === "run") {
    return <RunMark prompt={b.text} createdAt={b.createdAt} />;
  }
  if (b.type === "user" && b.from === "onboarding") return <InterviewMark />;
  if (b.type === "user" && b.from === "lead") {
    return <LeadNote text={b.text} createdAt={b.createdAt} />;
  }
  if (b.type === "user" && b.from === "bot") {
    return <LeadNote text={b.text} createdAt={b.createdAt} from={b.author || t("another Bot")} attachments={b.attachments} />;
  }
  if (b.type === "user") {
    const id = b.id;
    const { onEditMessage, onDeleteMessage, onDivergeChat } = c;
    return (
      <UserBubble
        text={b.text}
        author={b.author}
        attachments={b.attachments}
        quotes={b.quotes}
        spoken={b.spoken}
        isLast={b.key === c.lastUserKey}
        busy={c.sending}
        fresh={!!id && !!c.fresh?.has(id)}
        onEdit={onEditMessage && id ? (t, a, q) => onEditMessage(id, t, a, q) : undefined}
        onDelete={onDeleteMessage && id ? () => onDeleteMessage(id) : undefined}
        onDiverge={onDivergeChat && id ? () => onDivergeChat(id) : undefined}
      />
    );
  }
  if (b.type === "thinking") {
    return <Thinking text={b.text} streaming={!!b.streaming && c.sending} ms={b.ms} />;
  }
  if (b.type === "receipt") return <Receipt b={b} />;
  if (b.type === "report") return <SubagentReport text={b.text} agents={b.agents} href={c.agentHref} />;
  if (b.type === "quote") return <Opened text={b.text} source={b.source} quoted={b.quoted} createdAt={b.createdAt} />;
  if (b.type === "card") return <ThreadCard botId={c.botId} card={b.card} asked={b.asked} />;
  if (b.type === "offers") return <OfferGroup botId={c.botId} offers={b.offers} />;
  if (b.type === "boundary") return <Boundary kind={b.kind} count={b.count} />;
  if (b.type === "call") return <CallMark edge={b.edge} seconds={b.seconds} />;
  if (b.type === "compaction") return <Compaction text={b.text} reason={b.reason} running={!!b.running && c.sending} />;
  if (b.type === "tool") return renderTool(b, c);
  if (b.type === "artifact") {
    const newestApp = [...c.blocks].reverse().find((x) => x.type === "artifact" && x.artifactType === "app");
    return (
      <ArtifactCard
        botId={c.botId}
        block={b}
        autoRun={newestApp?.key === b.key}
        onOpen={(a) => c.onInspectArtifact?.(a)}
        onSave={c.onSaveSkill ? (a) => c.onSaveSkill?.(a) : undefined}
      />
    );
  }
  if (b.type === "widget") {
    return <WidgetSnapshot w={b.widget} />;
  }
  if (b.type === "artifact_update") {
    const card = c.blocks.find((x): x is Extract<Block, { type: "artifact" }> => x.type === "artifact" && x.artifactId === b.artifactId);
    const onOpen =
      card && c.onInspectArtifact
        ? () => c.onInspectArtifact?.({ ...card, version: b.version })
        : undefined;
    const onJump = card
      ? () => {
          const el = document.querySelector(`[data-artifact-id="${CSS.escape(card.artifactId)}"]`);
          el?.scrollIntoView({ behavior: "smooth", block: "center" });
        }
      : undefined;
    return <ArtifactUpdateRow title={b.title} version={b.version} onOpen={onOpen} onJump={onJump} />;
  }
  if (b.type === "assistant") {
    // A Bot in a room that had nothing to add (prompts/ROOM.md): nothing was
    // posted, and the marker is no reply to show.
    if (b.streaming ? passSoFar(b.text) : isPass(b.text)) return b.streaming ? null : <p className="text-meta leading-[18px] text-ink-3">{t("Stayed quiet: nothing to add in the room.")}</p>;
    return <Reply text={b.text} bounds={b.bounds} streaming={b.streaming} onRetry={b.key === c.lastAssistantKey ? c.retry : undefined} speak={c.speech ? c.botId : undefined} />;
  }
  const onRetry = b.key === c.failedKey ? c.onRetryFailed : undefined;
  return (
    <div role="alert" className="flex items-start gap-2 rounded-control bg-vermilion-pale px-3 py-2.5 text-small text-vermilion">
      <span className="mt-[7px] h-1.5 w-1.5 shrink-0 rounded-full bg-vermilion" />
      <span className="min-w-0 flex-1 break-words">{b.text}</span>
      {onRetry ? (
        <button
          type="button"
          onClick={onRetry}
          title={t("Retry the reply that failed")}
          className="-my-1 -mr-1.5 flex h-7 shrink-0 items-center gap-1.5 rounded-control px-2 font-medium text-vermilion transition-colors duration-[160ms] ease-quiet hover:bg-surface active:scale-[.97] active:duration-[70ms]"
        >
          <RotateCcw size={13} />
          <span>{t("Retry")}</span>
        </button>
      ) : null}
    </div>
  );
}
