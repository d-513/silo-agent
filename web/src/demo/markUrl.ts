import files from "./answers/connector-marks.json";

// The demo's stand-in for ../connectors/markUrl.ts: there is no control plane
// to serve a connector's mark, so the catalog's own images are built in as
// files (internal/catalog/images) and a connector is drawn with its preset's.

const urls = import.meta.glob<string>("../../../internal/catalog/images/*", { eager: true, query: "?url", import: "default" });
const byFile = new Map(Object.entries(urls).map(([path, url]) => [path.slice(path.lastIndexOf("/") + 1), url]));
const marks: Record<string, string> = files;

// A Workspace's connection made from a preset: its id, and the preset's.
const presets = new Map<string, string>();

/** Says which preset a connection wears the mark of. */
export const wears = (id: string, preset: string) => presets.set(id, preset);

export const connectorImage = (id: string) => byFile.get(marks[presets.get(id) ?? id] ?? "") ?? "";
