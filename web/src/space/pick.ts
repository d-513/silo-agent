// Which Workspace the console is in, and which Bot it opens. Pure, so node can test it (pick_test.ts).

import { arranged, byLastMessage } from "../nav/botOrder.ts";

/** The localStorage key of the Workspace last opened in this browser. */
export const spaceKey = "silo.space";

/**
 * The Workspace to show: the one the page names (a /w/ route or the open
 * Bot's), else the one last opened if it is still listed, else the first.
 * Empty while the list has not come.
 */
export function pickSpace(ids: readonly string[], named: string | undefined, last: string | null): string {
  if (named) return named;
  if (last && ids.includes(last)) return last;
  return ids[0] ?? "";
}

/** The localStorage key of the Bot last opened in each Workspace (its id by the Workspace's). */
export const botsKey = "silo.bots";

/** The last Bots a stored value holds; anything unreadable is none. */
export function storedBots(raw: string | null): Record<string, string> {
  try {
    const v: unknown = JSON.parse(raw ?? "{}");
    if (!v || typeof v !== "object" || Array.isArray(v)) return {};
    return Object.fromEntries(Object.entries(v).filter((e): e is [string, string] => typeof e[1] === "string" && e[1] !== ""));
  } catch {
    return {};
  }
}

/**
 * The Bot a Workspace opens on: the one last opened there if it is still in
 * it, else the one at the top of the sidebar (the first in the order the reader
 * dragged, else the newest message). Undefined
 * when the Workspace has none.
 */
export function pickBot<T extends { id: string; spaceId: string; lastMessageAt: string }>(bots: readonly T[], spaceId: string, last: string | undefined, order: readonly string[] = []): T | undefined {
  const here = bots.filter((b) => b.spaceId === spaceId);
  return here.find((b) => b.id === last) ?? arranged(byLastMessage(here), order)[0];
}

/** The letters a tile shows for a name, as the server makes them (space.Mark). */
export function markOf(name: string, given = ""): string {
  const letters = (s: string, n: number) =>
    Array.from(s)
      .filter((c) => /[\p{L}\p{N}]/u.test(c))
      .slice(0, n)
      .join("")
      .toUpperCase();
  const own = letters(given, 2);
  if (own) return own;
  const words = name.trim().split(/\s+/).filter(Boolean);
  if (words.length >= 2) {
    const two = letters(words[0], 1) + letters(words[1], 1);
    if (two) return two;
  }
  return letters(name, 2) || "W";
}
