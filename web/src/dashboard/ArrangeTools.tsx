import { ArrowLeft, ArrowRight, Trash2 } from "lucide-react";
import type { DashboardWidget } from "../gen/silo/v1/ui_pb";
import { t } from "../i18n.ts";
import { Tip } from "../Tip";
import type { Cols, Size } from "./widgets";

// ArrangeTools sit in a widget's header while editing layout: direct segmented
// width and height pickers, quick left/right nudge buttons, and a one-click
// remove (staged in the editor with Undo + Cancel).
export function ArrangeTools({
  w,
  cols,
  index,
  total,
  onSize,
  onMoveStep,
  onRemove,
}: {
  w: DashboardWidget;
  cols: Cols;
  index: number;
  total: number;
  onSize: (size: Size, rows: number) => void;
  onMoveStep: (delta: -1 | 1) => void;
  onRemove: () => void;
}) {
  const onHatch = w.kind === "app";
  const track = onHatch ? "bg-on-hatch/12" : "bg-well";
  const active = onHatch ? "bg-on-hatch text-hatch" : "bg-ink text-on-ink";
  const idle = onHatch ? "text-on-hatch/70 hover:text-on-hatch" : "text-ink-3 hover:text-ink";
  const iconBtn = `grid h-6 w-6 place-items-center rounded-[6px] transition-colors duration-[160ms] disabled:opacity-30 ${
    onHatch ? "text-on-hatch/75 hover:bg-on-hatch/12 hover:text-on-hatch" : "text-ink-3 hover:bg-well hover:text-ink"
  }`;

  const sizes: { key: Size; label: string; tip: string }[] =
    cols === 4
      ? [
          { key: "s", label: "S", tip: t("Small width") },
          { key: "m", label: "M", tip: t("Medium width") },
          { key: "l", label: "L", tip: t("Full width") },
        ]
      : cols === 2
        ? [
            { key: "m", label: "½", tip: t("Half width") },
            { key: "l", label: "1/1", tip: t("Full width") },
          ]
        : [];

  const curSize: Size = cols === 2 && w.size === "s" ? "m" : w.size === "s" || w.size === "l" ? w.size : "m";
  const curRows = w.rows === 2 ? 2 : 1;

  return (
    <div className="flex shrink-0 items-center gap-1.5">
      {total > 1 ? (
        <div className="flex items-center gap-0.5">
          <button
            type="button"
            disabled={index === 0}
            aria-label={t("Move earlier")}
            title={t("Move earlier")}
            onClick={() => onMoveStep(-1)}
            className={iconBtn}
          >
            <ArrowLeft size={12.5} />
          </button>
          <button
            type="button"
            disabled={index === total - 1}
            aria-label={t("Move later")}
            title={t("Move later")}
            onClick={() => onMoveStep(1)}
            className={iconBtn}
          >
            <ArrowRight size={12.5} />
          </button>
        </div>
      ) : null}

      {sizes.length ? (
        <div role="group" aria-label={t("Width")} className={`inline-flex h-6 items-center rounded-[7px] p-0.5 ${track}`}>
          {sizes.map((s) => {
            const on = curSize === s.key;
            return (
              <Tip key={s.key} content={s.tip}>
                <button
                  type="button"
                  aria-pressed={on}
                  onClick={() => onSize(s.key, curRows)}
                  className={`h-5 min-w-[22px] rounded-[5px] px-1.5 font-mono text-micro font-medium transition-colors duration-[160ms] ${on ? active : idle}`}
                >
                  {s.label}
                </button>
              </Tip>
            );
          })}
        </div>
      ) : null}

      {cols > 1 ? (
        <div role="group" aria-label={t("Height")} className={`inline-flex h-6 items-center rounded-[7px] p-0.5 ${track}`}>
          {([1, 2] as const).map((r) => {
            const on = curRows === r;
            return (
              <Tip key={r} content={r === 1 ? t("Standard height") : t("Double height")}>
                <button
                  type="button"
                  aria-pressed={on}
                  onClick={() => onSize(curSize, r)}
                  className={`h-5 rounded-[5px] px-1.5 font-mono text-micro font-medium transition-colors duration-[160ms] ${on ? active : idle}`}
                >
                  {r === 1 ? "1×" : "2×"}
                </button>
              </Tip>
            );
          })}
        </div>
      ) : null}

      <Tip content={t("Remove widget")}>
        <button
          type="button"
          aria-label={t("Remove widget")}
          onClick={onRemove}
          className={`grid h-6 w-6 place-items-center rounded-[6px] transition-colors duration-[160ms] ${
            onHatch ? "text-on-hatch/75 hover:bg-vermilion hover:text-on-accent" : "text-ink-3 hover:bg-vermilion-pale hover:text-vermilion"
          }`}
        >
          <Trash2 size={12.5} />
        </button>
      </Tip>
    </div>
  );
}
