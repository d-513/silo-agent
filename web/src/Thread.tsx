import { ArrowDown, ArrowUp } from "lucide-react";
import { useQuery } from "@connectrpc/connect-query";
import { useLayoutEffect, useRef, type ReactNode, type UIEvent } from "react";
import { UI } from "./gen/silo/v1/ui_pb";
import type { Artifact } from "./Artifact";
import type { AgentLink } from "./links";
import { foldEvents, lastReplyFailed, type Attachment, type Block, type Ev, type Quote } from "./fold";
import { EmptyThread } from "./thread/EmptyThread";
import type { State } from "./stack.ts";
import { ActivityGroup } from "./thread/ActivityGroup";
import { groupBlocks } from "./thread/groupBlocks";
import { isBotScratch } from "./thread/Present";
import { renderBlock, type BlockCtx } from "./thread/renderBlock";
import { useConnectorMarks } from "./thread/toolIcons";
import { asStr, parseToolArgs } from "./thread/toolInfo";
import { useStickyScroll } from "./thread/useStickyScroll";
import { t } from "./i18n.ts";

// Paging is what useRunStream says about the thread's older pages.
// loaded says the thread holds what there is, so an empty one is empty.
export type Paging = { earlier: boolean; prepended: number; loadingEarlier: boolean; loadEarlier: () => Promise<void>; loaded?: boolean };

// EARLIER_PX is how close to the top of the thread the reader scrolls before
// the page before is loaded on its own.
const EARLIER_PX = 600;

// One-line rows (as opposed to bubbles, replies and cards).
function isActivity(b: Block) {
  if (b.type === "thinking" || b.type === "receipt" || b.type === "artifact_update") return true;
  if (b.type !== "tool") return false;
  const path = asStr(parseToolArgs(b.args).path);
  const card = b.name === "present" && !b.running && !!b.result && !b.result.startsWith("error:") && !!path && !isBotScratch(path);
  return !card;
}

function gapAfter(prev: boolean | undefined, row: boolean) {
  if (prev === undefined) return "";
  return prev && row ? "mt-0.5" : "mt-4";
}

