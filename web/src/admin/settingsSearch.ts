import { msg, t } from "../i18n.ts";
import { groupOf, HINTS, LABELS } from "./fields.ts";
import { accountsOf, isReady, JOBS, resolveJobs, type Job } from "./providerJobs.ts";
import { ALLOWLISTS, KINDS, type ModelKind } from "./providerModels.ts";
import { SECTIONS, type SectionId } from "./sections.ts";

// Pure settings search engine (no React, no protobuf runtime imports), so node
// can test every ranking, filter, alias and highlight edge case directly.

// Mirrors proto ConfigSource enum values.
export const SOURCE_DEFAULT = 1;
export const SOURCE_YAML = 2;
export const SOURCE_ENV = 3;
export const SOURCE_MACHINE = 4;

export type SettingsFilter = "all" | "unsaved" | "yaml" | "env" | "machine" | "restart";

export type FieldLike = {
  key: string;
  value: string;
  source: number;
  envName: string;
  secret: boolean;
  restartRequired: boolean;
  type: string;
};

export type SubFieldLike = {
  key: string;
  label: string;
  description: string;
};

export type ProviderLike = {
  id: string;
  name: string;
  description: string;
  fields: SubFieldLike[];
  kinds: string[];
  liveKinds: string[];
  signIn: boolean;
  signedIn: boolean;
};

export type EngineLike = {
  id: string;
  name: string;
  description: string;
  fields: SubFieldLike[];
};

export type DNSProviderLike = {
  id: string;
  name: string;
  description: string;
  fields: SubFieldLike[];
};

export type AllowedModelLike = {
  id: string;
  label: string;
};

export type ConnVarLike = {
  name: string;
  value: string;
  source: number;
  envName: string;
};

export type AutoenableLike = {
  identifiers: string[];
  source: number;
  envName: string;
};

export type SearchInput<
  F extends FieldLike = FieldLike,
  P extends ProviderLike = ProviderLike,
  E extends EngineLike = EngineLike,
  D extends DNSProviderLike = DNSProviderLike,
> = {
  query: string;
  filter: SettingsFilter;
  section?: SectionId | "";
  fields: F[];
  values: Record<string, string>;
  providers: P[];
  engines: E[];
  dnsProviders: D[];
  allowedOf: (kind: ModelKind) => AllowedModelLike[];
  connVars: ConnVarLike[];
  autoenable?: AutoenableLike;
};

export type FieldHit<F extends FieldLike = FieldLike> = {
  kind: "field";
  id: string;
  section: SectionId;
  groupTitle: string;
  label: string;
  hint: string;
  field: F;
  score: number;
  // Provider, search engine, or Caddy DNS provider that owns this field.
  owner?: { kind: "provider" | "search" | "dns"; id: string; name: string };
  // True when the field belongs to an unselected search engine or DNS provider.
  inactive?: boolean;
  // True when the user matched against the key or env var (so the UI highlights it).
  matchedKey?: boolean;
};

export type JobHit<F extends FieldLike = FieldLike> = {
  kind: "job";
  id: string;
  section: "models";
  groupTitle: string;
  label: string;
  hint: string;
  job: Job;
  field?: F;
  score: number;
};

export type ProviderHit<P extends ProviderLike = ProviderLike> = {
  kind: "provider";
  id: string;
  section: "models";
  groupTitle: string;
  label: string;
  hint: string;
  provider: P;
  ready: boolean;
  score: number;
};

export type AllowlistHit = {
  kind: "allowlist";
  id: string;
  section: "models";
  groupTitle: string;
  label: string;
  hint: string;
  modelKind: ModelKind;
  totalModels: number;
  matchedModels: string[];
  score: number;
};

export type PanelId =
  | "operator-rules"
  | "connector-vars"
  | "autoenable"
  | "gateway"
  | "threat-lists"
  | "caddy-health"
  | "search-try"
  | "oidc-redirect"
  | "yaml";

export type PanelHit = {
  kind: "panel";
  id: string;
  panel: PanelId;
  section: SectionId;
  groupTitle: string;
  label: string;
  hint: string;
  detail?: string;
  score: number;
};

export type SearchHit<F extends FieldLike = FieldLike, P extends ProviderLike = ProviderLike> =
  | FieldHit<F>
  | JobHit<F>
  | ProviderHit<P>
  | AllowlistHit
  | PanelHit;

export type SearchSectionGroup<F extends FieldLike = FieldLike, P extends ProviderLike = ProviderLike> = {
  section: SectionId;
  label: string;
  topScore: number;
  hits: SearchHit<F, P>[];
};

export type FilterCounts = {
  unsaved: number;
  yaml: number;
  env: number;
  machine: number;
  restart: number;
};

export type SearchResult<F extends FieldLike = FieldLike, P extends ProviderLike = ProviderLike> = {
  active: boolean;
  filter: SettingsFilter;
  // Filter parsed from an @tag in the query, when any.
  tagFilter: SettingsFilter | null;
  terms: string[];
  rawTerms: string[];
  total: number;
  groups: SearchSectionGroup<F, P>[];
  bySection: Partial<Record<SectionId, number>>;
  counts: FilterCounts;
};

