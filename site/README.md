# Silo's website

The landing page and the docs, built with [Astro](https://astro.build) and Starlight into static files for Cloudflare Pages.

| Where | What |
| --- | --- |
| `src/pages/` | The landing page (`index.astro`), the security page (`security.astro`), the comparison page (`compare.astro`: Silo beside five other agents, its facts and the date they were checked in `src/lib/compare.ts`) and the integrations page (`integrations.astro`: every provider, channel, connector and drive, read from the repository by `src/lib/integrations.ts`) |
| `src/layouts/Page.astro` | The frame of every non-docs page: the sticky header with the site's pages (Integrations, Security, Compare, Docs; the logo is Home), the one you are on lit, and Install |
| `src/components/SecurityTeaser.astro`, `Security.astro`, `SecurityShield.astro` | Security: the landing's short section (the layers named beside the shield), the six layers in full for the security page, and the shield both draw (layers in `src/lib/security.ts`) |
| `src/content/docs/docs/` | The docs, served under `/docs` (Markdown and MDX) |
| `src/components/Demo.astro` | The console demo in a frame, for the landing and any docs page |
| `src/components/Crest.astro` | A Bot's crest, drawn at build time by the console's `web/src/stack.ts` |
| `src/components/Providers.astro` | The Models section: every model provider wired to the kinds it serves, read from `internal/llm/llm.go` by `src/lib/providers.ts` and drawn with Admin's marks |
| `src/styles/` | `site.css` (Tailwind for the landing) and `docs.css` (Starlight's variables), both over `web/src/tokens.css` |
| `public/demo/` | The console demo, built from `web/` (not in git) |

## The console demo

The frame on the landing page is the real console, not a copy. `web/vite.demo.config.ts` builds it with four modules swapped for ones in `web/src/demo/`: the API client (answered by a backend that runs in the page), the router's history (kept in memory), the Desktop and Console pane (which need a live machine) and the address of a connector's mark (the catalog's images are built in). What the demo's Bots say is written in `web/src/demo/scenes.ts` and what they have in `world.ts`.

Admin, the connector library and the drive providers in the demo are the real control plane's answers, kept in `web/src/demo/answers/`: `make demo-data` runs one with `web/src/demo/config.yaml` and writes them (it needs `make db-up`), and the Go test `TestDemoData` fails when they are out of date.

A docs page opens the demo on any console page with `<Demo at="/bots/ledger" />`.

## Commands

```sh
make site-build                 # the demo, then the site, into site/dist
pnpm --dir web dev:demo         # the demo alone on :5174, with hot reload
pnpm --dir site dev             # the site on :4321 (build the demo first)
```

## Cloudflare Pages

A push to `master` deploys the site, from the Checks workflow (`.github/workflows/checks.yml`): the Web job builds it with `make site-build`, and once Go and Web have passed, the Website job uploads that same `site/dist` with `wrangler pages deploy`. Pull requests build it but deploy nothing.

It needs, in the repository's settings:

| Kind | Name | What |
| --- | --- | --- |
| Secret | `CLOUDFLARE_API_TOKEN` | A token with *Cloudflare Pages: Edit* |
| Secret | `CLOUDFLARE_ACCOUNT_ID` | The account the project is in |
| Variable | `SITE_URL` | Only to build for another address than `https://silo-agent.org` |
| Variable | `CF_PAGES_PROJECT` | The Pages project, `silo-site` unless set |

Without the secrets the job says so and deploys nothing. The project is made once with `wrangler pages project create silo-site --production-branch master`, and its custom domain, `silo-agent.org`, is set in the dashboard (Workers & Pages → the project → Custom domains). By hand, the same deploy is:

```sh
make site-build
wrangler pages deploy site/dist --project-name silo-site --branch master
```

`public/_headers` sets the caching; nothing needs a Worker.

## What search engines see

`src/lib/seo.ts` is the one place for it: the landing pages' canonical link, Open Graph and Twitter tags and JSON-LD (`SoftwareApplication` and `WebSite` on the home page, breadcrumbs elsewhere), `robots.txt` (`src/pages/robots.txt.ts`) and the share image, `public/og.png`, which `scripts/assets.mjs` draws at every build from the mark and the tokens. The docs get the same image and site data through Starlight's `head` in `astro.config.mjs`, and each docs page a `TechArticle` and its breadcrumb trail from `src/routeData.ts`. The site's address is `https://silo-agent.org` (`site` in `astro.config.mjs`); `SITE_URL` overrides it. The sitemap is Starlight's.
