// The words of SiloOS's optional services (Admin → SiloOS → Optional
// services), by the id siloosd lists them under
// (internal/siloosd/services.go). A new service is an entry here; one the
// console has no words for yet is still listed and switched, under its id.
// Node-tested in services_test.ts.
import { msg } from "../../i18n.ts";

export type ServiceWords = {
  name: string;
  // What it is and what it costs the machine.
  hint: string;
  // What stops working when it is switched off while Silo uses it.
  loses: string;
};

const WORDS: Record<string, ServiceWords> = {
  embedder: {
    name: msg("Silo Embedder"),
    hint: msg("A small embedding model that runs on this machine's CPU (about 250 MB of memory), so memories and Knowledge work without a provider's key."),
    loses: msg("It is Silo's embedding model: memories and Knowledge stop being searched by meaning until it is on again or another embedding model is picked."),
  },
};

const UNKNOWN_LOSES = msg("Silo is set to use it.");

// wordsOf is a service's words; an id with none reads as itself.
export function wordsOf(id: string): ServiceWords {
  return WORDS[id] ?? { name: id, hint: "", loses: UNKNOWN_LOSES };
}

// needsSecondPress says a switch takes a second press: only switching off
// something Silo uses takes anything away.
export function needsSecondPress(svc: { enabled: boolean; inUse: boolean }, to: boolean): boolean {
  return !to && svc.enabled && svc.inUse;
}
