import { defineConfig } from "astro/config";
import starlight from "@astrojs/starlight";
import tailwindcss from "@tailwindcss/vite";

// Silo's website: the landing (src/pages) and the docs (Starlight, under
// /docs). It builds to static files for Cloudflare Pages. The console demo in
// public/demo is the real console built by `pnpm --dir ../web build:demo`.

const repo = "https://github.com/d-513/silo-agent";

export default defineConfig({
  // The public address, for the sitemap and canonical links.
  site: process.env.SITE_URL || undefined,
  // Old addresses: the reference lived under /docs/run/ until 2026-11.
  redirects: { "/docs/run/install": "/docs/install/", "/docs/run": "/docs/config/", "/docs/run/configuration": "/docs/config/", "/docs/run/models": "/docs/config/models/", "/docs/run/voice": "/docs/config/voice/", "/docs/run/sign-in": "/docs/config/sign-in/", "/docs/run/domains": "/docs/config/domains/", "/docs/run/mail": "/docs/config/mail/", "/docs/run/network": "/docs/config/network/", "/docs/run/containers": "/docs/config/containers/", "/docs/run/search": "/docs/config/search/", "/docs/run/work": "/docs/config/work/", "/docs/run/rules": "/docs/config/rules/", "/docs/run/connectors": "/docs/config/connectors/", "/docs/run/example": "/docs/config/example/", "/docs/run/reference": "/docs/config/reference/" },
  integrations: [
    starlight({
      title: "Silo",
      description: "A self-hosted agent for several people. Each Bot is a durable machine with a desktop; the control plane holds every key.",
      logo: { src: "./src/assets/mark.svg", alt: "" },
      favicon: "/favicon.svg",
      customCss: ["./src/styles/docs.css"],
      social: [{ icon: "github", label: "GitHub", href: repo }],
      editLink: { baseUrl: `${repo}/edit/master/site/` },
      // The docs follow the console's theme, and the demo in a frame follows both.
      head: [{ tag: "script", content: "try{var t=localStorage.getItem('starlight-theme');if(t==='light'||t==='dark')localStorage.setItem('silo.theme',t);else localStorage.removeItem('silo.theme')}catch(e){}" }],
      sidebar: [
        {
          label: "Start here",
          items: [
            { label: "What Silo is", slug: "docs" },
            { label: "A day in a Bot's life", slug: "docs/a-day" },
          ],
        },
        {
          label: "How it works",
          items: [
            { label: "Bots and their machines", slug: "docs/concepts/bots" },
            { label: "Rules and approvals", slug: "docs/concepts/rules" },
            { label: "What a Bot remembers", slug: "docs/concepts/context" },
          ],
        },
        {
          label: "What happens when…",
          items: [
            { label: "A web page tries to steer the Bot", slug: "docs/attacks/injected-page" },
            { label: "Code in the box goes for a key", slug: "docs/attacks/stolen-key" },
          ],
        },
        {
          label: "Install",
          items: [
            { label: "Ways to install", slug: "docs/install" },
            { label: "SiloOS", slug: "docs/install/siloos" },
            { label: "Podman", slug: "docs/install/podman" },
            { label: "Docker", slug: "docs/install/docker" },
          ],
        },
        {
          label: "Setup",
          items: [
            { label: "Getting started", slug: "docs/setup/getting-started" },
            { label: "Network", slug: "docs/setup/network" },
            { label: "Reverse proxy", slug: "docs/setup/reverse-proxy" },
          ],
        },
        {
          label: "Configuration Reference",
          items: [
            { label: "Introduction", slug: "docs/config" },
            { label: "Models and providers", slug: "docs/config/models" },
            { label: "Voice and calls", slug: "docs/config/voice" },
            { label: "Sign-in", slug: "docs/config/sign-in" },
            { label: "Domains and HTTPS", slug: "docs/config/domains" },
            { label: "Mail", slug: "docs/config/mail" },
            { label: "Network", slug: "docs/config/network" },
            { label: "Containers", slug: "docs/config/containers" },
            { label: "Search and reading", slug: "docs/config/search" },
            { label: "A Bot's work", slug: "docs/config/work" },
            { label: "Rules and the filter", slug: "docs/config/rules" },
            { label: "Connectors and drives", slug: "docs/config/connectors" },
            { label: "A full example", slug: "docs/config/example" },
            { label: "Every setting", slug: "docs/config/reference" },
          ],
        },
      ],
    }),
  ],
  vite: {
    plugins: [tailwindcss()],
    // The crest and the tokens are the console's own files.
    server: { fs: { allow: [".."] } },
    // Logos stay files, never data URIs: the Integrations page shows ~180 of
    // them, lazily, and inlined they would all load with its HTML.
    build: { assetsInlineLimit: 0 },
  },
});
