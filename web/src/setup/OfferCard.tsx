import { Check, Plus } from "lucide-react";
import { useState } from "react";
import { ui } from "../api";
import { Btn } from "../Btn";
import { fail } from "../errors";
import type { SetupOffer } from "../gen/silo/v1/ui_pb";
import { t } from "../i18n.ts";
import { offerKinds, unknownKind } from "./kinds";
import { optionWord } from "./prefill.ts";
import { offerPhase } from "../statusLook";

function shown(v: string): string {
  if (v === "true") return t("Yes");
  if (v === "false") return t("No");
  return v;
}

// OfferCard is a setup the Bot offers in the chat: the provider's mark and
// name, why the Bot wants it, what it filled in, and Set up (Silo's own form,
// over the page) or Not now. Either answer is told to the Bot. The offer's
// new state comes back on the stream (setup_state).
export function OfferCard({ botId, offer }: { botId: string; offer: SetupOffer }) {
  const def = offerKinds[offer.kind];
  // An offer's kind never changes, so which hook runs here never does.
  const target = (def ?? unknownKind).useLook(offer);
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const filled = Object.entries(offer.options).sort(([a], [b]) => (a === "name" ? -1 : b === "name" ? 1 : a.localeCompare(b)));

  async function resolve(outcome: "done" | "skipped") {
    setBusy(true);
    setErr("");
    try {
      await ui.resolveSetupOffer({ botId, id: offer.id, outcome, rest: false });
    } catch (e) {
      setErr(fail(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <article className="flex w-full min-w-0 flex-col overflow-hidden rounded-card bg-surface shadow-card">
      <div className="flex items-start gap-3 p-3.5">
        <span className="shrink-0">{target.mark}</span>
        <div className="min-w-0 flex-1">
          <p className="text-section leading-4 text-ink-3">{t((def ?? unknownKind).word)}</p>
          <h3 className="truncate text-body-lg leading-5 font-medium text-ink">{offer.label}</h3>
          {target.blurb ? <p className="mt-0.5 line-clamp-2 text-meta leading-[18px] text-ink-3">{target.blurb}</p> : null}
        </div>
      </div>
      {offer.why ? <p className="px-3.5 pb-2.5 text-row leading-5 text-ink-2">{offer.why}</p> : null}
      {target.detail ? (
        target.detail
      ) : filled.length ? (
        <dl className="mx-3.5 mb-3 grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1 rounded-control bg-well px-3 py-2 text-meta leading-[18px]">
          {filled.map(([k, v]) => (
            <div key={k} className="contents">
              <dt className="text-ink-3">{optionWord[k] ? t(optionWord[k]) : target.fieldLabel(k)}</dt>
              <dd className="truncate text-ink">{shown(v)}</dd>
            </div>
          ))}
        </dl>
      ) : null}
      <div className="mt-auto flex items-center gap-1.5 border-t border-line px-3.5 py-2.5">
        {offerPhase(offer.status) === "done" ? (
          <span className="flex items-center gap-1 text-meta font-medium text-emerald">
            <Check size={13} /> {t(def?.done ?? "Added")}
          </span>
        ) : offerPhase(offer.status) === "skipped" ? (
          <span className="text-meta text-ink-3">{t("Not now")}</span>
        ) : (
          <>
            {def ? (
              <Btn kind="primary" size="sm" disabled={busy} icon={<Plus size={13} />} onClick={() => setOpen(true)}>
                {t(def.act)}
              </Btn>
            ) : null}
            <Btn kind="ghost" size="sm" disabled={busy} onClick={() => void resolve("skipped")}>
              {t("Not now")}
            </Btn>
          </>
        )}
        {err ? <span className="ml-auto truncate text-label text-vermilion">{err}</span> : null}
      </div>
      {open && def ? (
        <def.Form
          botId={botId}
          offer={offer}
          onClose={() => setOpen(false)}
          onDone={() => {
            setOpen(false);
            void resolve("done");
          }}
        />
      ) : null}
    </article>
  );
}

// OfferGroup is what the Bot offered in one turn, two to a row on a wide
// thread. With more than one still open, Not now for these answers them all
// at once, and the Bot hears it in one message.
export function OfferGroup({ botId, offers }: { botId: string; offers: SetupOffer[] }) {
  const open = offers.filter((o) => offerPhase(o.status) === "open");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  async function skipAll() {
    setBusy(true);
    setErr("");
    try {
      await ui.resolveSetupOffer({ botId, id: open[0].id, outcome: "skipped", rest: true });
    } catch (e) {
      setErr(fail(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="space-y-2">
      <div className={`grid gap-2.5 ${offers.length > 1 ? "sm:grid-cols-2" : "max-w-[460px]"}`}>
        {offers.map((o) => (
          <OfferCard key={o.id} botId={botId} offer={o} />
        ))}
      </div>
      {open.length > 1 ? (
        <div className="flex items-center gap-2">
          <Btn kind="ghost" size="sm" disabled={busy} onClick={() => void skipAll()}>
            {t("Not now for these")}
          </Btn>
          {err ? <span className="truncate text-label text-vermilion">{err}</span> : null}
        </div>
      ) : null}
    </div>
  );
}
