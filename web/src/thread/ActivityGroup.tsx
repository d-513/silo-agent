import { ChevronRight, Lightbulb } from "lucide-react";
import { useState, type ReactNode } from "react";
import { useAutoExpand } from "../autoExpand";
import { Collapse } from "../Collapse";
import type { Block } from "../fold";
import { t } from "../i18n.ts";
import { findActiveStep, summarizeGroup, type ActiveStep } from "./groupBlocks";
import { LiveTail } from "./FoldRow";
import { progressShare } from "./liveRow";
import { renderBlock, type BlockCtx } from "./renderBlock";
import { ToolIcon, type ConnectorMarks } from "./toolIcons";
import { ProgressLine, RunTail, ToolInput, ToolResult } from "./ToolRow";

function StepGlyph({ icon, marks }: { icon: string; marks?: ConnectorMarks }) {
  if (icon === "thinking") {
    return (
      <span className="flex h-4 w-4 shrink-0 items-center justify-center text-ink-2" aria-hidden>
        <Lightbulb size={15} strokeWidth={1.75} />
      </span>
    );
  }
  return <ToolIcon name={icon} marks={marks} />;
}

// ActivePreview renders only the currently streaming step's body when
// "Follow live steps" (autoExpand) is enabled and the group is collapsed.
function ActivePreview({ active }: { active: ActiveStep }): ReactNode {
  if (active.kind === "thinking") {
    if (!active.block.text.trim()) return null;
    return <div className="whitespace-pre-wrap break-words text-small leading-[20px] text-ink-2">{active.block.text}</div>;
  }
  if (active.kind === "tool") {
    if (active.call) {
      return active.call.result ? <ToolResult text={active.call.result} live /> : null;
    }
    const b = active.block;
    if (!b.args && !b.result) return null;
    return (
      <>
        <ToolInput name={b.name} args={b.args} running={b.running} />
        {b.result ? <ToolResult text={b.result} live /> : null}
      </>
    );
  }
  return null;
}

// ActivityGroup collapses a run of 2+ consecutive thinking / tool steps into
// one flush 32px row. While live, the row surfaces the active step's shimmer,
// newest output, clock and 2px emerald progress hairline so the thread never
// looks stuck; once settled, it folds into a quiet summary with the used apps
// and step count. Clicking unfolds every step on a hairline rail.
export function ActivityGroup({ blocks, ctx }: { blocks: Block[]; ctx: BlockCtx }) {
  const [open, setOpen] = useState(false);
  const auto = useAutoExpand();
  const active = findActiveStep(blocks, ctx.sending);
  const summary = summarizeGroup(blocks);

  const share = active?.kind === "tool" && active.run ? progressShare(active.run.progress) : null;
  const showSweep = !!active && active.kind !== "waiting" && share == null;
  const preview = !open && auto && active ? ActivePreview({ active }) : null;

  let lead: ReactNode;
  let title: ReactNode;
  let tail: ReactNode;

  if (active?.kind === "waiting") {
    lead = (
      <span className="flex h-4 w-4 shrink-0 items-center justify-center" aria-hidden>
        <span className="breathe h-[7px] w-[7px] rounded-full bg-vermilion" />
      </span>
    );
    title = (
      <span className="shrink-0 font-medium">
        <span className="text-vermilion">{t("Waiting for you")}</span>{" "}
        <span className="text-ink-2">{active.app}</span>
      </span>
    );
    tail = active.action ? <span className="min-w-0 truncate font-mono text-meta text-ink-3">{active.action}</span> : null;
  } else if (active?.kind === "thinking") {
    lead = <StepGlyph icon="thinking" marks={ctx.marks} />;
    title = <span className="shimmer-text shrink-0 font-medium">{t("Thinking")}</span>;
  } else if (active?.kind === "tool") {
    lead = <StepGlyph icon={active.icon} marks={ctx.marks} />;
    title = (
      <span className="shimmer-text shrink-0 font-medium">
        {active.verb} {active.app}
      </span>
    );
    tail = (
      <>
        {active.run ? <RunTail run={active.run} /> : null}
        {active.action && !(active.run && active.run.glance) ? (
          <span className="min-w-0 truncate font-mono text-meta text-ink-3">{active.action}</span>
        ) : null}
      </>
    );
  } else {
    lead = (
      <span className="flex shrink-0 items-center gap-1" aria-hidden>
        {summary.icons.map((ic) => (
          <StepGlyph key={ic} icon={ic} marks={ctx.marks} />
        ))}
      </span>
    );
    title = summary.verb ? (
      <span className="min-w-0 truncate font-medium">
        <span className="text-ink-3">{summary.verb}</span>{" "}
        <span className="text-ink-2 transition-colors duration-[160ms] group-hover/row:text-ink">{summary.label}</span>
      </span>
    ) : (
      <span className="min-w-0 truncate font-medium text-ink-3 transition-colors duration-[160ms] group-hover/row:text-ink">
        {summary.label}
      </span>
    );
    tail = (
      <>
        {summary.withheld ? <span className="shrink-0 text-meta text-vermilion">{t("Withheld")}</span> : null}
        {summary.cut ? (
          <span className="shrink-0 text-meta text-ink-3">{summary.cut === "denied" ? t("Skipped") : t("Stopped")}</span>
        ) : null}
      </>
    );
  }

  return (
    <div className="-mx-2 min-w-0">
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
        className="group/row flex h-8 w-full min-w-0 items-center gap-2 rounded-control px-2 text-left text-small transition-colors duration-[160ms] ease-quiet hover:bg-well"
      >
        {lead}
        {title}
        {tail}
        <span className="min-w-2 flex-1" />
        <span className="shrink-0 font-mono text-meta text-ink-3 tabular-nums">{t("{{count}} steps", { count: summary.steps })}</span>
        <ChevronRight
          size={14}
          className={`shrink-0 text-ink-3 transition-[transform,color] duration-[260ms] ease-quiet group-hover/row:text-ink motion-reduce:transition-colors ${
            open ? "rotate-90" : ""
          }`}
        />
      </button>
      {share != null ? <ProgressLine share={share} /> : null}
      {showSweep ? (
        <div className="mx-2 h-[2px] overflow-hidden rounded-full bg-pressed" aria-hidden>
          <div className="progress-sweep h-full rounded-full bg-emerald" />
        </div>
      ) : null}
      {preview ? (
        <div className="mr-2 ml-[15px] border-l border-line pt-1 pb-2 pl-4">
          <LiveTail live>{preview}</LiveTail>
        </div>
      ) : null}
      <Collapse open={open}>
        <div className="mr-2 ml-[15px] space-y-0.5 border-l border-line pt-0.5 pb-1 pl-4">
          {blocks.map((b) => {
            const node = renderBlock(b, ctx);
            if (!node) return null;
            return (
              <div key={b.key} className="min-w-0">
                {node}
              </div>
            );
          })}
        </div>
      </Collapse>
    </div>
  );
}
