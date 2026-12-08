import { msg } from "../i18n.ts";

// What a Bot's setup offer may fill in besides the provider's own fields: the
// add form's options, per kind (the server's setup.options holds the same
// list). Every value arrives as a string; a switch is "true" or "false".
export const formOptions = {
  connector: ["name", "default_mode", "expose_completion"],
  channel: ["name", "inbound", "enabled", "prompt"],
  drive: ["name", "read_only"],
} as const;

// What a Bot proposed for a connector of its own (kind custom_connector), read
// out of the offer's values: where it connects or what it runs, and the names
// of the credentials the server wants. Lists arrive as JSON text.
export type CustomProposal = {
  transport: "http" | "stdio";
  url: string;
  command: string;
  args: string[];
  needs: string[];
  description: string;
  defaultMode: string;
  exposeCompletion: boolean;
};

function listOf(json: string | undefined): string[] {
  if (!json) return [];
  try {
    const v: unknown = JSON.parse(json);
    return Array.isArray(v) ? v.filter((x): x is string => typeof x === "string") : [];
  } catch {
    return [];
  }
}

export function customProposal(options: Record<string, string> | undefined): CustomProposal {
  const o = options ?? {};
  return {
    transport: o.transport === "stdio" ? "stdio" : "http",
    url: o.url ?? "",
    command: o.command ?? "",
    args: listOf(o.args),
    needs: listOf(o.needs),
    description: o.description ?? "",
    defaultMode: o.default_mode ?? "",
    exposeCompletion: o.expose_completion === "true",
  };
}

// commandLine is a proposal as the one line the owner reads before agreeing
// to it: the address, or the command with its arguments, quoted where an
// argument has a space so its edges show.
export function commandLine(p: CustomProposal): string {
  if (p.transport === "http") return p.url;
  return [p.command, ...p.args.map((a) => (/[\s"']/.test(a) ? JSON.stringify(a) : a))].join(" ");
}

export type OfferKind = keyof typeof formOptions;

// What the offer card calls each of the form's options.
export const optionWord: Record<string, string> = {
  name: msg("Name"),
  default_mode: msg("Default rule"),
  expose_completion: msg("Also chat tools"),
  inbound: msg("Deliver messages to the Bot"),
  enabled: msg("Enabled"),
  prompt: msg("Prompt"),
  read_only: msg("Read-only"),
};

// splitPrefill splits an offer's values into the form's own options (`own`)
// and the provider's fields (`fields`).
export function splitPrefill<K extends OfferKind>(kind: K, prefill: Record<string, string> | undefined) {
  const keys: readonly string[] = formOptions[kind];
  const own: Partial<Record<(typeof formOptions)[K][number], string>> = {};
  const fields: Record<string, string> = {};
  for (const [k, v] of Object.entries(prefill ?? {})) {
    if (keys.includes(k)) own[k as (typeof formOptions)[K][number]] = v;
    else fields[k] = v;
  }
  return { own, fields };
}
