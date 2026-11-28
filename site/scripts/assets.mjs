// What the site takes from the rest of the repository, copied in before a
// build so there is one source for each: the favicons the console serves
// (web/public) and the mark (brand/logo, made by `make brand`). The console
// demo is built into public/demo by `pnpm --dir ../web build:demo`.
import { cpSync, existsSync, mkdirSync, readFileSync } from "node:fs";
import sharp from "sharp";
import { fileURLToPath } from "node:url";

const at = (p) => new URL(p, import.meta.url);

mkdirSync(at("../public"), { recursive: true });
mkdirSync(at("../src/assets"), { recursive: true });
for (const f of ["favicon.ico", "favicon.svg", "favicon-32.png", "apple-touch-icon.png", "icon-512.png"]) cpSync(at(`../../web/public/${f}`), at(`../public/${f}`));
cpSync(at("../../brand/logo/mark.svg"), at("../src/assets/mark.svg"));

if (!existsSync(at("../public/demo/index.html"))) {
  console.warn("\n  The console demo is not built: the landing's frame will be empty.\n  Run `make site-demo` (or `pnpm --dir ../web build:demo`) first.\n");
}

// The share image link previews show (og:image, 1200×630): the mark, the
// name and the line, on the console's canvas. Drawn here, not kept as a
// file, so it changes with the mark and the tokens' colours.
const mark = readFileSync(at("../../brand/logo/mark.svg"), "utf8").replace(/^<svg[^>]*>/, (tag) => tag.replace(/\s(width|height)="\d+"/g, "").replace(/^<svg /, '<svg x="96" y="96" width="132" height="132" '));
const og = `<svg xmlns="http://www.w3.org/2000/svg" width="1200" height="630" viewBox="0 0 1200 630">
  <rect width="1200" height="630" fill="#faf9f7"/>
  <rect x="0" y="606" width="1200" height="24" fill="#2b4fc7"/>
  ${mark}
  <text x="252" y="190" font-family="Geist, Inter, 'Helvetica Neue', Arial, sans-serif" font-size="64" font-weight="600" fill="#1a1917">Silo Agent</text>
  <text x="96" y="370" font-family="Geist, Inter, 'Helvetica Neue', Arial, sans-serif" font-size="76" font-weight="600" letter-spacing="-2" fill="#1a1917">Safe agents, done right.</text>
  <text x="96" y="450" font-family="Geist, Inter, 'Helvetica Neue', Arial, sans-serif" font-size="34" fill="#55534e">Self-hosted AI agents, each in its own monitored machine,</text>
  <text x="96" y="498" font-family="Geist, Inter, 'Helvetica Neue', Arial, sans-serif" font-size="34" fill="#55534e">with a real desktop and no keys inside.</text>
</svg>`;
await sharp(Buffer.from(og)).png().toFile(fileURLToPath(at("../public/og.png")));
