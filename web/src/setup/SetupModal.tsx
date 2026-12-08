import { useQuery } from "@connectrpc/connect-query";
import { useState, type ReactNode } from "react";
import { ui } from "../api";
import { Btn } from "../Btn";
import { ChannelForm } from "../channels/ChannelForm";
import { ChannelSetup } from "../channels/ChannelSetup";
import { ConnectorFields, draftFrom, emptyDraft, specOf, type ConnectorDraft } from "../connectors/form";
import { nextCopyName } from "../connectors/model";
import { DriveForm } from "../drives/DriveForm";
import { fail } from "../errors";
import { Spinner } from "../Feedback";
import { ErrorWell, Field, inputClass } from "../Field";
import { UI, type BotConnector, type Channel, type Connector, type SetupOffer } from "../gen/silo/v1/ui_pb";
import { startConnectorAuth } from "../connectorAuth";
import { Modal } from "../Modal";
import { reload } from "../query";
import { t } from "../i18n.ts";
import { commandLine, customProposal, splitPrefill, type CustomProposal } from "./prefill.ts";
import { needsSignIn } from "../statusLook";

// The forms a Bot's setup offer opens: Silo's own add form for that thing,
// with the values the Bot filled in, over the whole page (Modal portals it:
// never inside the card that opened it). The owner submits it; onDone says it
// was added. Which form a kind opens is in kinds.tsx.
export type Props = { botId: string; offer: SetupOffer; onClose: () => void; onDone: () => void };

function Missing({ onClose, what }: { onClose: () => void; what: string }) {
  return (
    <Modal onClose={onClose}>
      <p className="text-row text-ink-2">{t("{{what}} is not available on this server any more.", { what })}</p>
    </Modal>
  );
}

export function ConnectorSetup(props: Props) {
  const { botId, offer, onClose } = props;
  const catalogQ = useQuery(UI.method.listConnectors, {});
  const attachedQ = useQuery(UI.method.listBotConnectors, { botId });
  const preset = catalogQ.data?.connectors.find((c) => c.identifier === offer.target);
  if (catalogQ.isFetched && !preset) return <Missing onClose={onClose} what={offer.label} />;
  if (!preset || !attachedQ.data) return null;
  const taken = attachedQ.data.connectors.map((x) => x.connector?.name ?? "");
  return <ConnectorSetupForm {...props} seed={() => seedDraft(preset, offer.options, taken)} sourceId={preset.id} catalogGuide={preset.catalogGuide} />;
}

// CustomConnectorSetup is a connector the Bot proposed itself: the ordinary
// custom-connector form, opened with the address or the command it gave and
// an empty row for every credential it named. Above it, what will be run or
// reached, as one line, so nothing in the form has to be found to be read.
export function CustomConnectorSetup(props: Props) {
  const { botId, offer } = props;
  const attachedQ = useQuery(UI.method.listBotConnectors, { botId });
  if (!attachedQ.data) return null;
  const taken = attachedQ.data.connectors.map((x) => x.connector?.name ?? "");
  const p = customProposal(offer.options);
  return (
    <ConnectorSetupForm
      {...props}
      seed={() => customDraft(offer.label, p, taken)}
      lead={
        <div className="mb-5 rounded-control bg-well px-3 py-2.5">
          <p className="text-meta leading-[18px] text-ink-2">
            {p.transport === "http"
              ? t("The Bot proposed this connector. It is not from the library. Adding it lets the Bot call a server at this address:")
              : t("The Bot proposed this connector. It is not from the library. Adding it runs this package in a container of its own:")}
          </p>
          <p className="mt-1.5 font-mono text-meta leading-[18px] break-all text-ink">{commandLine(p)}</p>
          {p.needs.length ? <p className="mt-1.5 text-meta leading-[18px] text-ink-3">{t("It asks for: {{names}}. Type their values below; the Bot never sees them.", { names: p.needs.join(", ") })}</p> : null}
        </div>
      }
    />
  );
}

// The form starts from the offer once, when the catalog and the Bot's
// connectors are in: a later refetch must not rename the copy under the owner.
function seedDraft(preset: Connector, options: Record<string, string>, taken: string[]): ConnectorDraft {
  const d = draftFrom(preset);
  const { own, fields } = splitPrefill("connector", options);
  const plain = new Set(d.fields.filter((f) => !f.secret).map((f) => f.key));
  const config = { ...d.config };
  for (const [k, v] of Object.entries(fields)) if (plain.has(k)) config[k] = v;
  return {
    ...d,
    config,
    name: nextCopyName(own.name || preset.name, taken),
    defaultMode: own.default_mode || d.defaultMode,
    exposeCompletion: own.expose_completion ? own.expose_completion === "true" : d.exposeCompletion,
  };
}