// Maps groupOf(key) to its Admin → Settings section and group heading.
export const GROUP_META: Record<string, { section: SectionId; title: string }> = {
  https: { section: "https", title: msg("Certificates") },
  models: { section: "models", title: msg("Jobs") },
  voice_models: { section: "models", title: msg("Jobs") },
  voice: { section: "voice", title: msg("Voice") },
  voice_network: { section: "voice", title: msg("Call network") },
  memory: { section: "memory", title: msg("Memory") },
  knowledge: { section: "memory", title: msg("Knowledge") },
  tunnels: { section: "tunnels", title: msg("Tunnels") },
  content: { section: "tunnels", title: msg("Content host") },
  artifacts: { section: "runs", title: msg("Artifacts") },
  maps: { section: "runs", title: msg("Maps") },
  mail: { section: "mail", title: msg("Mail") },
  context: { section: "runs", title: msg("Context") },
  runs: { section: "runs", title: msg("Runs") },
  changes: { section: "runs", title: msg("Workspace changes") },
  filter: { section: "runs", title: msg("Output filter") },
  rules: { section: "rules", title: msg("Policy") },
  containers: { section: "server", title: msg("Containers") },
  providers: { section: "models", title: msg("Providers") },
  search: { section: "search", title: msg("Engine") },
  reader: { section: "search", title: msg("Reading pages") },
  bootstrap: { section: "signin", title: msg("Bootstrap") },
  network: { section: "network", title: msg("Network filter") },
  outbound: { section: "connectors", title: msg("Outbound connections") },
  auth: { section: "signin", title: msg("Password sign-in") },
  oidc: { section: "signin", title: msg("OIDC") },
  server: { section: "server", title: msg("Server") },
};

const JOB_KEYS = new Set(JOBS.map((j) => j.key));

// High-signal domain synonyms operators type when looking for a setting.
const KEY_ALIASES: Record<string, string> = {
  http_addr: "port bind listen host address server",
  public_url: "domain origin host url address external",
  cp_url: "control plane worker url internal",
  cp_network: "docker podman container network bridge",
  worker_addr: "port worker sidecar bridge",
  database_url: "postgres postgresql db pgvector sql dsn connection",
  data_dir: "storage disk path directory folder volume",
  debug: "logs logging verbose trace",
  docker_host: "podman socket container engine runtime",
  bot_image: "container docker podman tag version",
  mcp_stdio_image: "container docker podman sidecar mcp",
  "images.pull": "registry download update policy",
  "bot_limits.memory_mb": "ram oom cgroup limit mem container",
  "bot_limits.pids": "threads fork bomb limit ulimit processes",
  "drives.image": "rclone fuse sidecar container",
  "drives.mount_root": "rclone path folder volume",
  "drives.cache_max_size": "disk cache rclone storage",
  "caddy.admin": "ssl tls https cert certificate reverse proxy",
  "caddy.upstream": "ssl tls https reverse proxy container",
  "caddy.mode": "ssl tls https cert certificate letsencrypt acme ca",
  "caddy.email": "ssl tls https letsencrypt acme expiry",
  "caddy.dns_provider": "ssl tls https letsencrypt acme wildcard dns challenge",
  "caddy.dns_resolvers": "ssl tls https dns propagation nameserver",
  "auth.password": "login credentials local auth",
  "auth.trusted_proxies": "reverse proxy x-forwarded-for nginx traefik caddy cloudflare rate limit ip",
  "auth.host_cookie": "session cookie security csrf samesite subdomain",
  "oidc.issuer": "sso oauth openid login single sign on authentik keycloak okta google entra authelia",
  "oidc.client_id": "sso oauth openid login single sign on",
  "oidc.client_secret": "sso oauth openid login single sign on",
  "oidc.scopes": "sso oauth openid groups claims",
  "oidc.label": "sso oauth openid button login",
  "oidc.auto_create": "sso oauth openid signup register provisioning",
  "oidc.trust_email": "sso oauth openid verified email",
  "oidc.allowed_domains": "sso oauth openid restrict email domain",
  "oidc.groups_claim": "sso oauth openid role claim",
  "oidc.admin_group": "sso oauth openid role administrator",
  "bootstrap.email": "first admin initial setup root account",
  "bootstrap.password": "first admin initial setup root account",
  "egress.enabled": "firewall proxy network filter internet isolation",
  "egress.image": "firewall gateway container proxy",
  "egress.subnet_pool": "cidr ip range subnet network",
  "egress.block": "firewall blacklist blocklist deny host domain ip cidr",
  "egress.trust": "firewall whitelist allowlist bypass internal registry",
  "egress.pass": "firewall passthrough websocket tls bypass",
  "egress.feeds": "threat intelligence spamhaus hagezi malware reputation blocklist",
  "egress.dns": "nameserver resolver dns",
  "egress.block_private": "lan local network private ip internal nas homelab tailscale firewall egress allow",
  "egress.allow": "lan local network private ip internal nas homelab tailscale exception allowlist egress",
  "outbound.block_private": "ssrf private ip localhost internal firewall",
  "outbound.allow": "ssrf private ip localhost exception allowlist",
  "search.engine": "web search google duckduckgo searxng brave exa scraper",
  "reader.render": "web fetch scrape browser lightpanda js javascript",
  "reader.block_private": "ssrf private ip localhost internal firewall",
  "reader.allow": "ssrf private ip localhost exception allowlist",
  "reader.github_token": "gh pat rate limit api token",
  "memory.in_prompt": "long term recall facts preferences lessons",
  "memory.collect": "long term recall idle background",
  "memory.infer": "implicit preferences lessons",
  "knowledge.enabled": "rag documents files index search_docs vector embeddings",
  "knowledge.sync_interval": "rag documents reindex polling schedule",
  "knowledge.ocr": "tesseract pdf scan image text recognition",
  "context.window": "tokens limit prompt size",
  "context.compact_at": "summarize compaction threshold tokens",
  "runs.max_duration": "timeout limit runtime max time",
  "changes.enabled": "git diff snapshot undo history rollback",
  "changes.max_file_mb": "diff snapshot file size limit",
  "changes.keep_days": "diff snapshot retention ttl cleanup",
  "artifacts.max_mb": "quota disk storage versions",
  "maps.tiles": "basemap tile server openfreemap openstreetmap osm geography",
  "maps.glyphs": "fonts labels names basemap",
  "maps.cache_mb": "tiles disk storage quota",
  "filter.enabled": "prompt injection security guardrail untrusted sanitize",
  "filter.max_chars": "prompt injection size limit",
  "rules.approval_policy": "guardrail auto approve safety",
  "rules.output_policy": "guardrail prompt injection untrusted malicious",
  "tunnels.enabled": "ngrok preview port forward expose",
  "content.host": "wildcard domain subdomain apps share links tunnels",
  "content.scheme": "http https tls reverse proxy links",
  "mail.enabled": "smtp email inbox receive",
  "mail.domain": "smtp email mx domain address",
  "mail.addr": "smtp port listen bind 25",
  "mail.max_size_mb": "smtp email attachment size limit",
  "mail.tls_cert": "smtp starttls ssl cert certificate",
  "mail.tls_key": "smtp starttls ssl private key",
  "voice.enabled": "tts stt speech audio call talk read aloud mic microphone",
  "voice.max_minutes": "call timeout duration limit",
  "voice.idle_minutes": "call silence timeout hangup",
  "voice.opus_library": "codec audio libopus",
  "voice.webrtc.udp_port": "call audio port firewall nat rtc",
  "voice.webrtc.tcp_port": "call audio port firewall fallback rtc",
  "voice.webrtc.public_ips": "call nat external ip address rtc",
  "voice.webrtc.ice_servers": "turn stun nat firewall rtc",
  // Model jobs
  model: "llm default chat text ai",
  model_title: "naming summary chat title",
  model_subagent: "agent delegate parallel worker",
  model_memory: "facts recall background",
  model_approval: "auto approve guardrail judge",
  model_filter: "prompt injection output check judge",
  model_voice: "talker call realtime fast speech",
  transcribe_model: "stt whisper speech to text dictation mic microphone audio",
  "voice.transcribe_model": "stt live realtime call speech to text",
  "voice.speech_model": "tts voice read aloud audio",
  model_decision: "classifier decide typed probability",
  embedding_model: "vectors rag semantic search memory knowledge",
  model_image: "picture photo draw flux generate edit",
};

