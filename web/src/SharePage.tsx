import { useParams } from "@tanstack/react-router";
import { Download, LayoutDashboard } from "lucide-react";
import { useEffect, useState } from "react";
import { Body, isFullBleedWidget } from "./dashboard/kinds";
import { obj } from "./dashboard/widgets";
import { shownOf } from "./fold/lifecycle";
import type { ShownWidget } from "./fold/types";
import { t } from "./i18n.ts";

type SharedPayload = {
  title: string;
  name: string;
  widget: ShownWidget;
};

// SharePage renders a public shared widget link (/share/<label>) without
// requiring a Silo session. Maps fill the viewport; other widgets sit in a
// clean centered card.
export function SharePage() {
  const { label } = useParams({ strict: false }) as { label?: string };
  const [item, setItem] = useState<SharedPayload | null>(null);
  const [gone, setGone] = useState(false);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    if (!label) {
      setGone(true);
      setLoading(false);
      return;
    }
    let dead = false;
    setLoading(true);
    setGone(false);
    fetch(`/artifacts/share/${encodeURIComponent(label)}`)
      .then(async (r) => {
        if (!r.ok) throw new Error(String(r.status));
        const body = (await r.json()) as { title?: string; name?: string; widget?: unknown };
        const w = shownOf(body.widget);
        if (!w) throw new Error("invalid");
        if (!dead) {
          const title = body.title || w.title || body.name || t("Widget");
          setItem({ title, name: body.name || "widget.json", widget: { ...w, title } });
          document.title = `${title} · Silo`;
        }
      })
      .catch(() => {
        if (!dead) setGone(true);
      })
      .finally(() => {
        if (!dead) setLoading(false);
      });
    return () => {
      dead = true;
    };
  }, [label]);

  if (loading) {
    return (
      <div className="flex h-dvh flex-col bg-canvas p-4">
        <div className="skeleton mx-auto h-full w-full max-w-[960px] rounded-card" />
      </div>
    );
  }

  if (gone || !item || !label) {
    return (
      <div className="grid h-dvh place-items-center bg-canvas px-4 text-center">
        <div className="max-w-sm space-y-2">
          <h1 className="text-title font-medium text-ink">{t("Nothing shared here")}</h1>
          <p className="text-small text-ink-2">{t("This link was removed, or never existed.")}</p>
        </div>
      </div>
    );
  }

  const fullBleed = isFullBleedWidget(item.widget.kind);
  const downloadHref = `/artifacts/share/${encodeURIComponent(label)}?download=1`;

  return (
    <div className="flex h-dvh flex-col bg-canvas text-ink">
      <header className="flex shrink-0 items-center gap-3 border-b border-line bg-surface px-4 py-2.5">
        <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-sm bg-well text-ink-2">
          <LayoutDashboard size={16} />
        </span>
        <div className="min-w-0 flex-1">
          <h1 className="truncate text-row leading-5 font-medium text-ink">{item.title}</h1>
          {item.widget.source ? <p className="truncate font-mono text-label text-ink-3">{item.widget.source}</p> : null}
        </div>
        <a
          href={downloadHref}
          download={item.name}
          className="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-control px-2.5 text-meta font-medium text-ink-2 transition-colors duration-[160ms] hover:bg-well hover:text-ink"
          title={t("Download")}
        >
          <Download size={14} />
          <span className="hidden sm:inline">{t("Download")}</span>
        </a>
      </header>
      {fullBleed ? (
        <main className="@container flex min-h-0 flex-1 flex-col overflow-hidden bg-surface p-3">
          <Body w={{ ...item.widget, rows: 2, big: true }} data={obj(item.widget.dataJson)} acts={[]} shareLabel={label} />
        </main>
      ) : (
        <main className="min-h-0 flex-1 overflow-auto p-4 sm:p-6">
          <div className="@container mx-auto max-w-[960px] rounded-card bg-surface p-4 shadow-card sm:p-5">
            <Body w={{ ...item.widget, rows: 2, big: true }} data={obj(item.widget.dataJson)} acts={[]} shareLabel={label} />
          </div>
        </main>
      )}
    </div>
  );
}