export function Thread({
  botId,
  botName,
  botCrest,
  botState,
  chatId,
  events,
  sending,
  fresh,
  onInspectArtifact,
  onSaveSkill,
  onSelectPrompt,
  onEditMessage,
  onDeleteMessage,
  onDivergeChat,
  onRetryFailed,
  emptyState,
  userAs = "bubble",
  agentHref,
  paging,
}: {
  botId: string;
  botName?: string;
  botCrest?: number;
  /** What the crest of an empty thread acts out. */
  botState?: State;
  chatId?: string;
  events: Ev[];
  sending: boolean;
  // User message ids sent from this tab this session; they glide in.
  fresh?: ReadonlySet<string>;
  onInspectArtifact?: (a: Artifact) => void;
  onSaveSkill?: (a: Artifact) => void;
  onSelectPrompt?: (prompt: string) => void;
  onEditMessage?: (eventId: string, text: string, attachments?: Attachment[], quotes?: Quote[]) => void;
  onDeleteMessage?: (eventId: string) => void;
  onDivergeChat?: (eventId: string) => void;
  // Answers again after the last reply failed (Retry on its error row).
  onRetryFailed?: () => void;
  // Replaces the empty thread.
  emptyState?: ReactNode;
  // "run" draws each user message as a run divider (automation logs, where the
  // message is the automation's own prompt, not something a human typed).
  userAs?: "bubble" | "run";
  // Links a subagent named in a wake report to its page.
  agentHref?: (name: string) => AgentLink | undefined;
  // Older pages of a long thread, loaded on request.
  paging?: Paging;
}) {
  const marks = useConnectorMarks(botId);
  // Read aloud is offered while the operator has a speech model.
  const speech = useQuery(UI.method.listModels, { botId }, { staleTime: 60_000 }).data?.speechEnabled ?? false;
  const blocks = foldEvents(events, -(paging?.prepended ?? 0));
  const scroll = useStickyScroll({ chatId, events, sending, fresh, blocks });
  // A page put in front keeps what the reader was looking at where it was.
  const fromBottom = useRef<number | null>(null);
  const prepended = paging?.prepended ?? 0;
  useLayoutEffect(() => {
    const el = scroll.containerRef.current;
    if (el && fromBottom.current !== null) el.scrollTop = el.scrollHeight - fromBottom.current;
    fromBottom.current = null;
  }, [prepended, scroll.containerRef]);
  const showEarlier = () => {
    const el = scroll.containerRef.current;
    if (el) fromBottom.current = el.scrollHeight - el.scrollTop;
    void paging?.loadEarlier();
  };
  // Scrolling up toward the start of what is loaded brings the page before,
  // so the reader never waits at the top for it.
  const onScroll = (e: UIEvent<HTMLDivElement>) => {
    scroll.onScroll();
    const el = e.currentTarget;
    if (paging?.earlier && !paging.loadingEarlier && el.scrollHeight > el.clientHeight && el.scrollTop < EARLIER_PX) showEarlier();
  };
  // Until the thread is loaded, an empty one is not known to be empty.
  const empty = blocks.length === 0 && !sending && paging?.loaded !== false;
  const items = groupBlocks(blocks);
  let lastUser: Extract<Block, { type: "user" }> | undefined;
  for (let i = items.length - 1; i >= 0; i--) {
    const it = items[i];
    if (it.kind === "block" && it.block.type === "user") {
      lastUser = it.block;
      break;
    }
  }
  let lastAssistantKey: string | undefined;
  for (let i = items.length - 1; i >= 0; i--) {
    const it = items[i];
    if (it.kind === "block" && it.block.type === "user") break;
    if (it.kind === "block" && it.block.type === "assistant") {
      lastAssistantKey = it.block.key;
      break;
    }
  }

  const working =
    sending &&
    !blocks.some(
      (b) => (b.type === "assistant" && b.streaming) || (b.type === "thinking" && b.streaming) || (b.type === "tool" && b.running),
    );

  const retry =
    onEditMessage && lastUser?.id && !sending
      ? () => onEditMessage(lastUser!.id!, lastUser!.text, lastUser!.attachments, lastUser!.quotes)
      : undefined;

  // The failed reply's Retry sits on the last error it left.
  let failedKey: string | undefined;
  if (onRetryFailed && !sending && lastReplyFailed(events)) {
    for (let i = blocks.length - 1; i >= 0; i--) {
      if (blocks[i].type === "error") {
        failedKey = blocks[i].key;
        break;
      }
    }
  }

  const ctx: BlockCtx = {
    botId,
    blocks,
    sending,
    fresh,
    userAs,
    marks,
    speech,
    lastUserKey: lastUser?.key,
    lastAssistantKey,
    retry,
    failedKey,
    onRetryFailed,
    agentHref,
    onInspectArtifact,
    onSaveSkill,
    onEditMessage,
    onDeleteMessage,
    onDivergeChat,
  };

  // Consecutive thinking / tool / receipt rows stack tight; everything else
  // keeps the thread's breathing room. Runs of 2+ activity steps fold into one
  // live ActivityGroup row.
  let prevRow: boolean | undefined;
  const rows = items.map((item) => {
    if (item.kind === "group") {
      const gap = gapAfter(prevRow, true);
      prevRow = true;
      return (
        <div key={item.key} className={`min-w-0 ${gap} ${scroll.rises(item.key)}`}>
          <ActivityGroup blocks={item.blocks} ctx={ctx} />
        </div>
      );
    }
    const b = item.block;
    const node = renderBlock(b, ctx);
    if (!node) return null;
    const row = isActivity(b);
    const gap = gapAfter(prevRow, row);
    prevRow = row;
    return (
      <div key={b.key} className={`min-w-0 ${gap} ${b.type === "user" ? "" : scroll.rises(b.key)}`}>
        {node}
      </div>
    );
  });

  return (
    <div
      ref={scroll.containerRef}
      onScroll={onScroll}
      onWheel={scroll.onWheel}
      onTouchStart={scroll.onTouchStart}
      onTouchMove={scroll.onTouchMove}
      className="relative min-w-0 flex-1 overflow-x-hidden overflow-y-auto overscroll-contain px-4 py-6"
    >
      <div ref={scroll.innerRef} className="mx-auto flex max-w-[720px] flex-col">
        {paging?.earlier && (
          <div className="mb-4 flex justify-center">
            <button
              type="button"
              onClick={showEarlier}
              disabled={paging.loadingEarlier}
              className="flex h-8 items-center gap-1.5 rounded-control px-3 text-meta font-medium text-ink-2 transition-colors duration-[160ms] ease-quiet hover:bg-well hover:text-ink disabled:opacity-60"
            >
              <ArrowUp size={13} />
              <span>{paging.loadingEarlier ? t("Loading…") : t("Show earlier messages")}</span>
            </button>
          </div>
        )}
        {empty && emptyState}
        {empty && !emptyState && <EmptyThread botName={botName} botCrest={botCrest} botState={botState} onSelectPrompt={onSelectPrompt} />}
        {rows}
        {working ? (
          <div className={`rise flex h-8 items-center text-small font-medium ${gapAfter(prevRow, true)}`}>
            <span className="shimmer-text">{t("Working…")}</span>
          </div>
        ) : null}
      </div>

      {scroll.showScrollBottom && (
        <div className="pointer-events-none sticky bottom-0 z-20 mx-auto flex max-w-[720px] justify-end">
          <button
            type="button"
            onClick={() => scroll.scrollToBottom(true)}
            className="rise pointer-events-auto flex h-8 items-center gap-1.5 rounded-control bg-surface px-3 text-meta font-medium text-ink shadow-float transition-[background-color,transform] duration-[160ms] ease-quiet hover:bg-well active:scale-[.97] active:duration-[70ms]"
          >
            <ArrowDown size={13} />
            <span>{t("Latest")}</span>
          </button>
        </div>
      )}
    </div>
  );
}