function customDraft(name: string, p: CustomProposal, taken: string[]): ConnectorDraft {
  const d = emptyDraft();
  const named = p.needs.map((n) => ({ name: n, value: "" }));
  return {
    ...d,
    name: nextCopyName(name, taken),
    description: p.description,
    transport: p.transport,
    httpUrl: p.url,
    stdioCommand: p.command,
    stdioArgs: p.args.length ? p.args : d.stdioArgs,
    headers: p.transport === "http" && named.length ? named : d.headers,
    env: p.transport === "stdio" && named.length ? named.map((e) => ({ ...e, secret: "" })) : d.env,
    defaultMode: p.defaultMode || d.defaultMode,
    exposeCompletion: p.exposeCompletion,
  };
}

function ConnectorSetupForm({
  botId,
  onClose,
  onDone,
  seed,
  sourceId,
  catalogGuide,
  lead,
}: Props & { seed: () => ConnectorDraft; sourceId?: string; catalogGuide?: string; lead?: ReactNode }) {
  // An OAuth connector still needs its sign-in once added: a press of its
  // own, so the browser lets the sign-in window open.
  const [signIn, setSignIn] = useState<BotConnector | null>(null);
  const [draft, setDraft] = useState<ConnectorDraft>(seed);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    // A second press while the first is out would add a second copy.
    if (busy) return;
    setBusy(true);
    setErr("");
    try {
      const row = await ui.createBotConnector({ botId, ...specOf(draft), ...(sourceId ? { sourceId } : {}) });
      if (needsSignIn(row.authStatus) && row.connector?.auth === "oauth") setSignIn(row);
      else onDone();
    } catch (ex) {
      setErr(fail(ex));
    } finally {
      setBusy(false);
    }
  }

  if (signIn) {
    return (
      <Modal rise onClose={onDone}>
        <h3 className="mb-1 text-body leading-6 font-semibold text-ink">{t("Sign in to {{name}}", { name: signIn.connector?.name ?? "" })}</h3>
        <p className="mb-5 text-small text-ink-2">{t("This connector uses OAuth. A browser window will ask you to allow Silo to call it.")}</p>
        {err ? <ErrorWell className="mb-4">{err}</ErrorWell> : null}
        <div className="flex items-center gap-2">
          <Btn
            kind="primary"
            onClick={() =>
              void startConnectorAuth({ botId, id: signIn.id })
                .then(onDone)
                .catch((ex) => setErr(fail(ex)))
            }
          >
            {t("Sign in")}
          </Btn>
          <Btn kind="ghost" onClick={onDone}>
            {t("Later")}
          </Btn>
        </div>
      </Modal>
    );
  }
  return (
    <Modal rise onClose={onClose}>
      <form onSubmit={(e) => void submit(e)}>
        {lead}
        <ConnectorFields value={draft} onChange={setDraft} fromCatalog={!!sourceId} catalogGuide={catalogGuide} />
        {err ? <ErrorWell className="mt-4">{err}</ErrorWell> : null}
        <div className="mt-6 flex items-center gap-2">
          <Btn kind="primary" type="submit" disabled={busy} icon={busy ? <Spinner size={12} tone="on-ink" /> : undefined}>
            {t("Add to Bot")}
          </Btn>
          <Btn kind="ghost" type="button" onClick={onClose}>
            {t("Cancel")}
          </Btn>
        </div>
      </form>
    </Modal>
  );
}

// SecretSetup is a secret the Bot asked for by name: the owner types its
// value here, which goes to Silo and never through the chat or the Bot.
export function SecretSetup({ botId, offer, onClose, onDone }: Props) {
  const [value, setValue] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  async function submit(e: React.FormEvent) {
    e.preventDefault();
    if (busy || !value) return;
    setBusy(true);
    setErr("");
    try {
      await ui.addSecret({ botId, name: offer.target, value });
      void reload(UI.method.listSecrets, { botId });
      onDone();
    } catch (ex) {
      setErr(fail(ex));
    } finally {
      setBusy(false);
    }
  }
  return (
    <Modal rise onClose={onClose}>
      <form onSubmit={(e) => void submit(e)}>
        <h3 className="mb-1 text-body leading-6 font-semibold text-ink">{t("Add the secret {{name}}", { name: offer.target })}</h3>
        <p className="mb-5 text-small text-ink-2">{t("The Bot asked for this secret. It is kept by Silo, and each use of it follows its rule. How it is kept can be changed in Settings → Secrets.")}</p>
        <Field label={t("Value")}>
          <input type="password" autoFocus className={`${inputClass} font-mono`} placeholder="••••••••" value={value} onChange={(e) => setValue(e.target.value)} />
        </Field>
        {err ? <ErrorWell className="mt-4">{err}</ErrorWell> : null}
        <div className="mt-6 flex items-center gap-2">
          <Btn kind="primary" type="submit" disabled={busy || !value} icon={busy ? <Spinner size={12} tone="on-ink" /> : undefined}>
            {t("Add secret")}
          </Btn>
          <Btn kind="ghost" type="button" onClick={onClose}>
            {t("Cancel")}
          </Btn>
        </div>
      </form>
    </Modal>
  );
}

