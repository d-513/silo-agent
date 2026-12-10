import { useQuery } from "@connectrpc/connect-query";
import { useNavigate } from "@tanstack/react-router";
import { ArrowUpRight } from "lucide-react";
import { useContext } from "react";
import { BotPageCtx } from "../bot/context";
import { UI } from "../gen/silo/v1/ui_pb";
import { chatLink } from "../links";
import { msg, t } from "../i18n.ts";
import { items, text } from "./widgets";

export type Idea = { title: string; prompt: string };

// ideasOf reads an ideas widget's data: {items: [{title, prompt?}]}.
export function ideasOf(data: Record<string, unknown>): Idea[] {
  return items(data.items)
    .map((x) => ({ title: text(x.title), prompt: text(x.prompt) || text(x.title) }))
    .filter((x) => x.title);
}

// useOpenIdea puts an idea in the main chat's composer and goes there; it is
// never sent for the owner. A draft the owner already started is kept: the
// idea goes in below it. With the chat list not in yet, the chat page itself
// opens the main chat.
export function useOpenIdea() {
  const page = useContext(BotPageCtx);
  const navigate = useNavigate();
  return (prompt: string) => {
    if (!page) return;
    const main = page.chats.find((c) => c.main && c.mine)?.id;
    page.draft.setText((cur) => (!cur.trim() ? prompt : cur.includes(prompt) ? cur : `${cur.trimEnd()}\n\n${prompt}`));
    void navigate(chatLink(page.id, main));
  };
}

// IdeaList is a column of ideas, each a press away from the composer.
export function IdeaList({ ideas }: { ideas: Idea[] }) {
  const open = useOpenIdea();
  return (
    <ul className="space-y-1">
      {ideas.map((idea, i) => (
        <li key={i}>
          <button
            type="button"
            onClick={() => open(idea.prompt)}
            className="group/idea flex w-full items-center gap-2 rounded-control px-2.5 py-2 text-left text-row leading-5 text-ink-2 transition-colors duration-[160ms] hover:bg-well hover:text-ink"
          >
            <span className="min-w-0 flex-1">{idea.title}</span>
            <ArrowUpRight size={13} className="shrink-0 text-ink-3 opacity-0 transition-opacity duration-[160ms] group-hover/idea:opacity-100" />
          </button>
        </li>
      ))}
    </ul>
  );
}

const general = [
  msg("Research a question for me and compare the top three options"),
  msg("Turn my notes into a one-page PDF I can share"),
  msg("Every morning, brief me on what matters today"),
  msg("Watch a web page and tell me when it changes"),
];

// StarterIdeas are what a Bot can do for its owner before it knows them:
// a few things to ask, shaped by what is connected. Shown only on an empty
// board, as a quiet 2-column grid so it never crowds real widgets.
export function StarterIdeas({ botId, name }: { botId: string; name: string }) {
  const attached = useQuery(UI.method.listBotConnectors, { botId }).data?.connectors ?? [];
  const open = useOpenIdea();
  const has = (...keys: string[]) => attached.some((r) => keys.includes(r.connector?.builtin ?? "") || keys.includes(r.connector?.identifier ?? ""));
  const ideas: Idea[] = [];
  const say = (text: string) => ideas.push({ title: text, prompt: text });
  if (has("email", "gmail")) say(t("Go through my unread mail and tell me what needs an answer"));
  if (has("calendar", "google_calendar")) say(t("Plan my week from my calendar"));
  for (const g of general) say(t(g));
  return (
    <section aria-label={t("Things to ask {{name}}", { name })}>
      <h3 className="mb-2.5 text-center text-section leading-4 text-ink-3">{t("Things to ask {{name}}", { name })}</h3>
      <ul className="grid grid-cols-1 gap-2 sm:grid-cols-2">
        {ideas.slice(0, 4).map((idea, i) => (
          <li key={i}>
            <button
              type="button"
              onClick={() => open(idea.prompt)}
              className="group/idea flex h-full w-full items-start gap-2 rounded-control bg-well/70 px-3 py-2.5 text-left text-small leading-5 text-ink-2 transition-colors duration-[160ms] hover:bg-well hover:text-ink"
            >
              <span className="min-w-0 flex-1">{idea.title}</span>
              <ArrowUpRight size={13} className="mt-0.5 shrink-0 text-ink-3 opacity-0 transition-opacity duration-[160ms] group-hover/idea:opacity-100" />
            </button>
          </li>
        ))}
      </ul>
    </section>
  );
}
