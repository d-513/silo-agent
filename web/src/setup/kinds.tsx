import { useQuery } from "@connectrpc/connect-query";
import { FolderSearch, KeyRound, Plug } from "lucide-react";
import type { ComponentType, ReactNode } from "react";
import { AdapterLogo } from "../channels/AdapterLogo";
import { ConnectorMark } from "../connectors/form";
import { DriveMark } from "../drives/DriveMark";
import { UI, type SetupOffer } from "../gen/silo/v1/ui_pb";
import { msg, t } from "../i18n.ts";
import { commandLine, customProposal } from "./prefill.ts";
import { ChannelSetupFlow, ConnectorSetup, CustomConnectorSetup, DriveSetup, KnowledgeSetup, SecretSetup, type Props } from "./SetupModal";

// What the card shows of an offer's target: its mark, a line about it, what
// its fields are called, and (for a kind that is more than a catalog entry)
// what the Bot proposed, in place of the list of filled-in values.
export type OfferLook = { mark: ReactNode; blurb: string; fieldLabel: (k: string) => string; detail?: ReactNode };

// An offer kind, as the console knows it. The server's registry
// (setup.Offering) says what may be offered; this one says how each kind is
// drawn and which of Silo's forms it opens. A kind the server has and this
// table lacks is drawn as a card that cannot be opened here.
export type OfferKindDef = {
  // The word over the card's name.
  word: string;
  // The primary button's label, and what the card says once it was pressed.
  act: string;
  done: string;
  useLook: (offer: SetupOffer) => OfferLook;
  Form: ComponentType<Props>;
};

function Glyph({ children }: { children: ReactNode }) {
  return <span className="flex h-11 w-11 items-center justify-center rounded-control bg-well text-ink-2">{children}</span>;
}

const plain = (k: string) => k;

export const offerKinds: Record<string, OfferKindDef> = {
  connector: {
    word: msg("Connector"),
    act: msg("Set up"),
    done: msg("Added"),
    Form: ConnectorSetup,
    useLook: (offer) => {
      const c = useQuery(UI.method.listConnectors, {}).data?.connectors.find((x) => x.identifier === offer.target);
      return {
        mark: c ? <ConnectorMark id={c.id} hasImage={c.hasImage} size={44} /> : <span className="block h-11 w-11 rounded-control bg-well" />,
        blurb: c?.description ?? "",
        fieldLabel: (k) => c?.fields.find((f) => f.key === k)?.label ?? k,
      };
    },
  },
  channel: {
    word: msg("Channel"),
    act: msg("Set up"),
    done: msg("Added"),
    Form: ChannelSetupFlow,
    useLook: (offer) => {
      const a = useQuery(UI.method.listChannelAdapters, {}).data?.adapters.find((x) => x.slug === offer.target);
      return { mark: <AdapterLogo adapter={a} size={44} />, blurb: a?.description ?? "", fieldLabel: (k) => a?.fields.find((f) => f.key === k)?.label ?? k };
    },
  },
  drive: {
    word: msg("Drive"),
    act: msg("Set up"),
    done: msg("Added"),
    Form: DriveSetup,
    useLook: (offer) => {
      const d = useQuery(UI.method.listDriveTemplates, {}).data?.templates.find((x) => x.key === offer.target);
      return { mark: <DriveMark svg={d?.iconSvg} size={44} />, blurb: d?.blurb ?? "", fieldLabel: (k) => d?.vars.find((v) => v.key === k)?.label ?? k };
    },
  },
  custom_connector: {
    word: msg("Connector proposed by the Bot"),
    act: msg("Review"),
    done: msg("Added"),
    Form: CustomConnectorSetup,
    useLook: (offer) => {
      const p = customProposal(offer.options);
      return {
        mark: (
          <Glyph>
            <Plug size={20} />
          </Glyph>
        ),
        blurb: p.description,
        fieldLabel: plain,
        // The whole address or command, never cut: it is what is agreed to.
        detail: (
          <div className="mx-3.5 mb-3 rounded-control bg-well px-3 py-2 text-meta leading-[18px]">
            <p className="text-ink-3">{p.transport === "http" ? t("Not from the library. It connects to:") : t("Not from the library. It runs:")}</p>
            <p className="mt-1 font-mono break-all text-ink">{commandLine(p)}</p>
            {p.needs.length ? <p className="mt-1 text-ink-3">{t("Asks for: {{names}}", { names: p.needs.join(", ") })}</p> : null}
          </div>
        ),
      };
    },
  },
  secret: {
    word: msg("Secret"),
    act: msg("Add"),
    done: msg("Added"),
    Form: SecretSetup,
    useLook: () => ({
      mark: (
        <Glyph>
          <KeyRound size={20} />
        </Glyph>
      ),
      blurb: t("You type its value; the Bot is not shown it."),
      fieldLabel: plain,
    }),
  },
  knowledge_folder: {
    word: msg("Folder to search"),
    act: msg("Add"),
    done: msg("Added"),
    Form: KnowledgeSetup,
    useLook: () => ({
      mark: (
        <Glyph>
          <FolderSearch size={20} />
        </Glyph>
      ),
      blurb: t("Makes the documents in this workspace folder searchable."),
      fieldLabel: plain,
    }),
  },
};

// An offer of a kind this console does not know: named, and not opened.
export const unknownKind: Pick<OfferKindDef, "word" | "useLook"> = {
  word: msg("Suggestion"),
  useLook: () => ({
    mark: (
      <Glyph>
        <Plug size={20} />
      </Glyph>
    ),
    blurb: t("This console is older than the server and cannot open this. Reload the page."),
    fieldLabel: plain,
  }),
};
