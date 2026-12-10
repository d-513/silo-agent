import assert from "node:assert/strict";
import { baseTracks, computeLayout, type LayoutItem } from "./layout.ts";

const w = (id: string, size: string, kind = "list", rows = 1): LayoutItem => ({ id, kind, size, rows });

assert.equal(baseTracks("s", 4), 3);
assert.equal(baseTracks("m", 4), 6);
assert.equal(baseTracks("l", 4), 12);
assert.equal(baseTracks("s", 2), 6);
assert.equal(baseTracks("m", 2), 6);
assert.equal(baseTracks("l", 2), 12);
assert.equal(baseTracks("s", 1), 12);

// 3 small widgets balance to thirds (4 + 4 + 4 = 12) instead of leaving a gap.
{
  const got = computeLayout([w("a", "s", "stat"), w("b", "s", "stat"), w("c", "s", "stat")], 4);
  assert.deepEqual(
    [got.a.cols, got.b.cols, got.c.cols],
    [4, 4, 4],
  );
}

// 1 small + 1 medium balance to 4 + 8 = 12.
{
  const got = computeLayout([w("a", "s", "stat"), w("b", "m", "list")], 4);
  assert.deepEqual([got.a.cols, got.b.cols], [4, 8]);
}

// 2 small widgets balance to 6 + 6 = 12.
{
  const got = computeLayout([w("a", "s", "stat"), w("b", "s", "stat")], 4);
  assert.deepEqual([got.a.cols, got.b.cols], [6, 6]);
}

// 4 small widgets stay 3 + 3 + 3 + 3 = 12.
{
  const got = computeLayout([w("a", "s", "stat"), w("b", "s", "stat"), w("c", "s", "stat"), w("d", "s", "stat")], 4);
  assert.deepEqual([got.a.cols, got.b.cols, got.c.cols, got.d.cols], [3, 3, 3, 3]);
}

// 3 medium widgets: first row 6 + 6, lone trailing list expands to 12.
{
  const got = computeLayout([w("a", "m", "list"), w("b", "m", "chart"), w("c", "m", "table")], 4);
  assert.deepEqual([got.a.cols, got.b.cols, got.c.cols], [6, 6, 12]);
}

// A lone stat widget stays at half width (6) so a single number does not stretch full width.
{
  const got = computeLayout([w("a", "s", "stat")], 4);
  assert.equal(got.a.cols, 6);
  const gotM = computeLayout([w("a", "m", "stat")], 4);
  assert.equal(gotM.a.cols, 6);
}

// 2-column layout: 2 widgets share 6+6, 1 trailing list expands to 12.
{
  const got = computeLayout([w("a", "s", "stat"), w("b", "m", "chart"), w("c", "m", "list")], 2);
  assert.deepEqual([got.a.cols, got.b.cols, got.c.cols], [6, 6, 12]);
}

// Narrow 1-column layout: every widget is full width (12) and 1 row.
{
  const got = computeLayout([w("a", "s", "stat", 2), w("b", "m", "list", 1)], 1);
  assert.deepEqual(got.a, { cols: 12, rows: 1 });
  assert.deepEqual(got.b, { cols: 12, rows: 1 });
}

// Multi-row layout keeps nominal tracks so CSS Grid dense packing fills alongside tall widgets.
{
  const got = computeLayout([w("a", "m", "timeline", 2), w("b", "s", "stat", 1), w("c", "s", "stat", 1)], 4);
  assert.deepEqual(got.a, { cols: 6, rows: 2 });
  assert.deepEqual(got.b, { cols: 3, rows: 1 });
  assert.deepEqual(got.c, { cols: 3, rows: 1 });
}

console.log("layout ok");
