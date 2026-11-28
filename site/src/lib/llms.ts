// What /llms.txt and /llms-full.txt are made of (llmstxt.org): the site as
// plain markdown, for an agent that reads the docs instead of a browser. The
// docs are listed from the collection, so a new page appears with no edit;
// only a new top-level folder needs a name in SECTIONS.
import { getCollection, type CollectionEntry } from "astro:content";
import { REPO, SUMMARY } from "./seo.ts";

type Doc = CollectionEntry<"docs">;

// The docs' folders in the sidebar's order, by the names the sidebar gives them.
const SECTIONS: [string, string][] = [
  ["", "Start here"],
  ["concepts", "How it works"],
  ["attacks", "What happens when"],
  ["install", "Install"],
  ["setup", "Setup"],
  ["config", "Configuration reference"],
];

// The pages outside the docs.
const PAGES = [
  { path: "/", title: "Silo Agent", text: "What Silo is, with the console itself as a live demo." },
  { path: "/security/", title: "Security", text: "How an agent is kept from what it must not reach: the container, the rules, the output filter and the network filter." },
  { path: "/integrations/", title: "Integrations", text: "Every model provider, chat channel, connector and drive provider Silo works with." },
  { path: "/compare/", title: "Compare", text: "Silo beside other agents, feature by feature, with each product's own pages as the source." },
];

const INTRO = `# Silo Agent

> ${SUMMARY}

Silo Agent, Silo for short, is open source under the MIT license and is run on your own server: ${REPO}. Each agent, called a Bot, is a durable container with a desktop, a browser, a shell and Python. One control plane runs the agent loop and holds every key and token, so a Bot's machine holds no credentials.`;

const url = (path: string, site: URL | undefined) => (site ? new URL(path, site).href : path);
const pathOf = (d: Doc) => `/${d.id.replace(/\/$/, "")}/`;
// "docs/config/models" is in "config"; "docs" and "docs/a-day" are in "".
const folderOf = (d: Doc) => d.id.split("/").slice(1, -1)[0] ?? (SECTIONS.some(([f]) => f && d.id === `docs/${f}`) ? d.id.split("/")[1] : "");
const isIndex = (d: Doc) => d.id === "docs" || SECTIONS.some(([f]) => f && d.id === `docs/${f}`);

/** The docs in the sidebar's sections, a section's own page first. */
export const sections = async () => {
  const docs = (await getCollection("docs")).filter((d) => d.id === "docs" || d.id.startsWith("docs/"));
  const known = new Set(SECTIONS.map(([f]) => f));
  const named = [...SECTIONS, ...[...new Set(docs.map(folderOf))].filter((f) => !known.has(f)).map((f): [string, string] => [f, f])];
  return named
    .map(([folder, title]) => ({
      title,
      docs: docs.filter((d) => folderOf(d) === folder).sort((a, b) => Number(isIndex(b)) - Number(isIndex(a)) || a.id.localeCompare(b.id)),
    }))
    .filter((s) => s.docs.length);
};

/** /llms.txt: what Silo is and a link to every page with its one sentence. */
export const index = async (site: URL | undefined) => {
  const line = (title: string, path: string, text?: string) => `- [${title}](${url(path, site)})${text ? `: ${text}` : ""}`;
  return [
    INTRO,
    "## Site\n\n" + PAGES.map((p) => line(p.title, p.path, p.text)).join("\n"),
    ...(await sections()).map((s) => `## Docs: ${s.title}\n\n` + s.docs.map((d) => line(d.data.title, pathOf(d), d.data.description)).join("\n")),
    "## Optional\n\n" + [line("The whole docs as one file", "/llms-full.txt"), line("Source code", REPO)].join("\n"),
    "",
  ].join("\n\n");
};

// A page's markdown without what only the site can draw: its imports and the
// components it embeds (the console demo).
const prose = (body: string) =>
  body
    .replace(/^import .*$/gm, "")
    .replace(/^<[A-Z][^>]*\/>\s*$/gm, "")
    .replace(/\n{3,}/g, "\n\n")
    .trim();

/** /llms-full.txt: every docs page's text, in the same order. */
export const full = async (site: URL | undefined) =>
  [
    INTRO,
    ...(await sections()).flatMap((s) =>
      s.docs.map((d) => `# ${d.data.title}\n\nSource: ${url(pathOf(d), site)}\n\n${d.data.description ? `> ${d.data.description}\n\n` : ""}${prose(d.body ?? "")}`),
    ),
    "",
  ].join("\n\n---\n\n");
