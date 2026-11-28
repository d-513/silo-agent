// Everything a Bot can be connected to, read at build time from the
// repository, so the site never names an integration the code does not have
// or misses one it does: the model providers (lib/providers.ts), the channel
// adapters the control plane registers, the connector library with its
// built-ins, and the drive providers. The build fails when one cannot be
// read: a section that quietly showed nothing would be worse.
import catalog from "../../../internal/catalog/connectors.json";
import channelWiring from "../../../internal/app/channel/channel.go?raw";

export { providers, KINDS } from "./providers.ts";

// Logos are the brands' own files, served as images: inline they would share
// ids (gradients, masks) and break each other, and an <img> runs nothing.
const logos = (files: Record<string, string>) => new Map(Object.entries(files).map(([path, url]) => [path.split("/").slice(-2).join("/"), url]));

// --- Channels -------------------------------------------------------------

const channelSources = import.meta.glob(["../../../internal/channels/*/*.go", "!../../../internal/channels/*/*_test.go"], { query: "?raw", import: "default", eager: true }) as Record<string, string>;
const channelLogos = logos(import.meta.glob("../../../internal/channels/*/*.svg", { query: "?url", import: "default", eager: true }) as Record<string, string>);

export type Channel = { slug: string; name: string; description: string; logo?: string };

function readChannels(): Channel[] {
  // Only the adapters the control plane imports are offered; a commented-out
  // import (Signal, for now) is not a channel anyone can add.
  const wired = [...channelWiring.matchAll(/^\s*_\s+"silo\.agent\/internal\/channels\/(\w+)"/gm)].map((m) => m[1]);
  const out = wired.map((dir) => {
    const src = Object.entries(channelSources)
      .filter(([path]) => path.includes(`/channels/${dir}/`))
      .map(([, s]) => s)
      .join("\n");
    const block = src.split(/channels\.Descriptor\{/)[1] ?? "";
    const name = block.match(/\bName:\s*"([^"]+)"/)?.[1];
    const description = block.match(/\bDescription:\s*"((?:[^"\\]|\\.)*)"/)?.[1];
    if (!name || !description) throw new Error(`site: could not read the ${dir} channel's descriptor`);
    return { slug: dir, name, description, logo: channelLogos.get(`${dir}/${dir}.svg`) };
  });
  if (out.length < 4) throw new Error(`site: read only ${out.length} channels from internal/app/channel/channel.go`);
  return out;
}

// Where people talk most first; a channel not named here joins at the end.
const CHANNEL_ORDER = ["slack", "teams", "discord", "telegram", "whatsapp", "matrix", "mattermost", "email"];
const rank = (slug: string) => CHANNEL_ORDER.indexOf(slug) + 1 || CHANNEL_ORDER.length + 1;

export const channels = readChannels().sort((a, b) => rank(a.slug) - rank(b.slug));

// --- Connectors -----------------------------------------------------------

const connectorLogos = logos(import.meta.glob("../../../internal/catalog/images/*.svg", { query: "?url", import: "default", eager: true }) as Record<string, string>);

export type Connector = {
  key: string;
  name: string;
  description: string;
  category: string;
  /** http, stdio or builtin. */
  transport: "http" | "stdio" | "builtin";
  oauth: boolean;
  logo?: string;
};

type Row = { key: string; name: string; description: string; category: string; transport?: string; auth?: string; image?: string };

// A category with one or two members joins a larger neighbour, so the filter
// row stays short.
const CATEGORY_MERGE: Record<string, string> = {
  "DevOps & Monitoring": "Monitoring",
  Documentation: "Knowledge",
  Notes: "Knowledge",
  Communication: "Productivity",
};

export const connectors: Connector[] = (catalog.connectors as Row[]).map((c) => ({
  key: c.key,
  name: c.name,
  description: c.description,
  category: CATEGORY_MERGE[c.category] ?? c.category,
  transport: c.transport === "builtin" ? "builtin" : c.transport === "stdio" ? "stdio" : "http",
  oauth: c.auth === "oauth",
  logo: c.image ? connectorLogos.get(`images/${c.image}`) : undefined,
}));
if (connectors.length < 50) throw new Error(`site: read only ${connectors.length} connectors from internal/catalog/connectors.json`);

export const builtins = connectors.filter((c) => c.transport === "builtin");

/** Categories, largest first. */
export const connectorCategories = [...connectors.reduce((m, c) => m.set(c.category, (m.get(c.category) ?? 0) + 1), new Map<string, number>())]
  .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
  .map(([name, count]) => ({ name, count }));

// --- Drives ---------------------------------------------------------------

const driveSpecs = import.meta.glob("../../../internal/drives/catalog/*/drive.yaml", { query: "?raw", import: "default", eager: true }) as Record<string, string>;
const driveLogos = logos(import.meta.glob("../../../internal/drives/catalog/*/icon.svg", { query: "?url", import: "default", eager: true }) as Record<string, string>);

export const DRIVE_CATEGORIES = [
  { id: "consumer", word: "Personal cloud" },
  { id: "object-storage", word: "Object storage" },
  { id: "self-hosted", word: "Self-hosted" },
  { id: "protocol", word: "File servers" },
] as const;

export type Drive = { key: string; title: string; blurb: string; category: string; oauth: boolean; logo?: string };

// The top-level scalars of a drive.yaml, which is all the site needs.
const top = (yaml: string, key: string) => yaml.match(new RegExp(`^${key}:\\s*(.+)$`, "m"))?.[1].trim().replace(/^["']|["']$/g, "");

export const drives: Drive[] = Object.entries(driveSpecs).map(([path, yaml]) => {
  const dir = path.split("/").slice(-2)[0];
  const d = { key: top(yaml, "key") ?? dir, title: top(yaml, "title") ?? "", blurb: top(yaml, "blurb") ?? "", category: top(yaml, "category") ?? "", oauth: /^\s+kind:\s*oauth2/m.test(yaml), logo: driveLogos.get(`${dir}/icon.svg`) };
  if (!d.title || !DRIVE_CATEGORIES.some((c) => c.id === d.category)) throw new Error(`site: could not read internal/drives/catalog/${dir}/drive.yaml`);
  return d;
});
