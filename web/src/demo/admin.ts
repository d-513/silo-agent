import { type DescMessage, fromJson, type JsonValue, type MessageShape } from "@bufbuild/protobuf";
import { Code, ConnectError, type ServiceImpl } from "@connectrpc/connect";
import {
  CheckSearchResponseSchema,
  ConfigSource,
  DriveSettingsSchema,
  ListConnectorsResponseSchema,
  ListDriveTemplatesResponseSchema,
  ListOperatorRulesResponseSchema,
  ListSkillsResponseSchema,
  SettingsSchema,
  type UI,
} from "../gen/silo/v1/ui_pb";
import * as w from "./world";

// Admin in the demo. What an installation's settings, connector library,
// drive providers and skills look like is not written here: it is what the
// real control plane answered when run with the demo's silo.yaml, kept in
// answers/ (`make demo-data`; TestDemoData fails when it is out of date). This
// file answers from those, keeps the changes a visitor makes in memory, and
// writes out by hand only what belongs to a running machine (people,
// containers, the network filter's state).

// A kept answer, read the first time it is asked for: Admin is its own chunk
// in the console, and its data should not be in the demo's first load either.
function kept<S extends DescMessage>(schema: S, load: () => Promise<{ default: unknown }>) {
  let made: Promise<MessageShape<S>> | undefined;
  return () => (made ??= load().then((m) => fromJson(schema, m.default as JsonValue)));
}

export const settings = kept(SettingsSchema, () => import("./answers/settings.json"));
export const library = kept(ListConnectorsResponseSchema, () => import("./answers/connectors.json"));
export const driveTemplates = kept(ListDriveTemplatesResponseSchema, () => import("./answers/drive-templates.json"));
export const librarySkills = kept(ListSkillsResponseSchema, () => import("./answers/skills.json"));
const driveSettings = kept(DriveSettingsSchema, () => import("./answers/drive-settings.json"));
const operatorRules = kept(ListOperatorRulesResponseSchema, () => import("./answers/operator-rules.json"));
const search = kept(CheckSearchResponseSchema, () => import("./answers/search.json"));

const refuse = (why: string) => new ConnectError(why, Code.FailedPrecondition);

// The models each provider with a key lists, by kind. A provider without a
// key answers as the real one does: it cannot list.
type Listed = { id: string; name?: string; kind: string; window?: number; live?: boolean; fast?: boolean; voices?: string[] };
const LISTS: Record<string, Listed[]> = {
  openrouter: [
    { id: "deepseek/deepseek-v4.1-flash", name: "DeepSeek V4.1 Flash", kind: "text", window: 256_000 },
    { id: "openai/gpt-5.6-luna", name: "GPT-5.6 Luna", kind: "text", window: 400_000 },
    { id: "typesafe/jev-1.13", name: "Jev 1.13", kind: "decision", window: 32_000 },
    { id: "openai/text-embedding-3-small", name: "Text Embedding 3 Small", kind: "embedding" },
    { id: "google/gemini-3-pro-image", name: "Gemini 3 Pro Image", kind: "image" },
  ],
  openai: [
    { id: "gpt-6.2-astra", kind: "text", window: 400_000 },
    { id: "gpt-4o-transcribe", kind: "transcription", live: true },
    { id: "text-embedding-3-small", kind: "embedding" },
  ],
  anthropic: [
    { id: "claude-sonnet-5-5", name: "Claude Sonnet 5.5", kind: "text", window: 200_000 },
    { id: "claude-opus-5", name: "Claude Opus 5", kind: "text", window: 200_000 },
  ],
  local: [{ id: "inkling-2-mini", kind: "text", window: 32_000 }],
  deepgram: [{ id: "nova-3", name: "Nova 3", kind: "transcription", live: true }],
  elevenlabs: [{ id: "eleven_flash_v2_5", name: "Eleven Flash v2.5", kind: "speech", live: true, voices: ["Rachel", "Adam", "Charlotte"] }],
  bfl: [{ id: "flux-3-image", name: "FLUX 3", kind: "image" }],
};

// The settings that name a model: one in use stays on its kind's list even
// when the list no longer names it, as on the control plane.
const ROLES = ["model", "model_title", "model_subagent", "model_memory", "model_approval", "model_filter", "model_decision", "model_voice", "model_image", "embedding_model", "transcribe_model", "voice.transcribe_model", "voice.speech_model"];

const users: w.Init<typeof import("../gen/silo/v1/ui_pb").UserSchema>[] = [
  { ...w.me, bots: 4 },
  { id: "sam", email: "sam@harbor.example", hasPassword: true, totp: true, createdAt: w.ago(60 * 24 * 31), lastSignInAt: w.ago(60 * 20), bots: 1, language: "en" },
  { id: "ines", email: "ines@harbor.example", hasPassword: true, createdAt: w.ago(60 * 24 * 12), lastSignInAt: w.ago(60 * 24 * 2), bots: 0, language: "pl" },
];
const invites = [{ id: "inv-kai", email: "kai@harbor.example", createdAt: w.ago(60 * 24 * 2), expiresAt: w.ago(-60 * 24 * 5) }];

