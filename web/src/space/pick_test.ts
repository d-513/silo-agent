import { eq } from "../testing.ts";
import { markOf, pickBot, pickSpace, storedBots } from "./pick.ts";

eq(pickSpace(["a", "b"], "b", "a"), "b", "the page's Workspace wins");
eq(pickSpace(["a", "b"], undefined, "b"), "b", "else the last opened");
eq(pickSpace(["a", "b"], undefined, "gone"), "a", "a last one no longer listed falls to the first");
eq(pickSpace(["a", "b"], undefined, null), "a", "nothing remembered is the first");
eq(pickSpace([], undefined, "a"), "", "nothing listed yet");

const b = (id: string, spaceId: string, lastMessageAt = "") => ({ id, spaceId, lastMessageAt });
const bots = [b("new", "s"), b("quiet", "s", "2026-01-01T00:00:00Z"), b("busy", "s", "2026-02-01T00:00:00Z"), b("else", "t", "2026-03-01T00:00:00Z")];
eq(pickBot(bots, "s", "quiet")?.id, "quiet", "the Bot last opened there");
eq(pickBot(bots, "s", undefined)?.id, "busy", "none remembered: the newest conversation, not the newest made");
eq(pickBot(bots, "s", undefined, ["quiet", "busy", "new"])?.id, "quiet", "or the top of the order dragged");
eq(pickBot(bots, "s", "gone")?.id, "busy", "a deleted one is passed over");
eq(pickBot(bots, "s", "else")?.id, "busy", "so is one that moved to another Workspace");
eq(pickBot(bots, "empty", "quiet")?.id, undefined, "a Workspace with no Bots");
eq([storedBots(null), storedBots("{"), storedBots("[1]"), storedBots('{"s":"a","t":3}')], [{}, {}, {}, { s: "a" }], "what is stored is read with care");

// The same cases as space.TestMark on the server.
eq(markOf("Acme labs"), "AL", "two words");
eq(markOf("garden"), "GA", "one word");
eq(markOf("Żółw ninja"), "ŻN", "letters beyond ASCII");
eq(markOf("x"), "X", "one letter");
eq(markOf("!!!"), "W", "no letters at all");
eq(markOf("Acme", "q"), "Q", "a given mark");
eq(markOf("Acme", "  -- "), "AC", "a given mark with no letters");
