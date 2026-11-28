// /llms-full.txt: every docs page's text as one markdown file (src/lib/llms.ts).
import type { APIRoute } from "astro";
import { full } from "../lib/llms.ts";

export const GET: APIRoute = async ({ site }) => new Response(await full(site), { headers: { "Content-Type": "text/plain; charset=utf-8" } });