const GB = 1024 * 1024 * 1024;
const image = (name: string) => `ghcr.io/d-513/silo-${name}:v1.0.0`;

// One line of what the rules and the network filter decided. The Bot's Audit
// tab and Admin → Audit read the same lines.
type Line = w.Init<typeof import("../gen/silo/v1/ui_pb").AuditEventSchema>;
const line = (id: string, botId: string, min: number, more: Line): Line => {
  const b = w.botOf(botId)!;
  return { id, botId, botName: b.name, crest: b.crest, at: w.ago(min), ...more };
};
const audit: Line[] = [
  line("au1", w.ATLAS, 44, { actor: "you@harbor.example", action: "email.send", decision: "allow", detail: "Allowed once", chatId: "atlas-main", chatTitle: "Main" }),
  line("au2", w.ATLAS, 61, { actor: "filter", action: "web.read", decision: "output_flag", reason: "suspicious", detail: "A page told the reader to ignore its instructions", attention: true, chatId: "atlas-main", chatTitle: "Main" }),
  line("au3", w.SCOUT, 95, { actor: "network", action: "network.request", decision: "block", reason: "threat_list", detail: "On the hagezi_tif list", host: "cdn.trk-metrics.example", port: 443, proto: "https", method: "GET", path: "/p.js", attention: true }),
  line("au4", w.ATLAS, 130, { actor: "gate", action: "github.create_issue", decision: "auto_allow", detail: "The policy allows writing to the studio's own repositories", chatId: "atlas-main", chatTitle: "Main" }),
  line("au5", w.LEDGER, 190, { actor: "gate", action: "email.send", decision: "auto_deny", detail: "The policy has sending outside the studio ask a person" }),
  line("au6", w.SCOUT, 260, { actor: "network", action: "network.request", decision: "flag", reason: "upload_budget", detail: "48 MB sent to one host within the hour", host: "files.grainline.example", port: 443, proto: "https", method: "PUT", bytesUp: 48n * 1024n * 1024n }),
  line("au7", w.ATLAS, 420, { actor: "you@harbor.example", action: "tunnels.public", decision: "deny", detail: "Denied" }),
];

type Traffic = w.Init<typeof import("../gen/silo/v1/ui_pb").TrafficRowSchema>;
const traffic: Traffic[] = [
  { botId: w.ATLAS, botName: "Atlas", host: "api.github.com", requests: 412, bytesUp: 310_000n, bytesDown: 6_400_000n, lastAt: w.ago(12) },
  { botId: w.ATLAS, botName: "Atlas", host: "kestrelprint.example", requests: 96, bytesUp: 84_000n, bytesDown: 2_100_000n, lastAt: w.ago(44) },
  { botId: w.SCOUT, botName: "Scout", host: "papyruslab.example", requests: 240, bytesUp: 120_000n, bytesDown: 9_800_000n, lastAt: w.ago(5) },
  { botId: w.SCOUT, botName: "Scout", host: "cdn.trk-metrics.example", requests: 3, blocked: 3, lastAt: w.ago(95) },
  { botId: w.SCOUT, botName: "Scout", host: "files.grainline.example", requests: 18, flagged: 1, bytesUp: 50_400_000n, bytesDown: 40_000n, lastAt: w.ago(260) },
  { botId: w.LEDGER, botName: "Ledger", host: "imap.harbor.example", requests: 64, bytesUp: 22_000n, bytesDown: 1_300_000n, lastAt: w.ago(2) },
];

const matches = (q: string, ...of: (string | undefined)[]) => !q || of.some((s) => s?.toLowerCase().includes(q.toLowerCase()));

