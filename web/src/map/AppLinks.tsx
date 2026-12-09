import { t } from "../i18n.ts";
import { Tip } from "../Tip";
import { APP_NAMES, MAP_APPS, type MapApp, type MapLinks } from "./mapLinks.ts";

/** A phone's browser: Google's link takes fewer stops there. */
export function onPhone(): boolean {
  return typeof matchMedia === "function" && matchMedia("(pointer: coarse)").matches;
}

function appleDevice(): boolean {
  return typeof navigator !== "undefined" && /Mac|iPhone|iPad|iPod/.test(navigator.userAgent);
}

// AppLinks opens a place or a route in the map apps people have: Google Maps
// first, Apple Maps on Apple's devices, then the rest. Each is a plain link,
// so a phone hands it to the app. Nothing is sent anywhere until one is
// pressed.
export function AppLinks({ links }: { links: MapLinks }) {
  const apps = MAP_APPS.filter((a): a is MapApp => !!links[a] && (a !== "apple" || appleDevice()));
  if (!apps.length) return null;
  const note = [
    links.dropped ? t("The Google Maps link takes {{kept}} of the {{count}} stops between the ends.", { kept: links.via - links.dropped, count: links.via }) : "",
    links.endsOnly ? t("The other apps go from the start to the end only.") : "",
    t("Each app plans its own way between the stops."),
  ]
    .filter(Boolean)
    .join(" ");
  const row = (
    <span className="inline-flex min-w-0 flex-wrap items-center gap-x-2.5 gap-y-0.5 text-label leading-4">
      <span className="text-ink-3">{t("Open in")}</span>
      {apps.map((a) => (
        <a key={a} href={links[a]} target="_blank" rel="noopener noreferrer" className="font-medium text-cobalt hover:text-cobalt-deep hover:underline">
          {APP_NAMES[a]}
        </a>
      ))}
    </span>
  );
  return links.via || links.dropped ? <Tip content={<span className="block max-w-[280px]">{note}</span>}>{row}</Tip> : row;
}
