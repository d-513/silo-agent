import { test } from "node:test";
import assert from "node:assert/strict";
import { LABELS, groupOf } from "./fields.ts";
import {
  GROUP_META,
  SOURCE_DEFAULT,
  SOURCE_ENV,
  SOURCE_MACHINE,
  SOURCE_YAML,
  damerauDist,
  highlightSegments,
  normalize,
  parseQuery,
  searchSettings,
  stripFilterTags,
  type FieldLike,
  type ProviderLike,
  type SearchInput,
} from "./settingsSearch.ts";
import { isSection } from "./sections.ts";

function field(key: string, partial: Partial<FieldLike> = {}): FieldLike {
  return {
    key,
    value: "",
    source: SOURCE_DEFAULT,
    envName: `SILO_${key.replace(/\./g, "__").toUpperCase()}`,
    secret: false,
    restartRequired: false,
    type: "string",
    ...partial,
  };
}

const sampleFields: FieldLike[] = [
  field("model", { value: "openrouter/anthropic/claude-haiku-4.5", source: SOURCE_YAML }),
  field("model_title", { value: "", source: SOURCE_DEFAULT }),
  field("embedding_model", { value: "siloembed/bge-small", source: SOURCE_MACHINE, envName: "SILO_DEFAULT_EMBEDDING_MODEL" }),
  field("transcribe_model", { value: "deepgram/nova-3", source: SOURCE_YAML }),
  field("http_addr", { value: ":8080", source: SOURCE_DEFAULT, restartRequired: true }),
  field("database_url", { value: "postgres://localhost:5433/silo", source: SOURCE_ENV, envName: "SILO_DATABASE_URL", restartRequired: true }),
  field("bot_limits.memory_mb", { value: "2048", source: SOURCE_YAML }),
  field("knowledge.ocr", { value: "true", source: SOURCE_YAML, type: "bool" }),
  field("memory.in_prompt", { value: "true", source: SOURCE_DEFAULT, type: "bool" }),
  field("egress.enabled", { value: "true", source: SOURCE_DEFAULT, type: "bool" }),
  field("egress.block", { value: "bad.example.com", source: SOURCE_YAML }),
  field("caddy.mode", { value: "auto", source: SOURCE_DEFAULT }),
  field("caddy.dns_provider", { value: "", source: SOURCE_DEFAULT }),
  field("caddy.dns.cloudflare.api_token", { value: "", source: SOURCE_DEFAULT, secret: true }),
  field("caddy.dns.route53.access_key_id", { value: "", source: SOURCE_DEFAULT, secret: true }),
  field("search.engine", { value: "builtin", source: SOURCE_DEFAULT }),
  field("search.brave.api_key", { value: "", source: SOURCE_DEFAULT, secret: true }),
  field("reader.github_token", { value: "ghp_super_secret_token_999", source: SOURCE_YAML, secret: true }),
  field("oidc.issuer", { value: "https://auth.example.com", source: SOURCE_YAML }),
  field("auth.host_cookie", { value: "false", source: SOURCE_DEFAULT, type: "bool" }),
  field("providers.openrouter.api_key", { value: "sk-or-secret-xyz", source: SOURCE_YAML, secret: true }),
  field("providers.openrouter.cache", { value: "true", source: SOURCE_DEFAULT, type: "bool" }),
  field("providers.elevenlabs.api_key", { value: "", source: SOURCE_DEFAULT, secret: true }),
];

const sampleProviders: ProviderLike[] = [
  {
    id: "openrouter",
    name: "OpenRouter",
    description: "One key for models from many labs.",
    fields: [
      { key: "api_key", label: "API key", description: "OpenRouter API key" },
      { key: "cache", label: "Prompt caching", description: "Reuse unchanged prompt prefixes." },
    ],
    kinds: ["text", "embedding"],
    liveKinds: [],
    signIn: false,
    signedIn: false,
  },
  {
    id: "elevenlabs",
    name: "ElevenLabs",
    description: "Expressive text-to-speech voices.",
    fields: [{ key: "api_key", label: "API key", description: "ElevenLabs API key" }],
    kinds: ["speech"],
    liveKinds: ["speech"],
    signIn: false,
    signedIn: false,
  },
];