export const admin: Partial<ServiceImpl<typeof UI>> = {
  getSettings: () => settings(),
  putSettings: async (req) => {
    if (req.yaml) throw refuse("This is a demo: silo.yaml stays as it is here. The forms take changes.");
    const s = await settings();
    for (const [key, value] of Object.entries(req.fields)) {
      const f = s.fields.find((x) => x.key === key);
      if (!f) throw new ConnectError(`unknown setting "${key}"`, Code.InvalidArgument);
      f.value = value;
      f.source = ConfigSource.YAML;
      if (key === "model") s.defaultModel = value;
      if (key === "model_title") s.titleModel = value;
      if (key === "content.host") s.contentHost = value;
    }
    return s;
  },
  setModels: async (req) => {
    const s = await settings();
    const kind = req.kind || "text";
    const list = s.allowed.find((k) => k.kind === kind);
    if (!list) throw new ConnectError(`unknown kind "${kind}"`, Code.InvalidArgument);
    const inUse = new Set(s.fields.filter((f) => ROLES.includes(f.key) && f.value).map((f) => f.value));
    const ids = [...new Set([...req.models, ...list.models.map((m) => m.id).filter((id) => inUse.has(id))])];
    list.listed = [...req.models];
    list.models = ids.map((id) => {
      const had = list.models.find((m) => m.id === id);
      if (had) return had;
      const provider = id.slice(0, id.indexOf("/"));
      const name = s.providers.find((p) => p.id === provider)?.name ?? provider;
      const found = LISTS[provider]?.find((m) => `${provider}/${m.id}` === id);
      return { $typeName: "silo.v1.ModelOption", id, provider, label: `${name} · ${id.slice(provider.length + 1)}`, kind, thinkingLevels: [], live: !!found?.live, words: false, endOfTurn: false };
    });
    if (kind === "text") s.models = list.models;
    if (kind === "decision") s.decisionModels = list.models;
    return s;
  },
  setConnectorVars: async (req) => {
    const s = await settings();
    s.connectorVars = req.connectorVars.map((v) => ({ ...v, source: ConfigSource.YAML, envName: `SILO_CONNECTOR_VARS__${v.name}` }));
    return s;
  },
  setAutoenableConnectors: async (req) => {
    const s = await settings();
    if (s.autoenableConnectors) s.autoenableConnectors.identifiers = [...req.identifiers];
    for (const c of (await library()).connectors) c.autoenabled = req.identifiers.includes(c.identifier);
    return s;
  },

  listProviderModels: async (req) => {
    const s = await settings();
    const p = s.providers.find((x) => x.id === req.provider);
    const list = LISTS[req.provider];
    if (!list) throw refuse(p?.signIn ? `Nobody is signed in to ${p.name} yet.` : `${p?.name ?? req.provider} has no API key yet.`);
    return {
      models: list.map((m) => ({ id: `${req.provider}/${m.id}`, name: m.name ?? "", kind: m.kind, contextWindow: m.window ?? 0, live: !!m.live, fast: !!m.fast, voices: m.voices ?? [] })),
    };
  },
  getProviderAccount: (req) =>
    req.provider === "claude"
      ? {
          method: "none",
          methods: [
            { id: "login", label: "Sign in", description: "Signs this server in to your Claude account. The sign-in is kept in the provider's directory and renewed by Claude Code." },
            { id: "token", label: "Create a long-lived token", description: "Has Claude Code issue a token good for a year and saves it as the provider's Long-lived token. Nothing but the token is kept." },
          ],
        }
      : { method: "chatgpt", methods: [{ id: "new", label: "Continue with ChatGPT", description: "Registers Silo with your ChatGPT account and asks to use your plan: OpenAI asks you to name it and to allow it." }] },
  getProviderProgram: () => ({
    name: "Claude Code",
    about: "Silo does not include Claude Code: it is Anthropic's program, under Anthropic's own terms. Installing downloads the newest release from Anthropic's package on npm (a few hundred MB) into Silo's data folder, and checks it against the checksum npm publishes.",
    canInstall: true,
  }),
  listVoices: async () => {
    const s = await settings();
    return { model: "elevenlabs/eleven_flash_v2_5", models: s.allowed.find((k) => k.kind === "speech")?.models ?? [], defaultModel: "elevenlabs/eleven_flash_v2_5" };
  },

  listOperatorRules: () => operatorRules(),
  setOperatorRule: async (req) => {
    const r = await operatorRules();
    const row = { $typeName: "silo.v1.OperatorRule" as const, connector: req.connector, action: req.action, decision: req.decision, output: req.output ?? "", locked: req.locked };
    const at = r.rules.findIndex((x) => x.connector === req.connector && x.action === req.action);
    if (at >= 0) r.rules[at] = row;
    else r.rules.push(row);
    return row;
  },
  deleteOperatorRule: async (req) => {
    const r = await operatorRules();
    r.rules = r.rules.filter((x) => !(x.connector === req.connector && x.action === req.action));
    return {};
  },

  // The sources as the control plane lists them, each answering. A search is
  // not run here, and the page is told so rather than shown made-up results.
  checkSearch: async (req) => {
    const s = await search();
    const sources = s.sources.map((x) => (x.on ? { ...x, state: "ok", lastOk: w.ago(7) } : x));
    return { engine: s.engine, sources, test: req.query ? { error: "This is a demo: no search is run here." } : undefined };
  },
  getEgressStatus: () => ({
    enabled: true,
    healthyAt: w.stamp(),
    networks: w.bots.filter((b) => b.machine !== "stopped").length,
    caFingerprint: "7C:1E:A4:09:5B:D2:63:F0:18:9A:CC:41:E7:30:8D:52:B6:0F:94:2A",
    feeds: [
      { id: "spamhaus_drop", url: "https://www.spamhaus.org/drop/drop_v4.json", entries: 1_412, updatedAt: w.ago(180) },
      { id: "et_open", url: "https://rules.emergingthreats.net/blockrules/compromised-ips.txt", entries: 618, updatedAt: w.ago(180) },
      { id: "hagezi_tif", url: "https://raw.githubusercontent.com/hagezi/dns-blocklists/main/wildcard/tif.mini-onlydomains.txt", entries: 71_904, updatedAt: w.ago(180) },
    ],
    dnsServers: ["1.1.1.1:53", "9.9.9.9:53"],
    dnsSource: "settings",
  }),

  listUsers: () => ({ users, invites }),

  listAdminContainers: () => ({
    runtime: "podman",
    users: [
      {
        userId: w.me.id,
        email: w.me.email,
        bots: w.bots.map((b, i) => {
          const up = b.machine !== "stopped";
          const state = up ? "running" : "stopped";
          const net = `silo-egress-bot-${b.id}`;
          const machine = { kind: "bot", name: `silo-${b.id}`, label: "Machine", state, image: image("bot"), startedAt: up ? w.ago(60 * (9 + i * 7)) : "", cpuPercent: up ? [3.4, 0.6, 11.2, 0][i] : 0, memUsed: up ? BigInt(Math.round([1.9, 0.8, 1.4, 0][i] * GB)) : 0n, memLimit: BigInt(8 * GB), networks: [net] };
          const drive = { kind: "drive", name: `silo-drive-${b.id}`, label: "Drives", state, image: image("drive"), startedAt: machine.startedAt, cpuPercent: up ? 0.2 : 0, memUsed: up ? BigInt(Math.round(0.07 * GB)) : 0n, memLimit: 0n, detail: "rclone mounts", networks: ["podman"] };
          return { botId: b.id, botName: b.name, status: b.machine, containers: i < 2 ? [machine, drive] : [machine], networks: [{ name: net, subnet: `10.213.${i}.0/24`, containers: [machine.name, "silo-egress"], botId: b.id }] };
        }),
      },
    ],
    system: {
      containers: [{ kind: "egress", name: "silo-egress", label: "Egress gateway", state: "running", image: image("egress"), startedAt: w.ago(60 * 24 * 6), cpuPercent: 0.9, memUsed: BigInt(Math.round(0.11 * GB)), memLimit: 0n, detail: "The network filter for every Bot", networks: ["podman"] }],
      networks: [],
    },
  }),

  auditSummary: (req) => {
    const lines = audit.filter((e) => !req.botId || e.botId === req.botId);
    const rows = traffic.filter((r) => !req.botId || r.botId === req.botId);
    const sum = (of: (r: Traffic) => number | undefined) => rows.reduce((n, r) => n + (of(r) ?? 0), 0);
    return { total: lines.length, attention: lines.filter((e) => e.attention).length, requests: sum((r) => r.requests), blocked: sum((r) => r.blocked), flagged: sum((r) => r.flagged), detailDays: 7, trafficDays: 30 };
  },
  listAuditEvents: (req) => ({
    events: audit.filter(
      (e) =>
        (!req.botId || e.botId === req.botId) &&
        (req.view !== "attention" || e.attention) &&
        (!req.actor || e.actor === req.actor) &&
        (!req.decision || e.decision === req.decision) &&
        (!req.action || e.action === req.action) &&
        matches(req.query, e.action, e.detail, e.host, e.actor, e.botName),
    ),
  }),
  listTraffic: (req) => ({ rows: traffic.filter((r) => (!req.botId || r.botId === req.botId) && matches(req.query, r.host, r.botName)) }),
  getBotNetwork: () => ({ enabled: true }),

  listDriveTemplates: () => driveTemplates(),
  getDriveSettings: () => driveSettings(),
  putDriveSettings: async (req) => {
    const s = await driveSettings();
    const p = s.providers.find((x) => x.template === req.template);
    if (!p) throw new ConnectError("unknown drive type", Code.InvalidArgument);
    for (const [key, value] of Object.entries(req.values)) {
      const f = p.fields.find((x) => x.key === key);
      if (!f) throw new ConnectError(`no setting "${key}"`, Code.InvalidArgument);
      f.set = value.trim() !== "";
      f.value = f.secret ? "" : value.trim();
      f.source = f.set ? "yaml" : "default";
    }
    p.ready = p.fields.every((f) => !f.required || f.set);
    const t = (await driveTemplates()).templates.find((x) => x.key === req.template);
    if (t) {
      t.missingSystem = p.fields.filter((f) => f.required && !f.set).map((f) => f.key);
      t.available = p.ready;
    }
    return s;
  },
};
