import { arranged, byLastMessage, landing, moved, shortWhen } from "./botOrder.ts";
import { eq } from "../testing.ts";

const bot = (id: string, lastMessageAt = "") => ({ id, lastMessageAt });
const ids = (xs: { id: string }[]) => xs.map((x) => x.id);

// Newest conversation first; the silent ones after, in the order they came.
eq(
  ids(byLastMessage([bot("new"), bot("old", "2026-11-01T10:00:00Z"), bot("fresh", "2026-11-14T10:00:00Z"), bot("newer")])),
  ["fresh", "old", "new", "newer"],
  "by last message",
);
eq(ids(byLastMessage([bot("a", "nonsense"), bot("b")])), ["a", "b"], "a bad time is no time");
eq(ids(byLastMessage([])), [], "none");

// The reader's own order wins; what it does not name comes first, as it came.
const abc = [bot("a"), bot("b"), bot("c"), bot("d")];
eq(ids(arranged(abc, ["c", "a", "gone"])), ["b", "d", "c", "a"], "dragged order");
eq(ids(arranged(abc, [])), ["a", "b", "c", "d"], "no order");
eq([moved([1, 2, 3], 0, 2), moved([1, 2, 3], 2, 0), moved([1, 2, 3], 1, 1)], [[2, 3, 1], [3, 1, 2], [1, 2, 3]], "moved");

// A dragged row lands past the rows whose middle its leading edge crossed; the
// second row here is the tall open one.
const rows = [{ top: 0, bottom: 50 }, { top: 52, bottom: 152 }, { top: 154, bottom: 204 }];
eq([landing(rows, 0, 0), landing(rows, 0, 51), landing(rows, 0, 53), landing(rows, 0, 130), landing(rows, 0, 999)], [0, 0, 1, 2, 2], "down");
eq([landing(rows, 2, -51), landing(rows, 2, -53), landing(rows, 2, -130), landing(rows, 1, -28)], [2, 1, 0, 0], "up");

// A row's time gets shorter the nearer it is.
const now = new Date(2026, 10, 15, 16, 0);
eq(shortWhen(new Date(2026, 10, 15, 9, 5).toISOString(), now, "en-GB"), "09:05", "today");
eq(shortWhen(new Date(2026, 10, 12, 9, 5).toISOString(), now, "en-GB"), "Thu", "this week");
eq(shortWhen(new Date(2026, 10, 3, 9, 5).toISOString(), now, "en-GB"), "3 Nov", "this year");
eq(shortWhen(new Date(2024, 10, 3, 9, 5).toISOString(), now, "en-GB"), "3 Nov 2024", "another year");
eq(shortWhen("", now), "", "no time");

console.log("ok");