const TAG_MAP: Record<string, SettingsFilter> = {
  unsaved: "unsaved",
  dirty: "unsaved",
  changed: "yaml",
  yaml: "yaml",
  modified: "yaml",
  custom: "yaml",
  env: "env",
  locked: "env",
  machine: "machine",
  restart: "restart",
};

/** Lowercases and folds diacritics (including Polish ł and German ß) for accent-insensitive search. */
export function normalize(s: string): string {
  return s
    .replace(/[łŁ]/g, "l")
    .replace(/ß/g, "ss")
    .normalize("NFD")
    .replace(/[\u0300-\u036f]/g, "")
    .toLowerCase();
}

/** Removes recognized @filter tokens from a query string while keeping plain search terms. */
export function stripFilterTags(raw: string): string {
  return raw
    .trim()
    .split(/\s+/)
    .filter((part) => !(part.startsWith("@") && part.length > 1 && part.slice(1).toLowerCase() in TAG_MAP))
    .join(" ");
}

/** Extracts optional @filter tags and remaining search terms from raw input. */
export function parseQuery(raw: string): { tagFilter: SettingsFilter | null; terms: string[]; rawTerms: string[]; phrase: string } {
  let tagFilter: SettingsFilter | null = null;
  const rawTerms: string[] = [];
  const terms: string[] = [];
  for (const part of raw.trim().split(/\s+/)) {
    if (!part) continue;
    if (part.startsWith("@") && part.length > 1) {
      const mapped = TAG_MAP[part.slice(1).toLowerCase()];
      if (mapped) {
        tagFilter = mapped;
        continue;
      }
    }
    const norm = normalize(part);
    if (!norm) continue;
    rawTerms.push(part);
    terms.push(norm);
  }
  return { tagFilter, terms, rawTerms, phrase: terms.join(" ") };
}

