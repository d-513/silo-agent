// /llms.txt: the site as a markdown index for agents (src/lib/llms.ts).
import type { APIRoute } from "astro";
import { index } from "../lib/llms.ts";

export const GET: APIRoute = async ({ site }) => new Response(await index(site), { headers: { "Content-Type": "text/plain; charset=utf-8" } });