function makeInput(overrides: Partial<SearchInput> = {}): SearchInput {
  return {
    query: "",
    filter: "all",
    fields: sampleFields,
    values: Object.fromEntries(sampleFields.map((f) => [f.key, f.value])),
    providers: sampleProviders,
    engines: [
      { id: "builtin", name: "Built-in Scraper", description: "No key needed.", fields: [] },
      { id: "brave", name: "Brave Search", description: "Brave Web Search API.", fields: [{ key: "api_key", label: "API key", description: "Brave subscription token." }] },
    ],
    dnsProviders: [
      { id: "cloudflare", name: "Cloudflare", description: "Cloudflare DNS API.", fields: [{ key: "api_token", label: "API token", description: "Zone DNS edit token." }] },
      { id: "route53", name: "AWS Route 53", description: "Amazon Route 53 DNS.", fields: [{ key: "access_key_id", label: "Access key ID", description: "AWS key ID." }] },
    ],
    allowedOf: (kind) =>
      kind === "text"
        ? [{ id: "openrouter/anthropic/claude-haiku-4.5", label: "Claude Haiku 4.5" }]
        : kind === "speech"
          ? [{ id: "elevenlabs/eleven_flash_v2_5", label: "Eleven Flash v2.5" }]
          : [],
    connVars: [{ name: "JIRA_HOST", value: "https://acme.atlassian.net", source: SOURCE_YAML, envName: "" }],
    autoenable: { identifiers: ["lightpanda"], source: SOURCE_DEFAULT, envName: "" },
    ...overrides,
  };
}

test("every known label group maps to a valid section", () => {
  for (const key of Object.keys(LABELS)) {
    const grp = groupOf(key);
    assert.ok(GROUP_META[grp], `${key} -> group ${grp} missing from GROUP_META`);
    assert.ok(isSection(GROUP_META[grp].section), `${key} -> invalid section ${GROUP_META[grp].section}`);
  }
});

test("normalize folds diacritics including Polish ł and German ß", () => {
  assert.equal(normalize("Hasło"), "haslo");
  assert.equal(normalize("Größe"), "grosse");
  assert.equal(normalize("Łączność"), "lacznosc");
});

test("parseQuery extracts @filter tags without eating emails", () => {
  assert.deepEqual(parseQuery("@env database"), {
    tagFilter: "env",
    terms: ["database"],
    rawTerms: ["database"],
    phrase: "database",
  });
  assert.deepEqual(parseQuery("@modified"), {
    tagFilter: "yaml",
    terms: [],
    rawTerms: [],
    phrase: "",
  });
  assert.deepEqual(parseQuery("alice@example.com"), {
    tagFilter: null,
    terms: ["alice@example.com"],
    rawTerms: ["alice@example.com"],
    phrase: "alice@example.com",
  });
  assert.equal(stripFilterTags("@env database"), "database");
  assert.equal(stripFilterTags("@changed"), "");
  assert.equal(stripFilterTags("alice@example.com @restart"), "alice@example.com");
});

test("damerauDist handles single transpositions and edits within bound", () => {
  assert.equal(damerauDist("datbase", "database", 2), 1);
  assert.equal(damerauDist("contianer", "container", 2), 1);
  assert.equal(damerauDist("abcdef", "zzzzzz", 2), 3);
});

test("searches by label, key, env var, and non-secret value — never secret values", () => {
  const byKey = searchSettings(makeInput({ query: "knowledge.ocr" }));
  assert.equal(byKey.active, true);
  assert.equal(byKey.groups[0].section, "memory");
  assert.equal(byKey.groups[0].hits[0].id, "field:knowledge.ocr");

  const byEnv = searchSettings(makeInput({ query: "SILO_DATABASE_URL" }));
  assert.equal(byEnv.groups[0].hits[0].id, "field:database_url");

  const byVal = searchSettings(makeInput({ query: "bad.example.com" }));
  assert.equal(byVal.groups[0].hits[0].id, "field:egress.block");

  // Secret values must NEVER be searchable or leak via search hits.
  const secretLeak1 = searchSettings(makeInput({ query: "ghp_super_secret_token_999" }));
  assert.equal(secretLeak1.total, 0);
  const secretLeak2 = searchSettings(makeInput({ query: "sk-or-secret-xyz" }));
  assert.equal(secretLeak2.total, 0);
});

test("domain synonyms and typos find the right settings", () => {
  const ram = searchSettings(makeInput({ query: "ram" }));
  assert.ok(ram.groups.some((g) => g.hits.some((h) => h.id === "field:bot_limits.memory_mb")));

  const sso = searchSettings(makeInput({ query: "sso" }));
  assert.ok(sso.groups.some((g) => g.hits.some((h) => h.id === "field:oidc.issuer")));

  const ssl = searchSettings(makeInput({ query: "letsencrypt" }));
  assert.ok(ssl.groups.some((g) => g.hits.some((h) => h.id === "field:caddy.mode")));

  const typo = searchSettings(makeInput({ query: "datbase" }));
  assert.ok(typo.groups.some((g) => g.hits.some((h) => h.id === "field:database_url")));
});

