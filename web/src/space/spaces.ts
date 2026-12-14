import { useQuery } from "@connectrpc/connect-query";
import { useParams } from "@tanstack/react-router";
import { useEffect } from "react";
import { useBots } from "../bots";
import { fail } from "../errors";
import { UI, type Space } from "../gen/silo/v1/ui_pb";
import { botsKey, pickSpace, spaceKey, storedBots } from "./pick.ts";

// useSpaces is the Workspaces the user is in. Listing makes their first one,
// so it is never empty once it answers.
export function useSpaces() {
  const q = useQuery(UI.method.listSpaces, {}, { refetchInterval: 30_000 });
  return { spaces: q.data?.spaces ?? null, err: q.error ? fail(q.error) : "" };
}

function lastSpace(): string | null {
  try {
    return localStorage.getItem(spaceKey);
  } catch {
    return null;
  }
}

/** Remember a Workspace as the one to open next. */
export function rememberSpace(id: string) {
  try {
    localStorage.setItem(spaceKey, id);
  } catch {
    // Storage off: the console starts in the first Workspace.
  }
}

/** Forget the remembered Workspace (it was deleted). */
export function forgetSpace(id: string) {
  try {
    if (localStorage.getItem(spaceKey) === id) localStorage.removeItem(spaceKey);
  } catch {
    // Storage off: nothing was remembered.
  }
}

function readBots(): Record<string, string> {
  try {
    return storedBots(localStorage.getItem(botsKey));
  } catch {
    return {};
  }
}

function writeBots(v: Record<string, string>) {
  try {
    localStorage.setItem(botsKey, JSON.stringify(v));
  } catch {
    // Storage off: home opens the Bot at the top of the sidebar.
  }
}

/** The Bot last opened in a Workspace, in this browser. */
export function lastBot(spaceId: string): string | undefined {
  return readBots()[spaceId];
}

/** Remember a Bot as the one its Workspace opens on. */
export function rememberBot(spaceId: string, botId: string) {
  const v = readBots();
  if (v[spaceId] !== botId) writeBots({ ...v, [spaceId]: botId });
}

/** Forget a Bot that is gone (deleted, or no longer yours). */
export function forgetBot(botId: string) {
  const v = readBots();
  if (Object.values(v).includes(botId)) writeBots(Object.fromEntries(Object.entries(v).filter(([, id]) => id !== botId)));
}

/**
 * useCurrentSpace is the Workspace the console is in: the one a /w/ page
 * names, else the open Bot's, else the last one opened here, else the first.
 * It is remembered for the next visit.
 */
export function useCurrentSpace(): { space: Space | undefined; spaces: Space[] | null } {
  const { spaces } = useSpaces();
  const { bots } = useBots();
  const params = useParams({ strict: false }) as { spaceId?: string; botId?: string };
  const botSpace = params.botId ? bots?.find((b) => b.id === params.botId)?.spaceId : undefined;
  const ids = (spaces ?? []).map((s) => s.id);
  const id = pickSpace(ids, params.spaceId || botSpace, lastSpace());
  const space = spaces?.find((s) => s.id === id);
  useEffect(() => {
    if (!space) return;
    try {
      localStorage.setItem(spaceKey, space.id);
    } catch {
      // Storage off: the console starts in the first Workspace next time.
    }
  }, [space]);
  return { space, spaces };
}

/** canAdmin: the role may rename the Workspace and, later, manage its people. */
export function canAdmin(role: string | undefined) {
  return role === "owner" || role === "admin";
}

/** canBuild: the role may make Bots and use the hub (everyone but a guest). */
export function canBuild(role: string | undefined) {
  return !!role && role !== "guest";
}