/** Bounded Damerau-Levenshtein distance (returns > max early when exceeded). */
export function damerauDist(a: string, b: string, max: number): number {
  const al = a.length;
  const bl = b.length;
  if (Math.abs(al - bl) > max) return max + 1;
  if (al === 0) return bl;
  if (bl === 0) return al;

  let prev2 = new Array<number>(bl + 1);
  let prev = new Array<number>(bl + 1);
  let curr = new Array<number>(bl + 1);
  for (let j = 0; j <= bl; j++) prev[j] = j;

  for (let i = 1; i <= al; i++) {
    curr[0] = i;
    let rowMin = i;
    for (let j = 1; j <= bl; j++) {
      const cost = a[i - 1] === b[j - 1] ? 0 : 1;
      let d = Math.min(prev[j] + 1, curr[j - 1] + 1, prev[j - 1] + cost);
      if (i > 1 && j > 1 && a[i - 1] === b[j - 2] && a[i - 2] === b[j - 1]) {
        d = Math.min(d, prev2[j - 2] + 1);
      }
      curr[j] = d;
      if (d < rowMin) rowMin = d;
    }
    if (rowMin > max) return max + 1;
    const tmp = prev2;
    prev2 = prev;
    prev = curr;
    curr = tmp;
  }
  return prev[bl];
}

const SEP = /[\s._\-/():,]+/;

function isBoundaryChar(ch: string): boolean {
  return ch === "" || /[\s._\-/():,]/.test(ch);
}

// Scores how strongly `term` matches normalized `hay` (0 = no match, up to 1.0).
function scoreField(hay: string, term: string, opts: { allowSubstring: boolean; allowFuzzy: boolean }): number {
  if (!hay || !term) return 0;
  if (hay === term) return 1;
  if (hay.startsWith(term)) return 0.88;

  const idx = hay.indexOf(term);
  if (idx >= 0) {
    // Check if any occurrence starts on a word/key boundary.
    let pos = idx;
    while (pos >= 0) {
      if (pos === 0 || isBoundaryChar(hay[pos - 1])) return 0.76;
      pos = hay.indexOf(term, pos + 1);
    }
    return opts.allowSubstring ? 0.52 : 0;
  }

  // Also check with dots/underscores/hyphens collapsed to spaces for multi-segment terms.
  if (term.includes("_") || term.includes(".") || term.includes("-")) {
    const looseTerm = term.replace(/[._-]+/g, " ");
    const looseHay = hay.replace(/[._-]+/g, " ");
    if (looseHay.includes(looseTerm)) return 0.65;
  }

  if (!opts.allowFuzzy || term.length < 4) return 0;
  const maxErr = term.length >= 7 ? 2 : 1;
  let best = 0;
  for (const w of hay.split(SEP)) {
    if (w.length < 3) continue;
    // Direct word typo match (e.g. "datbase" → "database").
    const d = damerauDist(term, w, maxErr);
    if (d <= maxErr) {
      best = Math.max(best, d === 1 ? 0.34 : 0.24);
      continue;
    }
    // Prefix typo match for partial words (e.g. "embeding" → "embeddings", "transcrib" → "transcribe").
    if (w.length > term.length && term.length >= 5) {
      const pd = damerauDist(term, w.slice(0, term.length), 1);
      if (pd <= 1) best = Math.max(best, 0.26);
    }
  }
  return best;
}

type SearchDoc = {
  label: string;
  enLabel: string;
  key: string;
  envName: string;
  group: string;
  section: string;
  hint: string;
  enHint: string;
  value: string;
  aliases: string;
};

// Scores a document against parsed terms. Every term must match (AND semantics).
function scoreDoc(doc: SearchDoc, terms: string[], phrase: string): { score: number; matchedKey: boolean } {
  if (terms.length === 0) return { score: 1, matchedKey: false };
  let total = 0;
  let matchedKey = false;

  for (const term of terms) {
    const len = term.length;
    const allowSub = len >= 2;
    const allowBody = len >= 3;
    const allowFuzzy = len >= 4;

    const sLabel = scoreField(doc.label, term, { allowSubstring: allowSub, allowFuzzy });
    const sEnLabel = doc.enLabel && doc.enLabel !== doc.label ? scoreField(doc.enLabel, term, { allowSubstring: allowSub, allowFuzzy }) : 0;
    const sKey = scoreField(doc.key, term, { allowSubstring: allowSub, allowFuzzy });
    const sEnv = scoreField(doc.envName, term, { allowSubstring: allowSub, allowFuzzy: false });
    const sGroup = scoreField(doc.group, term, { allowSubstring: allowBody, allowFuzzy });
    const sSec = scoreField(doc.section, term, { allowSubstring: allowBody, allowFuzzy: false });
    const sHint = allowBody ? scoreField(doc.hint, term, { allowSubstring: true, allowFuzzy }) : 0;
    const sEnHint = allowBody && doc.enHint && doc.enHint !== doc.hint ? scoreField(doc.enHint, term, { allowSubstring: true, allowFuzzy }) : 0;
    const sVal = allowBody ? scoreField(doc.value, term, { allowSubstring: true, allowFuzzy: false }) : 0;
    const sAlias = allowBody || len === 2 ? scoreField(doc.aliases, term, { allowSubstring: len >= 3, allowFuzzy }) : 0;

    const best = Math.max(
      sLabel * 110,
      sKey * 105,
      sEnv * 100,
      sEnLabel * 92,
      sGroup * 62,
      sSec * 52,
      sVal * 48,
      sAlias * 44,
      sHint * 40,
      sEnHint * 34,
    );
    if (best <= 0) return { score: 0, matchedKey: false };

    if ((sKey > 0 || sEnv > 0) && sLabel < 0.7 && sEnLabel < 0.7) matchedKey = true;
    total += best;
  }

  // Exact multi-word phrase bonus.
  if (terms.length > 1 && phrase) {
    if (doc.label.includes(phrase) || doc.enLabel.includes(phrase)) total += 28;
    else if (doc.hint.includes(phrase) || doc.enHint.includes(phrase)) total += 14;
  }

  return { score: total, matchedKey };
}

