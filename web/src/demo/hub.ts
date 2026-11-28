import { clone, create } from "@bufbuild/protobuf";
import { Code, ConnectError, type ServiceImpl } from "@connectrpc/connect";
import { type Connector, ConnectorSchema, type Drive, DriveSchema, type Skill, SkillSchema, type UI } from "../gen/silo/v1/ui_pb";
import { driveTemplates, library, librarySkills } from "./admin";
import { wears } from "./markUrl";
import * as w from "./world";

// What the demo's Workspace holds: the connections made from the library, the
// drives and the skills, and which Bots have each. The library, the drive
// providers and the library's skills are the control plane's own (admin.ts);
// the Workspace's rows are written here.

const refuse = (why: string) => new ConnectError(why, Code.FailedPrecondition);
const gone = (what: string) => new ConnectError(`${what} not found`, Code.NotFound);
const without = (xs: string[], x: string) => xs.filter((y) => y !== x);
const withOne = (xs: string[], x: string) => (xs.includes(x) ? xs : [...xs, x]);

// A Workspace's connection made from a library preset.
function connection(preset: Connector, id: string, more: Partial<Connector>): Connector {
  wears(id, preset.id);
  return Object.assign(clone(ConnectorSchema, preset), {
    id,
    kind: "custom",
    sourceId: preset.id,
    identifier: "",
    autoAttach: false,
    autoenabled: false,
    spaceId: w.SPACE,
    createdBy: w.me.email,
    createdAt: w.ago(60 * 24 * 20),
    canEdit: true,
    ...more,
  });
}

let made: Promise<Connector[]> | undefined;
// The Workspace's connections, seeded from the library the first time.
const connections = () =>
  (made ??= library().then(({ connectors }) => {
    const preset = (identifier: string) => connectors.find((c) => c.identifier === identifier)!;
    return [
      connection(preset("email"), "conn-email", { usedBy: [w.ATLAS, w.LEDGER], lentBy: w.me.email, config: { provider: "custom", address: "studio@harbor.example", imap_host: "imap.harbor.example" }, secretsSet: ["password"] }),
      connection(preset("calendar"), "conn-calendar", { usedBy: [w.ATLAS], lentBy: w.me.email, config: { provider: "fastmail", username: "studio@harbor.example" }, secretsSet: ["password"] }),
      connection(preset("github"), "conn-github", { usedBy: [w.ATLAS, w.MILL], lentBy: w.me.email, signedIn: true, oauthClientId: "Ov23liHarborStudio", hasOauthClientSecret: true }),
      connection(preset("lightpanda"), "conn-lightpanda", { usedBy: [w.ATLAS, w.LEDGER, w.SCOUT, w.MILL] }),
      connection(preset("stripe"), "conn-stripe", { usedBy: [w.LEDGER], lentBy: w.me.email, signedIn: false }),
    ];
  }));

// A connection as one Bot has it: signed in, or waiting for its sign-in.
const grant = (c: Connector, botId: string) => ({
  id: `${botId}:${c.id}`,
  botId,
  connector: c,
  authStatus: c.auth === "oauth" && !c.signedIn ? "needs_auth" : "authorized",
  alsoIn: without(c.usedBy, botId),
});

const drive = (id: string, template: string, name: string, more: Partial<Drive>): Drive =>
  Object.assign(create(DriveSchema, { id, template, name, state: "mounted", path: `/workspace/drives/${name}`, spaceId: w.SPACE, createdBy: w.me.email, canEdit: true }), more);

const drives: Drive[] = [
  drive("drv-studio", "gdrive", "studio", { usedBy: [w.ATLAS, w.LEDGER], account: "studio@harbor.example", connected: true, lentBy: w.me.email }),
  drive("drv-archive", "s3", "print-archive", { usedBy: [w.ATLAS], readOnly: true, options: { access_key_id: "AKIAHARBORSTUDIODEMO", region: "eu-central-1", folder: "harbor-print-archive" }, secretsSet: ["secret_access_key"], lentBy: w.me.email }),
  drive("drv-clients", "nextcloud", "client-files", { usedBy: [w.MILL], options: { server: "https://cloud.harbor.example", username: "studio" }, secretsSet: ["password"], lentBy: w.me.email }),
];

// The Workspace's own skills. The library's are on in every Bot until one is
// switched off (off: skill name → the Bots without it).
const spaceSkills: Skill[] = [
  create(SkillSchema, { name: "brand-voice", description: "How Harbor Studio writes to clients: plain, warm, no exclamation marks. Use for any text a client will read.", kind: "space", installedBy: w.me.email, canRemove: true, usedBy: [w.ATLAS, w.LEDGER] }),
  create(SkillSchema, { name: "print-specs", description: "Bleed, colour profiles and file checks for the studio's printers. Use before sending artwork to print.", kind: "space", source: "https://github.com/harbor-studio/print-specs", installedBy: w.me.email, canRemove: true, usedBy: [w.ATLAS] }),
];
const off = new Map<string, string[]>();

