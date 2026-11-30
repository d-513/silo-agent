import { digestLog, elapsed, lastLine, progressShare, progressWord, quietAfter, quietFor, terminalText } from "./liveRow.ts";

function eq<T>(got: T, want: T, what: string) {
  if (JSON.stringify(got) !== JSON.stringify(want)) throw new Error(`${what}: got ${JSON.stringify(got)}, want ${JSON.stringify(want)}`);
}

eq(terminalText("a\r\n 10%\r 50%\r100%\nb"), "a\n100%\nb", "redrawn bar");
eq(terminalText("plain\n"), "plain\n", "plain");
eq(lastLine("one\ntwo\n\n"), "two", "last non-empty line");
eq(lastLine("x\r 40%|####   \r 41%|####   "), "41%|####", "bar being drawn");
eq(lastLine(""), "", "nothing");
eq(lastLine("y".repeat(200), 10), "yyyyyyyyy…", "cut");
eq(elapsed(12_400), "12s", "seconds");
eq(elapsed(64_000), "1:04", "minutes");
eq(elapsed(3_723_000), "1:02:03", "hours");
eq(progressWord({ done: 42.4, total: 100, label: "" }), "42%", "percent");
eq(progressWord({ done: 3, total: 10, label: "rows" }), "3/10", "count of total");
eq(progressWord({ done: 7, total: 0, label: "" }), "7", "count");
eq(progressWord(undefined), "", "none");
eq(progressShare({ done: 3, total: 10, label: "" }), 0.3, "share");
eq(progressShare({ done: 30, total: 10, label: "" }), 1, "share capped");
eq(progressShare({ done: 3, total: 0, label: "" }), null, "no total");
eq(quietFor(100_000, 0, 100_000 - quietAfter), quietAfter, "quiet");
eq(quietFor(100_000, 90_000), 0, "not yet");
eq(quietFor(100_000), 0, "no times");
eq(
  digestLog("[Output: 3,201 lines, 80 KB. Shown: the first 40 lines. Full output: bot/output/ab12cd.log — page it with the read tool.]\nx"),
  "bot/output/ab12cd.log",
  "digest log",
);
eq(digestLog("plain output"), "", "not a digest");
console.log("liveRow ok");
