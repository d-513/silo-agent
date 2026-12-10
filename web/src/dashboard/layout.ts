// Automatic 12-track Dashboard layout: turns widget sizes (s, m, l) and heights
// (1 or 2 rows) into balanced 12-column CSS Grid spans with no awkward orphan
// holes. Pure and node-tested in layout_test.ts.

import type { Cols } from "./widgets.ts";

export type LayoutItem = {
  id: string;
  kind: string;
  size: string;
  rows: number;
};

export type PlacedSpan = {
  /** Number of tracks on the 12-column CSS grid (1..12). */
  cols: number;
  /** Number of grid rows (1 or 2). */
  rows: number;
};

// Compact kinds look best capped at half width when alone on a row, so a single
// number or progress bar does not stretch across a 1400px monitor.
const COMPACT_KINDS = new Set(["stat", "progress"]);

/** Nominal tracks on a 12-column grid before row balancing. */
export function baseTracks(size: string, cols: Cols): number {
  if (cols === 1) return 12;
  if (cols === 2) return size === "l" ? 12 : 6;
  return size === "s" ? 3 : size === "l" ? 12 : 6;
}

/**
 * Distribute leftover columns across a single row of 1-row widgets so rows
 * feel intentional and balanced instead of leaving jagged gaps on the right:
 * - [s, s, s] (3+3+3) -> 4+4+4 (thirds)
 * - [s, m] (3+6)      -> 4+8   (one-third / two-thirds)
 * - [s, s] (3+3)      -> 6+6   (halves)
 * - [m] alone         -> 12    (or 6 for compact stat/progress)
 * - [s] alone         -> 6     (half, readable without over-stretching)
 */
function balanceRow(row: { item: LayoutItem; base: number }[], cols: Cols): number[] {
  const sum = row.reduce((acc, r) => acc + r.base, 0);
  if (sum >= 12 || cols === 1) return row.map((r) => r.base);

  if (row.length === 1) {
    const { item, base } = row[0];
    if (base <= 3) return [6];
    return [COMPACT_KINDS.has(item.kind) ? 6 : 12];
  }

  // Common 4-col combinations that divide 12 cleanly:
  // 3 + 3 = 6 -> 6 + 6
  // 3 + 3 + 3 = 9 -> 4 + 4 + 4
  // 3 + 6 = 9 -> 4 + 8
  const slack = 12 - sum;
  const out = row.map((r) => r.base);
  // Distribute slack proportionally to each item's base weight, preferring
  // clean integer shares.
  let remaining = slack;
  const shares = row.map((r) => (slack * r.base) / sum);
  for (let i = 0; i < row.length; i++) {
    const whole = Math.floor(shares[i]);
    out[i] += whole;
    remaining -= whole;
  }
  // Assign any remainder to the widest items first (largest fractional part,
  // then largest base).
  const order = row
    .map((r, i) => ({ i, frac: shares[i] - Math.floor(shares[i]), base: r.base }))
    .sort((a, b) => b.frac - a.frac || b.base - a.base);
  for (let k = 0; k < remaining; k++) {
    out[order[k % order.length].i] += 1;
  }
  return out;
}

/**
 * Compute the 12-track grid span for every widget in order.
 *
 * When a multi-row widget (rows === 2) is present, CSS Grid's dense packing
 * places adjacent 1-row widgets beside it across both rows, so those widgets
 * keep their nominal spans until the 2-row block clears. Pure 1-row runs are
 * grouped into rows and balanced automatically.
 */
export function computeLayout(widgets: LayoutItem[], cols: Cols): Record<string, PlacedSpan> {
  const out: Record<string, PlacedSpan> = {};
  if (!widgets.length) return out;

  const hasMultiRow = cols > 1 && widgets.some((w) => w.rows === 2);
  if (hasMultiRow) {
    // Keep nominal spans when tall widgets are active so dense packing aligns
    // cleanly along the 12-track columns, except when a single trailing row
    // is completely clear.
    for (const w of widgets) {
      out[w.id] = {
        cols: baseTracks(w.size, cols),
        rows: w.rows === 2 && cols > 1 ? 2 : 1,
      };
    }
    return out;
  }

  let row: { item: LayoutItem; base: number }[] = [];
  let rowSum = 0;

  const flush = () => {
    if (!row.length) return;
    const spans = balanceRow(row, cols);
    row.forEach((r, i) => {
      out[r.item.id] = { cols: spans[i], rows: 1 };
    });
    row = [];
    rowSum = 0;
  };

  for (const w of widgets) {
    const base = baseTracks(w.size, cols);
    if (row.length > 0 && rowSum + base > 12) {
      flush();
    }
    row.push({ item: w, base });
    rowSum += base;
    if (rowSum >= 12) {
      flush();
    }
  }
  flush();

  return out;
}