/** Splits display text into highlighted / plain segments matching any search term (diacritic-insensitive). */
export function highlightSegments(text: string, terms: string[]): { text: string; hit: boolean }[] {
  const clean = terms.filter((w) => w.length > 0);
  if (!text || clean.length === 0) return [{ text, hit: false }];

  // Build normalized string alongside original index map so diacritics stay exact.
  let norm = "";
  const map: number[] = [];
  for (let i = 0; i < text.length; i++) {
    const ch = text[i];
    const n = normalize(ch);
    for (let k = 0; k < n.length; k++) {
      norm += n[k];
      map.push(i);
    }
  }

  const ranges: [number, number][] = [];
  for (const term of clean) {
    let from = 0;
    while (from < norm.length) {
      const at = norm.indexOf(term, from);
      if (at < 0) break;
      const start = map[at];
      const end = map[at + term.length - 1] + 1;
      ranges.push([start, end]);
      from = at + term.length;
    }
  }
  if (ranges.length === 0) return [{ text, hit: false }];

  ranges.sort((a, b) => a[0] - b[0] || b[1] - a[1]);
  const merged: [number, number][] = [];
  for (const r of ranges) {
    const last = merged[merged.length - 1];
    if (last && r[0] <= last[1]) last[1] = Math.max(last[1], r[1]);
    else merged.push([r[0], r[1]]);
  }

  const out: { text: string; hit: boolean }[] = [];
  let cur = 0;
  for (const [s, e] of merged) {
    if (s > cur) out.push({ text: text.slice(cur, s), hit: false });
    out.push({ text: text.slice(s, e), hit: true });
    cur = e;
  }
  if (cur < text.length) out.push({ text: text.slice(cur), hit: false });
  return out;
}

function isFieldUnsaved(f: FieldLike, values: Record<string, string>): boolean {
  if (f.source === SOURCE_ENV) return false;
  return (values[f.key] ?? f.value) !== f.value;
}

function matchesFieldFilter(f: FieldLike, values: Record<string, string>, filter: SettingsFilter): boolean {
  switch (filter) {
    case "all":
      return true;
    case "unsaved":
      return isFieldUnsaved(f, values);
    case "yaml":
      return f.source === SOURCE_YAML;
    case "env":
      return f.source === SOURCE_ENV;
    case "machine":
      return f.source === SOURCE_MACHINE;
    case "restart":
      return f.restartRequired;
  }
}

function fieldDisplay(
  key: string,
  engines: EngineLike[],
  providers: ProviderLike[],
  dns: DNSProviderLike[],
): {
  label: string;
  enLabel: string;
  hint: string;
  enHint: string;
  owner?: { kind: "provider" | "search" | "dns"; id: string; name: string };
} {
  if (LABELS[key]) {
    const enLabel = LABELS[key];
    const enHint = HINTS[key] ?? "";
    return { label: t(enLabel), enLabel, hint: enHint ? t(enHint) : "", enHint };
  }
  const d = /^caddy\.dns\.(.+)\.(.+)$/.exec(key);
  if (d) {
    const prov = dns.find((x) => x.id === d[1]);
    const f = prov?.fields.find((x) => x.key === d[2]);
    const l = f?.label || d[2];
    return {
      label: l,
      enLabel: l,
      hint: f?.description || "",
      enHint: f?.description || "",
      owner: prov ? { kind: "dns", id: prov.id, name: prov.name } : { kind: "dns", id: d[1], name: d[1] },
    };
  }
  const p = /^providers\.(.+)\.(.+)$/.exec(key);
  if (p) {
    const prov = providers.find((x) => x.id === p[1]);
    const f = prov?.fields.find((x) => x.key === p[2]);
    const l = f?.label || p[2];
    return {
      label: l,
      enLabel: l,
      hint: f?.description || "",
      enHint: f?.description || "",
      owner: prov ? { kind: "provider", id: prov.id, name: prov.name } : { kind: "provider", id: p[1], name: p[1] },
    };
  }
  const s = /^search\.(.+)\.(.+)$/.exec(key);
  if (s) {
    const eng = engines.find((x) => x.id === s[1]);
    const f = eng?.fields.find((x) => x.key === s[2]);
    const l = f?.label || s[2];
    return {
      label: l,
      enLabel: l,
      hint: f?.description || "",
      enHint: f?.description || "",
      owner: eng ? { kind: "search", id: eng.id, name: eng.name } : { kind: "search", id: s[1], name: s[1] },
    };
  }
  return { label: key, enLabel: key, hint: "", enHint: "" };
}

