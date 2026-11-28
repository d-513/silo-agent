// robots.txt: everything but the console demo's frame, which is the console
// shown inside the landing page and has nothing to read on its own.
import type { APIRoute } from "astro";

export const GET: APIRoute = ({ site }) =>
  new Response(
    ["User-agent: *", "Allow: /", "Disallow: /demo/", ...(site ? ["", `Sitemap: ${new URL("/sitemap-index.xml", site).href}`] : []), ""].join("\n"),
    { headers: { "Content-Type": "text/plain; charset=utf-8" } },
  );
