import { isGone, isSignedOut, isTransient } from "./errors.ts";
import { jobRunning, machineStarting } from "./statusLook.ts";

// queryPolicy.ts is the part of the query layer with no React and no generated
// code in it: when to retry, how fast to poll. It is unit tested with node.

/** Retry only a call that never reached a working CP, and only twice. */
export function retryable(failures: number, e: unknown): boolean {
  return failures < 2 && isTransient(e);
}

/** A Bot's row is polled fast until the box settles (online or stopped). */
export function botPollMs(bot: { machine: string } | undefined): number {
  return bot && !machineStarting(bot) ? 3000 : 500;
}

/**
 * A lead chat hears about its subagents through stream pings, so it only polls
 * while one runs (the tray's activity lines move). A subagent's own log has no
 * pings and polls the board slowly.
 */
export function subagentPollMs(agents: { running: boolean }[], lead: boolean): number | false {
  if (agents.some((a) => a.running)) return 2500;
  return lead ? false : 5000;
}

/** How often a chat's jobs are asked again: while one runs, so its card's
 * progress and last line move; never otherwise (a ping says when one ends). */
export function jobPollMs(jobs: { state: string }[]): number | false {
  return jobs.some(jobRunning) ? 2000 : false;
}

/** The list with `row` in place of the one sharing its id; unknown ids are not added. */
export function putRow<T extends { id: string }>(list: T[] | undefined, row: T): T[] | undefined {
  return list?.map((x) => (x.id === row.id ? row : x));
}

/** How soon a run stream reconnects after a clean end. */
export const STREAM_RETRY_MS = 800;

/**
 * The wait before a run stream reconnects after it failed with e, or false
 * to stop: the chat is gone or not ours (or the session ended), and asking
 * again will not change that. A CP that is down backs off to 8 s; any other
 * failure backs off further, so a broken stream is not asked every 800 ms.
 */
export function streamRetryMs(e: unknown, last: number): number | false {
  if (isGone(e) || isSignedOut(e)) return false;
  if (isTransient(e)) return Math.min(last * 2, 8000);
  return Math.min(last * 2, 30000);
}