// KnowledgeSetup is a workspace folder the Bot asked to have indexed.
export function KnowledgeSetup({ botId, offer, onClose, onDone }: Props) {
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  async function add() {
    if (busy) return;
    setBusy(true);
    setErr("");
    try {
      await ui.addKnowledgeFolder({ botId, path: offer.target });
      void reload(UI.method.listKnowledge, { botId });
      onDone();
    } catch (ex) {
      setErr(fail(ex));
    } finally {
      setBusy(false);
    }
  }
  return (
    <Modal rise onClose={onClose}>
      <h3 className="mb-1 text-body leading-6 font-semibold text-ink">{t("Make this folder searchable")}</h3>
      <p className="mb-3 text-small text-ink-2">{t("The Bot will be able to search the documents in this folder of its workspace. Their text is indexed on this server.")}</p>
      <p className="mb-5 rounded-control bg-well px-3 py-2 font-mono text-meta break-all text-ink">{offer.label}</p>
      {err ? <ErrorWell className="mb-4">{err}</ErrorWell> : null}
      <div className="flex items-center gap-2">
        <Btn kind="primary" disabled={busy} icon={busy ? <Spinner size={12} tone="on-ink" /> : undefined} onClick={() => void add()}>
          {t("Add folder")}
        </Btn>
        <Btn kind="ghost" onClick={onClose}>
          {t("Cancel")}
        </Btn>
      </div>
    </Modal>
  );
}

export function ChannelSetupFlow({ botId, offer, onClose, onDone }: Props) {
  const adaptersQ = useQuery(UI.method.listChannelAdapters, {});
  const [made, setMade] = useState<Channel | null>(null);
  // Poll only once a channel was made: its setup (a QR, a target) moves on its own.
  const channelsQ = useQuery(UI.method.listBotChannels, { botId }, { enabled: !!made, refetchInterval: made ? 3000 : false });
  const adapter = adaptersQ.data?.adapters.find((a) => a.slug === offer.target);
  if (adaptersQ.isFetched && !adapter) return <Missing onClose={onClose} what={offer.label} />;
  if (!adapter) return null;
  // Once made, a channel that signs in or binds to a conversation is set up
  // here too, so it works when the sheet closes.
  const live = made ? (channelsQ.data?.channels.find((c) => c.id === made.id) ?? made) : null;
  const needsSetup = !!adapter.requiresTarget || adapter.actions.length > 0;
  return (
    <Modal size="page" onClose={made ? onDone : onClose}>
      {live && needsSetup ? (
        <>
          <ChannelSetup botId={botId} channel={live} adapter={adapter} onBack={onDone} onChanged={() => void reload(UI.method.listBotChannels, { botId })} />
          <div className="flex justify-end px-6 pb-5">
            <Btn kind="primary" onClick={onDone}>
              {t("Done")}
            </Btn>
          </div>
        </>
      ) : (
        <ChannelForm
          botId={botId}
          adapter={adapter}
          prefill={offer.options}
          onBack={onClose}
          onSaved={(ch) => {
            void reload(UI.method.listBotChannels, { botId });
            if (needsSetup) setMade(ch);
            else onDone();
          }}
        />
      )}
    </Modal>
  );
}

export function DriveSetup({ botId, offer, onClose, onDone }: Props) {
  const templatesQ = useQuery(UI.method.listDriveTemplates, {});
  const drivesQ = useQuery(UI.method.listDrives, { botId, draftId: "" });
  const tpl = templatesQ.data?.templates.find((x) => x.key === offer.target);
  if (templatesQ.isFetched && !tpl) return <Missing onClose={onClose} what={offer.label} />;
  if (!tpl || !drivesQ.data) return null;
  const taken = new Set(drivesQ.data.drives.map((d) => d.name));
  return (
    <Modal size="page" onClose={onClose}>
      <DriveForm
        botId={botId}
        t={tpl}
        taken={taken}
        prefill={offer.options}
        onDone={onClose}
        onSaved={() => {
          void reload(UI.method.listDrives, { botId });
          onDone();
        }}
      />
    </Modal>
  );
}