type PanelDef = {
  panel: PanelId;
  section: SectionId;
  title: string;
  hint: string;
  aliases: string;
};

const PANELS: PanelDef[] = [
  {
    panel: "operator-rules",
    section: "rules",
    title: msg("Operator rules"),
    hint: msg("A rule here applies to every Bot, on top of whatever its owner set. A locked row is a floor: an owner may make it stricter, never looser. An unlocked one is only a default the owner overrides. Use * as the action to cover a whole connector."),
    aliases: "guardrail floor allow auto ask deny pass check flag withhold connector action lock",
  },
  {
    panel: "connector-vars",
    section: "connectors",
    title: msg("Connector variables"),
    hint: msg("Use these in a connector URL, headers, OAuth fields, command, arguments, or env values as ${NAME}."),
    aliases: "connector_vars env template placeholder variable",
  },
  {
    panel: "autoenable",
    section: "connectors",
    title: msg("On every new bot"),
    hint: msg("Library connectors every new Bot starts with, on top of the ones switched on in the Connectors Library. Removing one from a Bot does not re-add it."),
    aliases: "autoenable_connectors default connectors new bot preset",
  },
  {
    panel: "gateway",
    section: "network",
    title: msg("Gateway certificate"),
    hint: msg("Rotating makes a new certificate for the gateway, which signs with it at once. A running machine or connector sidecar still trusts the old one, so HTTPS through the gateway fails there until its next start, which recreates it with the new certificate (files, drives and caches are kept)."),
    aliases: "egress gateway ca rotate fingerprint tls ssl status dns",
  },
  {
    panel: "threat-lists",
    section: "network",
    title: msg("Threat lists"),
    hint: msg("What the gateway blocks by reputation, and when each list was last loaded."),
    aliases: "egress feeds spamhaus hagezi emerging threats malware blocklist reputation",
  },
  {
    panel: "caddy-health",
    section: "https",
    title: msg("What Caddy serves"),
    hint: msg("Silo compares this with Caddy every 15 seconds and loads it again when they differ. Install the root certificate on a device to trust Silo's own certificates there."),
    aliases: "root certificate ca download ssl tls https status proxy",
  },
  {
    panel: "search-try",
    section: "search",
    title: msg("Sources"),
    hint: msg("The sites the Built-in Scraper asks, as this server has seen them since it started. One that refuses is left alone for a while and the others answer in its place."),
    aliases: "try a search test search scraper health",
  },
  {
    panel: "oidc-redirect",
    section: "signin",
    title: msg("Redirect URI"),
    hint: msg("Register this at the provider. It follows the Public URL under Server."),
    aliases: "oidc callback url sso oauth check discovery",
  },
  {
    panel: "yaml",
    section: "yaml",
    title: "silo.yaml",
    hint: msg("Everything the other pages edit, as one file."),
    aliases: "raw config file yaml editor source",
  },
];

/** Searches every setting, model job, provider, allowlist and panel in Admin → Settings. */
export function searchSettings<
  F extends FieldLike = FieldLike,
  P extends ProviderLike = ProviderLike,
  E extends EngineLike = EngineLike,
  D extends DNSProviderLike = DNSProviderLike,