test("inactive search engines and Caddy DNS providers stay quiet on generic queries, surface when named", () => {
  const generic = searchSettings(makeInput({ query: "api token" }));
  const ids = generic.groups.flatMap((g) => g.hits.map((h) => h.id));
  assert.ok(!ids.includes("field:caddy.dns.cloudflare.api_token"), "inactive DNS provider should not flood generic token search");

  const named = searchSettings(makeInput({ query: "cloudflare" }));
  const cf = named.groups.flatMap((g) => g.hits).find((h) => h.id === "field:caddy.dns.cloudflare.api_token");
  assert.ok(cf && cf.kind === "field" && cf.inactive === true, "searching cloudflare surfaces its field marked inactive");

  const brave = searchSettings(makeInput({ query: "brave" }));
  const b = brave.groups.flatMap((g) => g.hits).find((h) => h.id === "field:search.brave.api_key");
  assert.ok(b && b.kind === "field" && b.inactive === true, "searching brave surfaces its API key marked inactive");
});

test("model jobs, providers, allowlists, and panels are searchable", () => {
  // Model job found by current model id!
  const haiku = searchSettings(makeInput({ query: "haiku" }));
  const haikuIds = haiku.groups.flatMap((g) => g.hits.map((h) => h.id));
  assert.ok(haikuIds.includes("job:model"), "Chat job matched by its current model");
  assert.ok(haikuIds.includes("allowlist:text"), "Text allowlist matched by allowed model id");

  // Provider + its field + allowlist.
  const el = searchSettings(makeInput({ query: "elevenlabs" }));
  const elIds = el.groups.flatMap((g) => g.hits.map((h) => h.id));
  assert.ok(elIds.includes("provider:elevenlabs"));
  assert.ok(elIds.includes("field:providers.elevenlabs.api_key"));
  assert.ok(elIds.includes("allowlist:speech"));

  // Connector variable name matches the Connector variables panel.
  const jira = searchSettings(makeInput({ query: "JIRA_HOST" }));
  assert.ok(jira.groups.flatMap((g) => g.hits).some((h) => h.id === "panel:connector-vars"));

  // Autoenable identifier matches On every new bot panel.
  const lp = searchSettings(makeInput({ query: "lightpanda" }));
  assert.ok(lp.groups.flatMap((g) => g.hits).some((h) => h.id === "panel:autoenable"));
});

test("status filters and counts work accurately", () => {
  const editedValues = Object.fromEntries(sampleFields.map((f) => [f.key, f.value]));
  editedValues["knowledge.ocr"] = "false";

  const idle = searchSettings(makeInput({ values: editedValues }));
  assert.equal(idle.active, false);
  assert.equal(idle.counts.unsaved, 1);
  assert.equal(idle.counts.env, 1);
  assert.equal(idle.counts.machine, 1);
  assert.equal(idle.counts.restart, 2);

  const unsaved = searchSettings(makeInput({ filter: "unsaved", values: editedValues }));
  assert.equal(unsaved.active, true);
  assert.equal(unsaved.total, 1);
  assert.equal(unsaved.groups[0].hits[0].id, "field:knowledge.ocr");

  const envOnly = searchSettings(makeInput({ query: "@env" }));
  assert.equal(envOnly.filter, "env");
  assert.equal(envOnly.total, 1);
  assert.equal(envOnly.groups[0].hits[0].id, "field:database_url");

  const machineOnly = searchSettings(makeInput({ filter: "machine" }));
  assert.equal(machineOnly.total, 1);
  assert.equal(machineOnly.groups[0].hits[0].id, "job:embedding_model");
});

test("highlightSegments preserves original text and diacritics", () => {
  assert.deepEqual(highlightSegments("Hasło logowania", ["haslo"]), [
    { text: "Hasło", hit: true },
    { text: " logowania", hit: false },
  ]);
  assert.deepEqual(highlightSegments("Memory per Bot (MB)", ["mem", "mb"]), [
    { text: "Mem", hit: true },
    { text: "ory per Bot (", hit: false },
    { text: "MB", hit: true },
    { text: ")", hit: false },
  ]);
});
