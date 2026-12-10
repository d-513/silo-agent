import { Check, GripVertical, RotateCw, SlidersHorizontal, Undo2 } from "lucide-react";
import { useQuery } from "@connectrpc/connect-query";
import { useEffect, useMemo, useState } from "react";
import { Link } from "@tanstack/react-router";
import { ApprovalCard, answer, approveSetAuto } from "../Approval";
import { ui } from "../api";
import { AskSlip } from "../ask/AskCard";
import { Btn } from "../Btn";
import { fail } from "../errors";
import { nextWhen, runWhen } from "../format";
import { UI, type Approval, type Bot, type Chat, type DashboardCard, type DashboardWidget, type FeedPost } from "../gen/silo/v1/ui_pb";
import { t } from "../i18n.ts";
import { Lamp } from "../Lamp";
import { patch, recheck, reload, reloadBot } from "../query";
import { Tip } from "../Tip";
import { ArrangeTools } from "./ArrangeTools";
import { AskBar } from "./AskBar";
import { StarterIdeas } from "./Ideas";
import { computeLayout } from "./layout";
import { SinceLooked } from "./SinceLooked";
import { suggestions } from "./suggestions";
import { useBoardDrag } from "./useBoardDrag";
import { useColumns } from "./useColumns";
import { useWidgetHandlers } from "./useWidgetHandlers";
import { Widget } from "./Widget";
import { reorder } from "./widgets";