const slug = (name: string) => name.trim().toLowerCase().replace(/[^a-z0-9]+/g, "_").replace(/^_|_$/g, "");

export const hub: Partial<ServiceImpl<typeof UI>> = {
  listConnectors: () => library(),
  listSpaceConnectors: async () => ({ connectors: await connections() }),
  listBotConnectors: async (req) => ({ connectors: (await connections()).filter((c) => c.usedBy.includes(req.botId)).map((c) => grant(c, req.botId)) }),
  createBotConnector: async (req) => {
    const rows = await connections();
    const preset = (await library()).connectors.find((c) => c.id === req.sourceId);
    const bots = [...new Set([req.botId, ...req.botIds].filter(Boolean))];
    const id = w.nextId("conn");
    const own = { name: req.name, description: req.description, usedBy: bots, slug: slug(req.name), createdAt: w.stamp(), defaultMode: req.defaultMode || preset?.defaultMode || "ask" };
    const c = preset
      ? connection(preset, id, own)
      : create(ConnectorSchema, { ...own, id, type: "mcp", kind: "custom", transport: req.transport || "http", httpUrl: req.httpUrl, auth: req.auth || "none", stdioCommand: req.stdioCommand, stdioArgs: req.stdioArgs, category: req.category, prompt: req.prompt, spaceId: w.SPACE, createdBy: w.me.email, canEdit: true });
    rows.push(c);
    return grant(c, bots[0] ?? "");
  },
  grantConnector: async (req) => {
    const c = (await connections()).find((x) => x.id === req.connectorId);
    if (!c) throw gone("Connector");
    c.usedBy = withOne(c.usedBy, req.botId);
    return grant(c, req.botId);
  },
  revokeConnector: async (req) => {
    const c = (await connections()).find((x) => x.id === req.connectorId);
    if (c) c.usedBy = without(c.usedBy, req.botId);
    return {};
  },
  deleteConnector: async (req) => {
    for (const list of [await connections(), (await library()).connectors]) {
      const at = list.findIndex((c) => c.id === req.id);
      if (at >= 0) list.splice(at, 1);
    }
    return {};
  },
  setLendShared: async (req) => {
    const row = req.driveId ? drives.find((d) => d.id === req.driveId) : (await connections()).find((c) => c.id === req.connectorId);
    if (!row) throw gone(req.driveId ? "Drive" : "Connector");
    row.shared = req.shared;
    return {};
  },

  listSpaceDrives: () => ({ drives, bindOk: true }),
  listDrives: (req) => ({ drives: drives.filter((d) => d.usedBy.includes(req.botId)), bindOk: true }),
  // A new drive needs a sign-in or a server to reach, and the demo has neither.
  saveDrive: async (req) => {
    const d = drives.find((x) => x.id === req.id);
    if (!d) {
      const t = (await driveTemplates()).templates.find((x) => x.key === req.template);
      throw refuse(`This is a demo: it cannot reach ${t?.title ?? "a drive"}, so no new drive is added here.`);
    }
    return Object.assign(d, { name: req.name || d.name, readOnly: req.readOnly, options: { ...d.options, ...req.options } });
  },
  grantDrive: (req) => {
    const d = drives.find((x) => x.id === req.driveId);
    if (!d) throw gone("Drive");
    d.usedBy = withOne(d.usedBy, req.botId);
    return d;
  },
  revokeDrive: (req) => {
    const d = drives.find((x) => x.id === req.driveId);
    if (d) d.usedBy = without(d.usedBy, req.botId);
    return {};
  },
  deleteDrive: (req) => {
    const at = drives.findIndex((d) => d.id === req.id);
    if (at >= 0) drives.splice(at, 1);
    return {};
  },

  listSkills: async (req) => {
    if (req.scope === "space") return { skills: spaceSkills };
    const { skills } = await librarySkills();
    if (!req.spaceId) return { skills };
    return { skills: skills.map((s) => ({ ...s, usedBy: w.bots.map((b) => b.id).filter((id) => !off.get(s.name)?.includes(id)) })) };
  },
  setBotSkill: (req) => {
    const own = spaceSkills.find((s) => s.name === req.name && req.kind !== "library");
    if (own) own.usedBy = req.enabled ? withOne(own.usedBy, req.botId) : without(own.usedBy, req.botId);
    else off.set(req.name, req.enabled ? without(off.get(req.name) ?? [], req.botId) : withOne(off.get(req.name) ?? [], req.botId));
    return { name: req.name, kind: req.kind, enabled: req.enabled };
  },
};
