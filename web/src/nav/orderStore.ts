import { useSyncExternalStore } from "react";

// The order the reader dragged the sidebar's Bots and rooms into, per
// Workspace, kept in this browser. A list with none is sorted by its newest
// message (botOrder.ts).

export const orderKey = "silo.order";

export type Kind = "bots" | "rooms";
type Orders = Record<string, readonly string[]>;

const at = (spaceId: string, kind: Kind) => `${kind}:${spaceId}`;
const none: readonly string[] = [];

/** The orders a stored value holds; anything unreadable is none. */
export function storedOrders(raw: string | null): Orders {
  try {
    const v: unknown = JSON.parse(raw ?? "{}");
    if (!v || typeof v !== "object" || Array.isArray(v)) return {};
    return Object.fromEntries(Object.entries(v).filter((e): e is [string, string[]] => Array.isArray(e[1]) && e[1].length > 0 && e[1].every((x) => typeof x === "string")));
  } catch {
    return {};
  }
}

function read(): Orders {
  try {
    return storedOrders(localStorage.getItem(orderKey));
  } catch {
    return {};
  }
}

let orders = read();
const subs = new Set<() => void>();

/** Keep a list's order; an empty one goes back to the newest message first. */
export function setOrder(spaceId: string, kind: Kind, ids: readonly string[]) {
  const { [at(spaceId, kind)]: _, ...rest } = orders;
  orders = ids.length ? { ...rest, [at(spaceId, kind)]: ids } : rest;
  try {
    localStorage.setItem(orderKey, JSON.stringify(orders));
  } catch {
    // A browser that keeps nothing still orders for this visit.
  }
  subs.forEach((f) => f());
}

export function orderOf(spaceId: string, kind: Kind): readonly string[] {
  return orders[at(spaceId, kind)] ?? none;
}

const subscribe = (f: () => void) => {
  subs.add(f);
  return () => subs.delete(f);
};

export function useOrder(spaceId: string, kind: Kind): readonly string[] {
  return useSyncExternalStore(subscribe, () => orderOf(spaceId, kind));
}