// The Dashboard is the owner's board for one Bot, top to bottom: one meta line
// (when the Bot last looked, when it looks next, Look again, Edit layout), what
// needs the owner (approvals on the vermilion ribbon, then Dashboard asks),
// the Feed's new posts, then the widgets in an automatic 12-track grid, and an
// ask bar pinned to the foot for changing any of it in words.
export function DashboardPane({ bot, onError, onQuoted }: { bot: Bot; onError: (s: string) => void; onQuoted: (c: Chat) => void }) {
  const input = { botId: bot.id };
  const q = useQuery(UI.method.listDashboard, input, {
    refetchInterval: (x) => (x.state.data?.curating || x.state.data?.widgets.some((w) => w.busy) ? 4000 : 30000),
  });
  const approvalsQ = useQuery(UI.method.listApprovals, input);
  const data = q.data;
  const approvals = approvalsQ.data?.approvals ?? [];

  // What this visit read: posts and changed widgets stay marked until the
  // owner leaves, though the server counts them read at once. The posts are
  // kept whole here, not as ids over the cache: ListDashboard carries only
  // unread posts, so once marked read they are gone from its answer.
  const [visitPosts, setVisitPosts] = useState<FeedPost[]>([]);
  const [freshIds, setFreshIds] = useState<Set<string>>(new Set());
  const [picked, setPicked] = useState("");
  const [draft, setDraft] = useState("");
  const [looking, setLooking] = useState(false);

  // Edit layout draft state: order, per-widget size/rows overrides, and
  // staged removals (undoable and fully revertible via Cancel).
  const [order, setOrder] = useState<string[] | null>(null);
  const [places, setPlaces] = useState<Record<string, { size: string; rows: number }>>({});
  const [removed, setRemoved] = useState<{ id: string; title: string }[]>([]);
  const [saving, setSaving] = useState(false);

  const [page, ref] = useState<HTMLDivElement | null>(null);
  const cols = useColumns(page);

  useEffect(() => {
    setVisitPosts([]);
    setFreshIds(new Set());
    setPicked("");
    setOrder(null);
    setPlaces({});
    setRemoved([]);
  }, [bot.id]);

  useEffect(() => {
    void recheck(UI.method.listApprovals, input);
  }, [bot.id, bot.status]);

  useEffect(() => {
    if (q.error) onError(fail(q.error));
  }, [q.error]);

  // Read on sight: keep what was new for the visit, then tell the server.
  useEffect(() => {
    if (!data) return;
    const posts = data.posts;
    const fresh = data.widgets.filter((w) => w.fresh).map((w) => w.id);
    const unreadAsks = data.cards.some((c) => !c.read);
    if (!posts.length && !fresh.length && !unreadAsks) return;
    if (posts.length) setVisitPosts((cur) => [...posts.filter((p) => !cur.some((c) => c.id === p.id)), ...cur]);
    if (fresh.length) setFreshIds((cur) => new Set([...cur, ...fresh]));
    ui.markDashboardRead(input)
      .then(() => {
        patch(UI.method.listDashboard, input, (r) => ({
          ...r,
          posts: [],
          cards: r.cards.map((c) => ({ ...c, read: true })),
          widgets: r.widgets.map((w) => ({ ...w, fresh: false })),
        }));
        reloadBot(bot.id);
      })
      .catch(() => {});
  }, [data, bot.id]);

  const removedIds = useMemo(() => new Set(removed.map((r) => r.id)), [removed]);

  const widgets = useMemo(() => {
    const ws = data?.widgets ?? [];
    if (!order) return ws;
    const byId = new Map(ws.map((w) => [w.id, w]));
    const placed = order.map((id) => byId.get(id)).filter((w): w is DashboardWidget => !!w && !removedIds.has(w.id));
    const extras = ws.filter((w) => !order.includes(w.id) && !removedIds.has(w.id));
    return [...placed, ...extras].map((w) => (places[w.id] ? { ...w, ...places[w.id] } : w));
  }, [data?.widgets, order, places, removedIds]);

  const layout = useMemo(() => computeLayout(widgets, cols), [widgets, cols]);
  const pickedWidget = widgets.find((w) => w.id === picked);

  const arranging = order !== null;

  const { drag, start: startDrag, stop: stopDrag } = useBoardDrag({
    enabled: arranging,
    onMove: (fromId, toId) => setOrder((o) => (o ? reorder(o, fromId, toId) : o)),
  });

  async function guard<T>(fn: () => Promise<T>): Promise<T | undefined> {
    onError("");
    try {
      return await fn();
    } catch (e) {
      onError(fail(e));
      return undefined;
    }
  }

  const handlersFor = useWidgetHandlers({
    botId: bot.id,
    guard,
    onPick: (id) => setPicked((p) => (p === id ? "" : id)),
    onQuoted,
  });

  // The board says it is being worked on as soon as the server does.
  const markCurating = () => patch(UI.method.listDashboard, input, (cur) => ({ ...cur, curating: true }));

  // An answered or put-away ask leaves the board at once.
  function dropCard(id: string) {
    patch(UI.method.listDashboard, input, (cur) => ({ ...cur, cards: cur.cards.filter((c) => c.id !== id) }));
    reloadBot(bot.id);
  }

  async function decideApproval(ap: Approval, decision: "allow_once" | "always" | "deny") {
    await answer(() => ui.decideApproval({ id: ap.id, decision }));
    void recheck(UI.method.listApprovals, input);
    reloadBot(bot.id);
  }

  async function autoApprove(ap: Approval) {
    await answer(() => approveSetAuto(bot.id, ap));
    void recheck(UI.method.listApprovals, input);
    reloadBot(bot.id);
  }

  async function submitAsk(card: DashboardCard, values: Record<string, unknown>, apart = false) {
    const r = await guard(() => ui.submitDashboardCard({ botId: bot.id, id: card.id, valuesJson: JSON.stringify(values), newChat: apart }));
    if (!r) return;
    dropCard(card.id);
    if (r.chat) onQuoted(r.chat);
  }

  async function dismissAsk(card: DashboardCard, suppressKind: boolean) {
    const r = await guard(() => ui.dismissDashboardCard({ botId: bot.id, id: card.id, suppressKind }));
    if (r) dropCard(card.id);
  }

  async function quotePost(p: FeedPost, apart: boolean) {
    const r = await guard(() => ui.quoteFeedPost({ botId: bot.id, id: p.id, newChat: apart }));
    if (r?.chat) onQuoted(r.chat);
  }

  async function ask(text: string, widgetId: string) {
    const r = await guard(() => ui.askDashboard({ botId: bot.id, text, widgetId }));
    if (!r) return false;
    setPicked("");
    markCurating();
    void reload(UI.method.listDashboard, input);
    return true;
  }

  async function lookAgain() {
    if (!data?.automationId) return;
    setLooking(true);
    const r = await guard(() => ui.runAutomation({ botId: bot.id, id: data.automationId }));
    setLooking(false);
    if (r) {
      markCurating();
      void reload(UI.method.listDashboard, input);
    }
  }

  function startArrange() {
    setOrder((data?.widgets ?? []).map((w) => w.id));
    setPlaces({});
    setRemoved([]);
    setPicked("");
  }

  function cancelArrange() {
    stopDrag();
    setOrder(null);
    setPlaces({});
    setRemoved([]);
  }

  function stageRemove(w: DashboardWidget) {
    setRemoved((cur) => [...cur, { id: w.id, title: w.title }]);
  }

  function undoRemove() {
    setRemoved((cur) => cur.slice(0, -1));
  }

  function moveStep(id: string, delta: -1 | 1) {
    setOrder((cur) => {
      if (!cur) return cur;
      const visible = cur.filter((x) => !removedIds.has(x));
      const idx = visible.indexOf(id);
      const next = idx + delta;
      if (idx < 0 || next < 0 || next >= visible.length) return cur;
      return reorder(cur, id, visible[next]);
    });
  }

  async function doneArrange() {
    if (!order || saving) return;
    setSaving(true);
    const ws = widgets;
    const toRemove = removed.map((r) => r.id);
    const ok = await guard(async () => {
      for (const id of toRemove) {
        await ui.removeWidget({ botId: bot.id, id });
      }
      if (ws.length) {
        await ui.arrangeDashboard({
          botId: bot.id,
          places: ws.map((w, i) => ({ id: w.id, size: w.size, rows: w.rows, position: i })),
        });
      }
      return true;
    });
    setSaving(false);
    if (ok) {
      patch(UI.method.listDashboard, input, (cur) => ({ ...cur, widgets: ws.map((w, i) => ({ ...w, position: i })) }));
      setOrder(null);
      setPlaces({});
      setRemoved([]);
    }
  }

  useEffect(() => {
    if (!arranging) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        if (drag) {
          stopDrag();
        } else {
          cancelArrange();
        }
      } else if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "s") {
        e.preventDefault();
        void doneArrange();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [arranging, drag, order, places, removed, saving]);

  if (!data) {
    return (
      <div ref={ref} className={board}>
        <div className="grid grid-cols-1 gap-3.5 sm:grid-cols-2">
          {[0, 1, 2, 3].map((i) => (
            <div key={i} className="skeleton h-36 rounded-card" />
          ))}
        </div>
      </div>
    );
  }

  const totalWidgets = data.widgets.length;
  const empty = !totalWidgets && !data.cards.length && !approvals.length && !visitPosts.length;
  const working = data.curating;

  if (empty && !working) {
    return (
      <div ref={ref} className="silo-page mx-auto flex min-h-full max-w-[680px] flex-col justify-center pb-16">
        <h2 className="text-center text-display-sm leading-[38px] font-medium tracking-[-0.02em] text-ink wide:text-display wide:leading-[48px]">{t("Nothing on the board yet")}</h2>
        <p className="mt-2 mb-7 text-center text-ink-2">
          {t("Say what you want to keep an eye on. {{name}} builds it once and keeps it current.", { name: bot.name })}
        </p>
        <AskBar botName={bot.name} big draft={draft} setDraft={setDraft} onAsk={ask} />
        <div className="mt-4 flex flex-wrap justify-center gap-2">
          {suggestions().map((s) => (
            <button
              key={s.label}
              type="button"
              onClick={() => setDraft(s.label)}
              className="inline-flex h-[34px] items-center gap-2 rounded-control bg-surface px-3 text-small font-medium text-ink-2 shadow-card transition-[color,box-shadow] duration-[160ms] hover:text-ink hover:shadow-float"
            >
              <span className="grid h-[18px] w-[18px] place-items-center rounded-[5px] bg-well">
                <s.icon size={12} />
              </span>
              {s.label}
            </button>
          ))}
        </div>
        <div className="mt-10">
          <StarterIdeas botId={bot.id} name={bot.name} />
        </div>
      </div>
    );
  }

  const lastRemoved = removed[removed.length - 1];

  return (
    <div ref={ref} className={`relative flex min-h-full flex-col ${board}`}>
      <div className="mb-3.5 flex min-h-8 min-w-0 flex-wrap items-center gap-x-2.5 gap-y-2 text-meta text-ink-3">
        {working ? (
          <span className="flex min-w-0 items-center gap-2">
            <Lamp status="working" />
            <span className="shimmer-text truncate">{t("{{name}} is working on the board", { name: bot.name })}</span>
            {data.chatId && data.automationId ? (
              <Link
                to="/bots/$botId/automations/$automationId"
                params={{ botId: bot.id, automationId: data.automationId }}
                className="shrink-0 text-ink-2 hover:text-ink hover:underline"
              >
                {t("Watch")}
              </Link>
            ) : null}
          </span>
        ) : (
          <>
            <span className="truncate">{data.curatedAt ? t("Curated {{when}}", { when: runWhen(data.curatedAt) }) : t("Not curated yet")}</span>
            {data.automationId ? (
              <>
                <span aria-hidden>·</span>
                <Tip content={t("Change when the Bot looks again")}>
                  <Link
                    to="/bots/$botId/automations/$automationId"
                    params={{ botId: bot.id, automationId: data.automationId }}
                    className="shrink-0 border-b border-dotted border-line-strong text-ink-2 hover:text-ink"
                  >
                    {data.nextAt ? t("next {{when}}", { when: nextWhen(data.nextAt) }) : t("Set schedule")}
                  </Link>
                </Tip>
                <button
                  type="button"
                  disabled={looking}
                  onClick={() => void lookAgain()}
                  aria-label={t("Look again now")}
                  title={t("Look again now")}
                  className="grid h-[26px] w-[26px] shrink-0 place-items-center rounded-sm text-ink-2 transition-colors duration-[160ms] hover:bg-well hover:text-ink disabled:opacity-50"
                >
                  <RotateCw size={13.5} />
                </button>
              </>
            ) : null}
          </>
        )}
        <span className="flex-1" />
        {totalWidgets > 0 && !arranging ? (
          <Btn kind="ghost" size="sm" icon={<SlidersHorizontal size={13} />} onClick={startArrange}>
            {t("Edit layout")}
          </Btn>
        ) : null}
      </div>

      {arranging ? (
        <div className="mb-4 flex flex-wrap items-center gap-2.5 rounded-card bg-well px-3.5 py-2 shadow-card">
          <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-2.5 gap-y-1">
            <span className="text-small font-medium text-ink">{t("Editing layout")}</span>
            <span className="text-meta text-ink-3">{t("Drag to reorder, or resize and remove widgets")}</span>
            {lastRemoved ? (
              <button
                type="button"
                onClick={undoRemove}
                className="inline-flex h-6 items-center gap-1.5 rounded-sm bg-surface px-2 text-label font-medium text-ink shadow-card transition-colors duration-[160ms] hover:bg-pressed"
              >
                <Undo2 size={11.5} className="text-cobalt" />
                <span>
                  {removed.length === 1
                    ? t("Undo remove “{{title}}”", { title: lastRemoved.title })
                    : t("Undo remove ({{count}})", { count: removed.length })}
                </span>
              </button>
            ) : null}
          </div>
          <div className="flex shrink-0 items-center gap-1.5">
            <Btn kind="ghost" size="sm" disabled={saving} onClick={cancelArrange}>
              {t("Cancel")}
            </Btn>
            <Btn kind="primary" size="sm" disabled={saving} icon={<Check size={13} />} onClick={() => void doneArrange()}>
              {t("Done")}
            </Btn>
          </div>
        </div>
      ) : null}

      {!arranging && (approvals.length || data.cards.length) ? (
        <section aria-label={t("Needs you")} className={`mb-4 grid gap-3.5 ${cols > 1 ? "grid-cols-2" : "grid-cols-1"}`}>
          {approvals.map((ap) => (
            <ApprovalCard key={ap.id} approval={ap} onDecide={(d) => decideApproval(ap, d)} onAutoApprove={() => autoApprove(ap)} />
          ))}
          {data.cards.map((c) => (
            <AskSlip key={c.id} botId={bot.id} card={c} onSubmit={submitAsk} onDismiss={dismissAsk} />
          ))}
        </section>
      ) : null}

      {!arranging && visitPosts.length ? (
        <div className="mb-4">
          <SinceLooked botId={bot.id} posts={visitPosts} onQuote={quotePost} />
        </div>
      ) : null}

      {widgets.length ? (
        <div className="grid grid-cols-12 grid-flow-row-dense items-stretch gap-3.5">
          {widgets.map((w, i) => (
            <Widget
              key={w.id}
              botId={bot.id}
              w={w}
              cols={cols}
              placed={layout[w.id]}
              fresh={freshIds.has(w.id)}
              selected={picked === w.id}
              arranging={arranging}
              dragging={drag?.id === w.id}
              onDragStart={startDrag(w.id, w.title)}
              arrange={
                <ArrangeTools
                  w={w}
                  cols={cols}
                  index={i}
                  total={widgets.length}
                  onSize={(size, rows) => setPlaces((p) => ({ ...p, [w.id]: { size, rows } }))}
                  onMoveStep={(delta) => moveStep(w.id, delta)}
                  onRemove={() => stageRemove(w)}
                />
              }
              handlers={handlersFor(w)}
            />
          ))}
        </div>
      ) : arranging ? (
        <div className="rounded-card bg-well px-6 py-10 text-center">
          <p className="text-body text-ink-2">{t("All widgets removed.")}</p>
          <p className="mt-1 text-meta text-ink-3">{t("Click Done to save, or Undo to bring them back.")}</p>
        </div>
      ) : null}

      {/* Floating drag ghost while reordering widgets. */}
      {drag ? (
        <div
          aria-hidden
          className="pointer-events-none fixed top-0 left-0 z-50 flex items-center gap-2 rounded-card bg-surface px-4 py-3 shadow-slip"
          style={{
            width: drag.width,
            transform: `translate3d(${drag.x - drag.offsetX}px, ${drag.y - drag.offsetY}px, 0) scale(1.01)`,
          }}
        >
          <GripVertical size={14} className="shrink-0 text-cobalt" />
          <span className="min-w-0 flex-1 truncate text-small font-medium text-ink">{drag.title}</span>
        </div>
      ) : null}

      {/* Pinned to the foot of the page however little is on the board. */}
      {!arranging ? (
        <div className="sticky bottom-0 z-10 -mx-1 mt-auto bg-gradient-to-b from-transparent to-canvas to-30% px-1 pt-6 pb-3">
          {/* A line to the Bot, not a page-wide field. */}
          <div className="mx-auto w-full min-[960px]:w-[70%]">
            <AskBar
              botName={bot.name}
              picked={pickedWidget ? { id: pickedWidget.id, title: pickedWidget.title } : undefined}
              onUnpick={() => setPicked("")}
              draft={draft}
              setDraft={setDraft}
              onAsk={ask}
            />
          </div>
        </div>
      ) : null}
    </div>
  );
}

// The board takes the available room up to a comfortable ceiling so widgets
// breathe without stretching endlessly on ultrawide monitors.
const board = "w-full max-w-[1440px] px-4 pt-3 pb-4 min-[960px]:px-6 min-[960px]:pt-4";
