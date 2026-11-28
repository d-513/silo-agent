// The model providers Silo speaks to, read at build time from the control
// plane's own registry (internal/llm/llm.go, `builtinProviders`), so the
// landing page never names a provider the code does not have or misses one
// it does. The build fails if the registry cannot be read: a section that
// quietly showed nothing would be worse.
import source from "../../../internal/llm/llm.go?raw";
import { PROVIDER_ICONS, type ProviderIcon } from "../../../web/src/admin/providerIcons.ts";

export const KINDS = [
  { id: "text", word: "Text", says: "Chat and tool calls" },
  { id: "decision", word: "Decisions", says: "Typed answers with probabilities" },
  { id: "transcription", word: "Speech to text", says: "Dictation, voice memos, calls" },
  { id: "speech", word: "Speech", says: "Read aloud and calls" },
  { id: "embedding", word: "Embeddings", says: "Memory and Knowledge search" },
  { id: "image", word: "Images", says: "Generate and edit pictures" },
] as const;

export type KindID = (typeof KINDS)[number]["id"];

export type Provider = {
  id: string;
  name: string;
  /** The registry's description, written for the operator. */
  description: string;
  kinds: KindID[];
  live: KindID[];
  fast: boolean;
  signIn: boolean;
  icon?: ProviderIcon;
};

// `KindText` → "text": the Go constants are the kind's id, capitalised.
const kindOf = (name: string) => name.replace(/^Kind/, "").toLowerCase() as KindID;
const list = (block: string, key: string) =>
  (block.match(new RegExp(`\\b${key}:\\s*\\[\\]string\\{([^}]*)\\}`))?.[1] ?? "")
    .split(",")
    .map((s) => s.trim())
    .filter(Boolean)
    .map(kindOf);

function read(): Provider[] {
  const ids = new Map([...source.matchAll(/^\s*(\w+)\s*=\s*"([a-z0-9]+)"\s*$/gm)].map((m) => [m[1], m[2]]));
  const known = new Set<string>(KINDS.map((k) => k.id));
  const out = source
    .split("desc: Descriptor{")
    .slice(1)
    .map((block) => {
      const ref = block.match(/\bID:\s*(\w+)/)?.[1] ?? "";
      const id = ids.get(ref) ?? "";
      const name = block.match(/\bName:\s*"([^"]+)"/)?.[1] ?? "";
      const description = block.match(/\bDescription:\s*"((?:[^"\\]|\\.)*)"/)?.[1] ?? "";
      // An empty Kinds means text only (Descriptor.Kinds).
      const kinds = list(block, "Kinds");
      const p: Provider = {
        id,
        name,
        description,
        kinds: kinds.length ? kinds : ["text"],
        live: list(block, "Live"),
        fast: /\bFast:\s*true/.test(block),
        signIn: /\bSignIn:\s*true/.test(block),
        icon: PROVIDER_ICONS[id],
      };
      if (!id || !name || [...p.kinds, ...p.live].some((k) => !known.has(k))) {
        throw new Error(`site: could not read a provider from internal/llm/llm.go (ID ${ref || "?"}): the registry's shape changed`);
      }
      return p;
    });
  if (out.length < 10) throw new Error(`site: read only ${out.length} providers from internal/llm/llm.go`);
  return out;
}

export const providers = read();
export const byID = new Map(providers.map((p) => [p.id, p]));

// What the readout says of each, for someone deciding whether Silo fits;
// the registry's own description (written for the operator) when unnamed.
export const SAYS: Record<string, string> = {
  openrouter: "Hundreds of models behind one key, and every kind of model Silo uses, decision models included.",
  openai: "GPT models, transcription that streams, voices, embeddings and GPT Image.",
  anthropic: "Claude through the native Messages API, with prompt-cache breakpoints.",
  claude: "Claude on your Claude subscription, through the official Claude Code program.",
  chatgpt: "OpenAI's models on your ChatGPT plan, through Sign in with ChatGPT.",
  local: "Any OpenAI-compatible server you host: Ollama, vLLM, LocalAI, Speaches, whisper.cpp.",
  typesafe: "Jev, a decision model: typed answers with probabilities in well under a second.",
  groq: "Open models on fast inference for a call's quick replies, and Whisper transcription.",
  cerebras: "Open models with a very short time to the first word.",
  deepgram: "Nova-3 and Flux transcription that streams, and Aura voices.",
  elevenlabs: "Voices with word timings, in many languages, and Scribe transcription.",
  cartesia: "Sonic voices that stay connected for a call, and Ink transcription.",
  inworld: "TTS 2 voices. Flash is among the fastest to the first sound.",
  soniox: "Live transcription in 60+ languages, switching between them mid-sentence.",
  assemblyai: "Streaming transcription that hears when you have finished speaking.",
  fal: "Hundreds of image models behind one key: FLUX, Nano Banana, Seedream, Ideogram.",
  replicate: "Image models by owner and name. Each one's inputs are read from its own schema.",
  bfl: "FLUX from its maker: FLUX 3, FLUX.2 and Kontext.",
  stability: "Stable Image Ultra and Core, and Stable Diffusion 3.5.",
  google: "Nano Banana: pictures made, edited and combined, good with text in an image.",
  xai: "Grok Imagine image models.",
};
export const says = (p: Provider) => SAYS[p.id] ?? p.description.split(/(?<=\.)\s/)[0];
