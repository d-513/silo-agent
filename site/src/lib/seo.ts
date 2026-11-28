// What search engines and link previews are told about Silo, in one place:
// the landing pages' <head> (layouts/Page.astro), the docs' (astro.config.mjs
// reads the same values) and robots.txt. The address is Astro's `site`:
// https://silo-agent.org, or SITE_URL at build time (astro.config.mjs).
import { channels, connectors, drives, providers } from "./integrations.ts";

export const SITE_NAME = "Silo Agent";
export const REPO = "https://github.com/d-513/silo-agent";
export const TAGLINE = "Safe agents, done right";
export const SUMMARY =
  "A self-hosted agent harness for teams. Each agent works in its own monitored container with a real desktop and no credentials in it, connected to your apps through rules you set.";
export const OG_IMAGE = "/og.png";
export const OG_IMAGE_ALT = "Silo Agent: safe agents, done right. A self-hosted agent harness.";

/** Absolute URL for a path when the site's address is known, else the path. */
export const absolute = (path: string, site: URL | undefined) => (site ? new URL(path, site).href : path);

/** The product, as schema.org knows software. */
export const softwareLD = (site: URL | undefined) => ({
  "@type": "SoftwareApplication",
  "@id": absolute("/#software", site),
  name: SITE_NAME,
  alternateName: "Silo",
  description: SUMMARY,
  applicationCategory: "DeveloperApplication",
  applicationSubCategory: "AI agent platform",
  operatingSystem: "Linux, SiloOS",
  softwareRequirements: "Podman or Docker, PostgreSQL 17 with pgvector",
  license: "https://opensource.org/licenses/MIT",
  isAccessibleForFree: true,
  offers: { "@type": "Offer", price: "0", priceCurrency: "USD" },
  url: absolute("/", site),
  image: absolute(OG_IMAGE, site),
  downloadUrl: `${REPO}/releases`,
  installUrl: absolute("/docs/install/", site),
  softwareHelp: { "@type": "CreativeWork", url: absolute("/docs/", site) },
  sameAs: [REPO],
  featureList: [
    "Each agent in its own monitored container with a desktop and Chromium",
    "No credentials inside the agent's machine",
    "Allow, auto-approve, ask or deny for every action",
    "An output filter against prompt injection",
    "A network filter between every agent and the internet",
    `${providers.length} model providers, from OpenRouter to self-hosted models`,
    `${connectors.length} connectors and any MCP server`,
    `${channels.length} chat channels, including Slack, Teams, Telegram and WhatsApp`,
    `${drives.length} cloud storage providers mounted as folders`,
    "Voice calls with an agent",
    "Multi-user workspaces with roles",
    "Self-hosted, with SiloOS as a bootable image",
  ],
});

/** The site itself, with the docs' search as its search action. */
export const websiteLD = (site: URL | undefined) => ({
  "@type": "WebSite",
  "@id": absolute("/#website", site),
  name: SITE_NAME,
  description: SUMMARY,
  url: absolute("/", site),
  inLanguage: "en",
  about: { "@id": absolute("/#software", site) },
});

/** A breadcrumb trail from the home page, for a page below it. */
export const breadcrumbLD = (site: URL | undefined, trail: { name: string; path: string }[]) => ({
  "@type": "BreadcrumbList",
  itemListElement: [{ name: SITE_NAME, path: "/" }, ...trail].map((t, i) => ({
    "@type": "ListItem",
    position: i + 1,
    name: t.name,
    item: absolute(t.path, site),
  })),
});

/** JSON-LD as a script body, safe to put in HTML. */
export const ld = (...nodes: object[]) =>
  JSON.stringify({ "@context": "https://schema.org", "@graph": nodes }).replace(/</g, "\\u003c");
