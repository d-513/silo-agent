/// <reference path="../node_modules/@astrojs/starlight/dist/global.d.ts" />
// Each docs page's own structured data: a TechArticle (its title and
// description) and its breadcrumb trail (Silo → Docs → section → page),
// taken from Starlight's sidebar so a page moved there moves here too.
import { defineRouteMiddleware } from "@astrojs/starlight/route-data";

type Entry = { type: "link"; label: string; href: string; isCurrent: boolean } | { type: "group"; label: string; entries: Entry[] };

// The groups above the current page, outermost first.
const trailTo = (entries: Entry[], above: string[] = []): string[] | undefined => {
  for (const e of entries) {
    if (e.type === "link" && e.isCurrent) return above;
    if (e.type === "group") {
      const found = trailTo(e.entries, [...above, e.label]);
      if (found) return found;
    }
  }
  return undefined;
};

export const onRequest = defineRouteMiddleware((context) => {
  const route = context.locals.starlightRoute;
  if (route.entry.id === "404" || route.entry.data.template === "splash") return;
  const site = context.site;
  const url = (path: string) => (site ? new URL(path, site).href : path);
  const here = url(context.url.pathname);
  const groups = trailTo(route.sidebar as Entry[]) ?? [];
  const crumbs = [
    { name: "Silo Agent", item: url("/") },
    { name: "Docs", item: url("/docs/") },
    // A group has no page of its own: it is named but not linked.
    ...groups.map((name) => ({ name })),
    ...(context.url.pathname.replace(/\/$/, "") === "/docs" ? [] : [{ name: route.entry.data.title, item: here }]),
  ];
  const graph = {
    "@context": "https://schema.org",
    "@graph": [
      {
        "@type": "TechArticle",
        headline: route.entry.data.title,
        description: route.entry.data.description,
        url: here,
        inLanguage: "en",
        image: url("/og.png"),
        isPartOf: { "@id": url("/#website") },
        about: { "@id": url("/#software") },
        ...(route.lastUpdated ? { dateModified: route.lastUpdated.toISOString() } : {}),
      },
      {
        "@type": "BreadcrumbList",
        itemListElement: crumbs.map((c, i) => ({ "@type": "ListItem", position: i + 1, ...c })),
      },
    ],
  };
  route.head.push({ tag: "script", attrs: { type: "application/ld+json" }, content: JSON.stringify(graph).replace(/</g, "\\u003c") });
});