>(input: SearchInput<F, P, E, D>): SearchResult<F, P> {
  const parsed = parseQuery(input.query);
  const filter: SettingsFilter = parsed.tagFilter ?? input.filter;
  const active = parsed.terms.length > 0 || filter !== "all";

  const fieldByKey = new Map(input.fields.map((f) => [f.key, f]));
  const sectionLabels = new Map<SectionId, { label: string; enLabel: string; note: string }>(
    SECTIONS.map((s) => [s.id, { label: t(s.label), enLabel: s.label, note: t(s.note) }]),
  );

  const activeEngine = input.values["search.engine"] || input.engines[0]?.id || "";
  const caddyMode = input.values["caddy.mode"] || "auto";
  const caddyAcme = caddyMode === "auto" || caddyMode === "acme";
  const activeDNS = caddyAcme ? input.values["caddy.dns_provider"] || "" : "";

  // Tally status filter counts across all text-matching fields/jobs (or all fields when query is empty).
  const counts: FilterCounts = { unsaved: 0, yaml: 0, env: 0, machine: 0, restart: 0 };
  const tallyField = (f: FieldLike) => {
    if (isFieldUnsaved(f, input.values)) counts.unsaved++;
    if (f.source === SOURCE_YAML) counts.yaml++;
    if (f.source === SOURCE_ENV) counts.env++;
    if (f.source === SOURCE_MACHINE) counts.machine++;
    if (f.restartRequired) counts.restart++;
  };

  if (!active) {
    for (const f of input.fields) tallyField(f);
    return { active: false, filter: "all", tagFilter: null, terms: [], rawTerms: [], total: 0, groups: [], bySection: {}, counts };
  }

  const hits: SearchHit<F, P>[] = [];
  const { terms, rawTerms, phrase } = parsed;
  const hasTerms = terms.length > 0;

  // 1. Model jobs (interactive ModelPicker rows).
  const jobs = resolveJobs(input.values);
  const modelsSec = sectionLabels.get("models")!;
  for (const job of jobs) {
    const backing = fieldByKey.get(job.key);
    const label = t(job.label);
    const hint = t(job.hint);
    const doc: SearchDoc = {
      label: normalize(label),
      enLabel: normalize(job.label),
      key: normalize(job.key),
      envName: normalize(backing?.envName ?? ""),
      group: normalize(t("Jobs")),
      section: normalize(`${modelsSec.label} ${modelsSec.enLabel}`),
      hint: normalize(hint),
      enHint: normalize(job.hint),
      value: normalize(job.model),
      aliases: normalize(KEY_ALIASES[job.key] ?? ""),
    };
    const res = scoreDoc(doc, terms, phrase);
    if (res.score <= 0) continue;
    if (backing) tallyField(backing);
    if (filter !== "all" && (!backing || !matchesFieldFilter(backing, input.values, filter))) continue;
    hits.push({
      kind: "job",
      id: `job:${job.key}`,
      section: "models",
      groupTitle: t("Jobs"),
      label,
      hint,
      job,
      field: backing,
      score: res.score + 6,
    });
  }

  // 2. Config fields (excluding the 13 model job keys handled above).
  for (const f of input.fields) {
    if (JOB_KEYS.has(f.key)) continue;
    const grp = groupOf(f.key);
    const meta = GROUP_META[grp] ?? GROUP_META.server;
    const sec = sectionLabels.get(meta.section)!;
    const disp = fieldDisplay(f.key, input.engines, input.providers, input.dnsProviders);

    const inactive =
      (disp.owner?.kind === "search" && disp.owner.id !== activeEngine) ||
      (disp.owner?.kind === "dns" && disp.owner.id !== activeDNS);

    const unsaved = isFieldUnsaved(f, input.values);
    const curVal = input.values[f.key] ?? f.value;
    const configured = f.source !== SOURCE_DEFAULT || curVal !== "" || unsaved;

    // Keep unconfigured inactive search engines & Caddy DNS providers out of
    // generic queries like "api" or "token"; surface them when their own name,
    // id, or explicit key/env prefix is searched, or when configured.
    if (inactive && !configured && hasTerms && disp.owner) {
      const ownerWords = normalize(`${disp.owner.id} ${disp.owner.name}`);
      const normKey = normalize(f.key);
      const normEnv = normalize(f.envName);
      const ownerHit = terms.some(
        (term) =>
          (term.length >= 3 && scoreField(ownerWords, term, { allowSubstring: true, allowFuzzy: term.length >= 4 }) > 0) ||
          term.startsWith("caddy.dns.") ||
          term.startsWith("silo_caddy__dns__") ||
          term.startsWith("search.") ||
          term.startsWith("silo_search__") ||
          term === normKey ||
          (normEnv !== "" && term === normEnv),
      );
      if (!ownerHit) continue;
    }

    const fullLabel = disp.owner ? `${disp.owner.name} · ${disp.label}` : disp.label;
    const fullEnLabel = disp.owner ? `${disp.owner.name} · ${disp.enLabel}` : disp.enLabel;

    const doc: SearchDoc = {
      label: normalize(fullLabel),
      enLabel: normalize(fullEnLabel),
      key: normalize(f.key),
      envName: normalize(f.envName),
      group: normalize(`${t(meta.title)} ${meta.title}`),
      section: normalize(`${sec.label} ${sec.enLabel}`),
      hint: normalize(disp.hint),
      enHint: normalize(disp.enHint),
      // Never index secret values.
      value: f.secret ? "" : normalize(curVal),
      aliases: normalize(KEY_ALIASES[f.key] ?? ""),
    };

    const res = scoreDoc(doc, terms, phrase);
    if (res.score <= 0) continue;
    tallyField(f);
    if (!matchesFieldFilter(f, input.values, filter)) continue;

    hits.push({
      kind: "field",
      id: `field:${f.key}`,
      section: meta.section,
      groupTitle: t(meta.title),
      label: disp.label,
      hint: disp.hint,
      field: f,
      score: res.score + (inactive ? -10 : 0) + (disp.owner?.kind === "provider" ? -4 : 0),
      owner: disp.owner,
      inactive,
      matchedKey: res.matchedKey,
    });
  }

  // 3. Providers (shown when searching by text; skipped on pure status filters).
  if (filter === "all" && hasTerms) {
    const accounts = accountsOf(input.providers);
    for (const p of input.providers) {
      const ready = isReady(p.id, input.fields, input.values, SOURCE_ENV, accounts);
      const capWords = [
        ...p.kinds,
        ...p.liveKinds.map((k) => `${k} live realtime`),
        p.kinds.includes("transcription") ? "stt speech-to-text dictation" : "",
        p.kinds.includes("speech") ? "tts voice audio" : "",
        p.kinds.includes("embedding") ? "vectors rag" : "",
        p.signIn ? "sign in subscription oauth account" : "api key",
      ].join(" ");
      const doc: SearchDoc = {
        label: normalize(p.name),
        enLabel: normalize(p.name),
        key: normalize(`providers.${p.id}`),
        envName: "",
        group: normalize(t("Providers")),
        section: normalize(`${modelsSec.label} ${modelsSec.enLabel}`),
        hint: normalize(p.description),
        enHint: normalize(p.description),
        value: "",
        aliases: normalize(`${p.id} provider ${capWords}`),
      };
      const res = scoreDoc(doc, terms, phrase);
      if (res.score <= 0) continue;
      hits.push({
        kind: "provider",
        id: `provider:${p.id}`,
        section: "models",
        groupTitle: t("Providers"),
        label: p.name,
        hint: p.description,
        provider: p,
        ready,
        score: res.score + (ready ? 6 : 0),
      });
    }

    // 4. Model allowlists (and matching allowed model IDs).
    for (const kind of KINDS) {
      const copy = ALLOWLISTS[kind];
      const allowed = input.allowedOf(kind);
      const label = t(copy.title);
      const hint = t(copy.note);
      const matchedModels = allowed
        .filter((m) => {
          const hay = normalize(`${m.id} ${m.label}`);
          return terms.every((term) => scoreField(hay, term, { allowSubstring: term.length >= 2, allowFuzzy: term.length >= 4 }) > 0);
        })
        .map((m) => m.id);

      const doc: SearchDoc = {
        label: normalize(label),
        enLabel: normalize(copy.title),
        key: normalize(`allowed.${kind}`),
        envName: "",
        group: normalize(t("Allowed models")),
        section: normalize(`${modelsSec.label} ${modelsSec.enLabel}`),
        hint: normalize(hint),
        enHint: normalize(copy.note),
        value: normalize(allowed.map((m) => `${m.id} ${m.label}`).join(" ")),
        aliases: normalize(`allowlist ${kind}`),
      };
      const res = scoreDoc(doc, terms, phrase);
      if (res.score <= 0 && matchedModels.length === 0) continue;
      hits.push({
        kind: "allowlist",
        id: `allowlist:${kind}`,
        section: "models",
        groupTitle: t("Allowed models"),
        label,
        hint,
        modelKind: kind,
        totalModels: allowed.length,
        matchedModels: matchedModels.slice(0, 6),
        score: Math.max(res.score, matchedModels.length > 0 ? 58 : 0),
      });
    }
  }

  // 5. Non-field panels (Operator rules, Connector variables, Autoenable, Gateway, Caddy, YAML, etc.).
  for (const panel of PANELS) {
    const sec = sectionLabels.get(panel.section)!;
    const label = panel.panel === "yaml" ? panel.title : t(panel.title);
    const hint = t(panel.hint);

    let extraValue = "";
    let detail: string | undefined;
    let panelEnv = false;
    if (panel.panel === "connector-vars") {
      extraValue = input.connVars.map((v) => `${v.name} ${v.envName}`).join(" ");
      panelEnv = input.connVars.some((v) => v.source === SOURCE_ENV);
      if (input.connVars.length > 0) detail = input.connVars.map((v) => v.name).slice(0, 4).join(", ");
    } else if (panel.panel === "autoenable") {
      const ids = input.autoenable?.identifiers ?? [];
      extraValue = `${ids.join(" ")} ${input.autoenable?.envName ?? ""}`;
      panelEnv = input.autoenable?.source === SOURCE_ENV;
      if (ids.length > 0) detail = ids.slice(0, 4).join(", ");
    }

    if (filter !== "all") {
      if (!(filter === "env" && panelEnv)) continue;
    }

    const doc: SearchDoc = {
      label: normalize(label),
      enLabel: normalize(panel.title),
      key: normalize(panel.panel),
      envName: "",
      group: normalize(label),
      section: normalize(`${sec.label} ${sec.enLabel}`),
      hint: normalize(hint),
      enHint: normalize(panel.hint),
      value: normalize(extraValue),
      aliases: normalize(panel.aliases),
    };
    const res = scoreDoc(doc, terms, phrase);
    if (res.score <= 0) continue;
    hits.push({
      kind: "panel",
      id: `panel:${panel.panel}`,
      panel: panel.panel,
      section: panel.section,
      groupTitle: label,
      label,
      hint,
      detail,
      score: res.score,
    });
  }

  // Count hits per section before optional section scoping.
  const bySection: Partial<Record<SectionId, number>> = {};
  for (const h of hits) bySection[h.section] = (bySection[h.section] ?? 0) + 1;

  const scoped = input.section ? hits.filter((h) => h.section === input.section) : hits;

  // Group by section, ordering sections by their strongest hit and hits by score.
  const map = new Map<SectionId, SearchHit<F, P>[]>();
  for (const h of scoped) {
    const arr = map.get(h.section);
    if (arr) arr.push(h);
    else map.set(h.section, [h]);
  }

  const sectionOrder = new Map(SECTIONS.map((s, i) => [s.id, i]));
  const groups: SearchSectionGroup<F, P>[] = [];
  for (const [section, list] of map) {
    list.sort((a, b) => b.score - a.score);
    groups.push({
      section,
      label: sectionLabels.get(section)?.label ?? section,
      topScore: list[0]?.score ?? 0,
      hits: list,
    });
  }
  groups.sort((a, b) => b.topScore - a.topScore || (sectionOrder.get(a.section) ?? 99) - (sectionOrder.get(b.section) ?? 99));

  return {
    active: true,
    filter,
    tagFilter: parsed.tagFilter,
    terms,
    rawTerms,
    total: scoped.length,
    groups,
    bySection,
    counts,
  };
}
