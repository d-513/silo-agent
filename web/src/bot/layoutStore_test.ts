import { parseLayout, pin, unpin } from "./layoutStore.ts";
import { eq } from "../testing.ts";

// Pins were one list for every Bot; each Bot kept from then starts with it.
const old = parseLayout('{"pinned":["main","desktop"],"bots":{"a":{"order":["files"],"split":""}},"share":0.4}', null);
eq([old.bots.a.pinned, old.bots.a.order, old.share], [["main", "desktop"], ["files"], 0.4], "the shared pins move onto the Bot");

// Now each Bot has its own; an empty list is a choice, a missing one the default.
const own = parseLayout('{"bots":{"a":{"pinned":[]},"b":{"pinned":["files","main"]},"c":{}}}', null);
eq([own.bots.a.pinned, own.bots.b.pinned, own.bots.c.pinned], [[], ["files", "main"], ["dashboard", "main"]], "pins per Bot");
eq([parseLayout(null, '{"share":0.3}'), parseLayout("{", null)], [{ bots: {}, share: 0.3 }, { bots: {}, share: 0.5 }], "nothing kept, or nothing readable");

// Pinning on one Bot leaves the others alone.
const kept = new Map<string, string>();
Object.defineProperty(globalThis, "localStorage", { configurable: true, value: { getItem: (k: string) => kept.get(k) ?? null, setItem: (k: string, v: string) => kept.set(k, v) } });
pin("a", "files", "main");
unpin("b", "dashboard");
const now = parseLayout(kept.get("silo.layout") ?? null, null);
eq([now.bots.a.pinned, now.bots.b.pinned], [["dashboard", "files", "main"], ["main"]], "a pin is its Bot's");

console.log("ok");
