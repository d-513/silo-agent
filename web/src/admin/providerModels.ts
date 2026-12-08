import { msg, t } from "../i18n.ts";

// Pure helpers for a provider's model list (kept out of the component so node
// can test them).

/** A full id without its provider prefix: "openrouter/openai/gpt" → "openai/gpt". */
export function bareModel(id: string): string {
  const i = id.indexOf("/");
  return i < 0 ? id : id.slice(i + 1);
}

/** A context window in tokens as a short word: 400000 → "400k", 1000000 → "1M". */
export function fmtContext(tokens: number): string {
  if (!(tokens > 0)) return "";
  const trim = (n: number) => String(Math.round(n * 10) / 10);
  if (tokens >= 1_000_000) return `${trim(tokens / 1_000_000)}M`;
  if (tokens >= 1000) return `${Math.round(tokens / 1000)}k`;
  return String(tokens);
}

/** The models whose id or name holds every word of the query, in the list's order. */
export function filterModels<T extends { id: string; name: string }>(list: T[], query: string): T[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  if (words.length === 0) return list;
  return list.filter((m) => {
    const hay = `${m.id} ${m.name}`.toLowerCase();
    return words.every((w) => hay.includes(w));
  });
}

/** The kinds of model (the server's llm.Kinds), in the order Admin shows them. */
export type ModelKind = "text" | "decision" | "transcription" | "speech" | "embedding" | "image";

export const KINDS: ModelKind[] = ["text", "decision", "transcription", "speech", "embedding", "image"];

// What each allowlist is for, in the panel's own words.
export const ALLOWLISTS: Record<ModelKind, { title: string; note: string; none: string; example: string }> = {
  text: {
    title: msg("Allowed text models"),
    note: msg("Models that write. A chat's model menu and a Bot's default offer these, and a Bot may switch to any of them."),
    none: msg("No text models allowed yet."),
    example: msg("model name, e.g. gpt-5.6-luna"),
  },
  decision: {
    title: msg("Allowed decision models"),
    note: msg("Models that answer typed questions (yes or no, a choice, a score) with probabilities instead of text, in a fraction of a second. The Bot's decide tool may name any of these; a chat cannot use them."),
    none: msg("No decision models allowed yet. Without one the Bot has no decide tool."),
    example: msg("model name, e.g. jev-latest"),
  },
  transcription: {
    title: msg("Allowed speech-to-text models"),
    note: msg("Models that turn speech into text: dictation, the transcribe tool and what you say on a call."),
    none: msg("No speech-to-text models allowed yet."),
    example: msg("model name, e.g. openai/whisper-1"),
  },
  speech: {
    title: msg("Allowed speech models"),
    note: msg("Models that read text aloud: Read aloud and a Bot's voice on a call. Each Bot picks one of these and a voice."),
    none: msg("No speech models allowed yet."),
    example: msg("model name, e.g. hexgrad/kokoro-82m"),
  },
  embedding: {
    title: msg("Allowed embedding models"),
    note: msg("Models that turn text into vectors for search by meaning. Only the Embeddings job uses one."),
    none: msg("No embedding models allowed yet."),
    example: msg("model name, e.g. openai/text-embedding-3-small"),
  },
  image: {
    title: msg("Allowed image models"),
    note: msg("Models that make and edit pictures. A Bot's generate_image tool can name any of these."),
    none: msg("No image models allowed yet. Without one the Bot has no generate_image tool."),
    example: msg("model name, e.g. flux-3-image"),
  },
};

/** A listed model's kind; anything a provider does not mark is text. */
export function kindOf(m: { kind?: string }): ModelKind {
  return (KINDS as string[]).includes(m.kind ?? "") ? (m.kind as ModelKind) : "text";
}

/** The kinds a list holds, in registry order. */
export function kindsIn(list: { kind?: string }[]): ModelKind[] {
  return KINDS.filter((k) => list.some((m) => kindOf(m) === k));
}

/** A kind as a short word for a tab. */
export function kindWord(k: ModelKind): string {
  switch (k) {
    case "decision":
      return t("Decision", { context: "kind" });
    case "transcription":
      return t("Speech-to-text", { context: "kind" });
    case "speech":
      return t("Speech", { context: "kind" });
    case "embedding":
      return t("Embedding", { context: "kind" });
    case "image":
      return t("Image", { context: "kind" });
    default:
      return t("Text", { context: "kind" });
  }
}

/** The filter box's placeholder for a kind's list. */
export function filterWord(k: ModelKind, count: number): string {
  switch (k) {
    case "decision":
      return t("Filter {{count}} decision models", { count });
    case "transcription":
      return t("Filter {{count}} speech-to-text models", { count });
    case "speech":
      return t("Filter {{count}} speech models", { count });
    case "embedding":
      return t("Filter {{count}} embedding models", { count });
    case "image":
      return t("Filter {{count}} image models", { count });
    default:
      return t("Filter {{count}} text models", { count });
  }
}

/** The title of the button that takes a model off its kind's list. */
export function removeTitle(k: ModelKind): string {
  switch (k) {
    case "decision":
      return t("Remove from the allowed decision models");
    case "transcription":
      return t("Remove from the allowed speech-to-text models");
    case "speech":
      return t("Remove from the allowed speech models");
    case "embedding":
      return t("Remove from the allowed embedding models");
    case "image":
      return t("Remove from the allowed image models");
    default:
      return t("Remove from the allowed text models");
  }
}

/** The allowlist with `id` added at the end, or taken out; unchanged if there is nothing to do. */
export function withModel(allowed: string[], id: string, on: boolean): string[] {
  const has = allowed.includes(id);
  if (on) return has ? allowed : [...allowed, id];
  return has ? allowed.filter((m) => m !== id) : allowed;
}

/** The id a fast-mode model is allowed under (the server's llm.FastSuffix). */
export const FAST_SUFFIX = ":fast";

/**
 * The list with a fast-mode row after every model the provider says has one:
 * the same model at its premium price, allowed under id + ":fast".
 */
export function withFast<T extends { id: string; fast?: boolean }>(list: T[]): (T & { fastOf?: string })[] {
  return list.flatMap((m) => (m.fast && !m.id.endsWith(FAST_SUFFIX) ? [m, { ...m, id: m.id + FAST_SUFFIX, fast: false, fastOf: m.id }] : [m]));
}
