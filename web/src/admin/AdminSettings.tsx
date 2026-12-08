import { AudioLines, Braces, Cpu, Database, KeyRound, LockKeyhole, Mail, Scale, Search, Server, ShieldCheck, Timer, Variable, Waypoints, X, type LucideIcon } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { Link, Outlet, useMatch, useNavigate, useParams } from "@tanstack/react-router";
import { ActiveBar } from "../bot/SideNav";
import { Count } from "../Count";
import { ErrorWell, SkeletonRows, inputClass } from "../Field";
import { SaveBar } from "../SaveBar";
import { FIRST_SECTION, SECTIONS, isFormSection, isSection, type SectionId } from "./sections";
import { searchSettings, stripFilterTags, type FilterCounts, type SettingsFilter } from "./settingsSearch";
import { SettingsSearchResults, type JumpTarget } from "./SettingsSearchResults";
import { SettingsFormContext, useAdminSettings } from "./useAdminSettings";
import { t } from "../i18n.ts";

const SEARCH_KEY = typeof navigator !== "undefined" && /Mac|iP(hone|ad)/.test(navigator.platform) ? "⌘K" : "Ctrl+K";

const ICONS: Record<SectionId, LucideIcon> = {
  models: Cpu,
  search: Search,
  memory: Database,
  runs: Timer,
  voice: AudioLines,
  connectors: Variable,
  rules: Scale,
  tunnels: Waypoints,
  mail: Mail,
  signin: KeyRound,
  server: Server,
  yaml: Braces,
  network: ShieldCheck,
  https: LockKeyhole,
};

type FlashTarget = { selectors: string[]; nonce: number };

function attrSelector(attr: string, value: string): string {
  return `[${attr}="${value.replace(/["\\]/g, "\\$&")}"]`;
}

function isEditableTarget(el: EventTarget | null): boolean {
  if (!(el instanceof HTMLElement)) return false;
  if (el.isContentEditable) return true;
  const tag = el.tagName;
  if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT") return true;
  return !!el.closest("[contenteditable='true'], .cm-editor");
}

// AdminSettings is the frame of Admin → Settings: the search box and
// categories in a column of their own beside the open one. It holds the form,
// so an edit survives a look at another category, and one Save bar covers them
// all — including inline edits made straight inside search results.
export function AdminSettings() {
  const form = useAdminSettings();
  const navigate = useNavigate();
  const { section } = useParams({ strict: false });
  const inModels = !!useMatch({ from: "/_authed/admin/settings/models", shouldThrow: false });
  const open: SectionId = inModels ? "models" : isSection(section) ? section : FIRST_SECTION;

  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<SettingsFilter>("all");
  const [flash, setFlash] = useState<FlashTarget | null>(null);
  const searchInput = useRef<HTMLInputElement>(null);

  const search = useMemo(
    () =>
      searchSettings({
        query,
        filter,
        fields: form.fields,
        values: form.values,
        providers: form.providers,
        engines: form.engines,
        dnsProviders: form.dnsProviders,
        allowedOf: form.allowedOf,
        connVars: form.connVars,
        autoenable: form.autoenable,
      }),
    [query, filter, form.fields, form.values, form.providers, form.engines, form.dnsProviders, form.allowedOf, form.connVars, form.autoenable],
  );

  const searching = search.active;
  const inForm = searching || isFormSection(open);

  function clearSearch() {
    setQuery("");
    setFilter("all");
  }

  function pickFilter(next: SettingsFilter) {
    // Strip any @tag from the query so clicking a chip always wins cleanly.
    if (search.tagFilter) setQuery((q) => stripFilterTags(q));
    setFilter(next);
  }

  function jump(target: JumpTarget) {
    clearSearch();
    if (target.kind === "section") {
      if (target.section === "models") void navigate({ to: "/admin/settings/models" });
      else void navigate({ to: "/admin/settings/$section", params: { section: target.section } });
      return;
    }
    if (target.kind === "provider") {
      void navigate({ to: "/admin/settings/models/$page", params: { page: "providers" }, search: { provider: target.providerId } });
      return;
    }
    if (target.kind === "allowlist") {
      void navigate({ to: "/admin/settings/models/$page", params: { page: "allowed" }, search: { kind: target.modelKind } });
      return;
    }
    if (target.kind === "field") {
      if (target.providerId) {
        void navigate({ to: "/admin/settings/models/$page", params: { page: "providers" }, search: { provider: target.providerId } });
      } else if (target.section === "models") {
        void navigate({ to: "/admin/settings/models" });
      } else {
        void navigate({ to: "/admin/settings/$section", params: { section: target.section } });
      }
      setFlash({ selectors: [attrSelector("data-setting-key", target.key)], nonce: Date.now() });
      return;
    }
    // Panel target
    if (target.section === "models") void navigate({ to: "/admin/settings/models" });
    else void navigate({ to: "/admin/settings/$section", params: { section: target.section } });
    if (target.panel === "oidc-redirect") {
      setFlash({ selectors: [attrSelector("data-setting-key", "panel-oidc-redirect")], nonce: Date.now() });
    } else if (target.panel === "search-try") {
      setFlash({ selectors: ["#panel-search-try", "#panel-search-try-form"], nonce: Date.now() });
    } else if (target.panel !== "yaml") {
      setFlash({ selectors: [`#panel-${target.panel}`], nonce: Date.now() });
    }
  }

  // ⌘/Ctrl+K (and `/` outside inputs) focuses the settings search input.
  useEffect(() => {
    function onKeyDown(e: KeyboardEvent) {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        searchInput.current?.focus();
        searchInput.current?.select();
      } else if (e.key === "/" && !e.metaKey && !e.ctrlKey && !e.altKey && !isEditableTarget(e.target)) {
        e.preventDefault();
        searchInput.current?.focus();
        searchInput.current?.select();
      }
    }
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, []);

  // Scroll to and briefly highlight a setting jumped to from search results.
  useEffect(() => {
    if (!flash || searching) return;
    let cancelled = false;
    let tries = 0;
    let flashTimer: number | undefined;
    let retryTimer: number | undefined;

    const locate = () => {
      if (cancelled) return;
      let el: HTMLElement | null = null;
      for (const sel of flash.selectors) {
        el = document.querySelector<HTMLElement>(sel);
        if (el) break;
      }
      if (el) {
        el.scrollIntoView({ behavior: "smooth", block: "center" });
        el.classList.remove("silo-setting-flash");
        // Restart animation if jumping to the same element again.
        void el.offsetWidth;
        el.classList.add("silo-setting-flash");
        flashTimer = window.setTimeout(() => {
          el?.classList.remove("silo-setting-flash");
          setFlash(null);
        }, 1550);
        return;
      }
      if (++tries < 8) retryTimer = window.setTimeout(locate, 60);
      else setFlash(null);
    };

    const raf = requestAnimationFrame(locate);
    return () => {
      cancelled = true;
      cancelAnimationFrame(raf);
      if (retryTimer) window.clearTimeout(retryTimer);
      if (flashTimer) window.clearTimeout(flashTimer);
    };
  }, [flash, searching, open]);

  return (
    <SettingsFormContext.Provider value={form}>
      <div className="flex min-h-full max-wide:flex-col">
        <SectionColumn
          open={open}
          searching={searching}
          query={query}
          filter={search.filter}
          counts={search.counts}
          bySection={search.bySection}
          inputRef={searchInput}
          onQuery={setQuery}
          onFilter={pickFilter}
          onClear={clearSearch}
        />
        <div className="silo-admin-form">
          {!inForm && form.err ? <ErrorWell className="mb-4">{form.err}</ErrorWell> : null}
          {form.loading ? (
            <SkeletonRows rows={4} height={88} />
          ) : searching ? (
            <SettingsSearchResults
              query={query}
              result={search}
              onFilter={pickFilter}
              onClear={clearSearch}
              onJump={jump}
            />
          ) : (
            <Outlet />
          )}
          {inForm ? <SaveBar dirty={form.dirty} state={form.formSaver.state} error={form.err} onSave={() => void form.saveForm()} onDiscard={form.discard} /> : null}
        </div>
      </div>
    </SettingsFormContext.Provider>
  );
}

// The search box and categories: a sticky column on a wide window, the search
// box over one sideways-scrolling row on a narrow one.
function SectionColumn({
  open,
  searching,
  query,
  filter,
  counts,
  bySection,
  inputRef,
  onQuery,
  onFilter,
  onClear,
}: {
  open: SectionId;
  searching: boolean;
  query: string;
  filter: SettingsFilter;
  counts: FilterCounts;
  bySection: Partial<Record<SectionId, number>>;
  inputRef: React.RefObject<HTMLInputElement | null>;
  onQuery: (v: string) => void;
  onFilter: (f: SettingsFilter) => void;
  onClear: () => void;
}) {
  const nav = useRef<HTMLElement>(null);
  // In the narrow row the open category can sit past the edge: bring it in.
  useEffect(() => {
    if (!searching) nav.current?.querySelector("[data-tab-on]")?.scrollIntoView({ block: "nearest", inline: "nearest" });
  }, [open, searching]);

  return (
    <div className="flex shrink-0 flex-col max-wide:pt-3 wide:sticky wide:top-0 wide:max-h-screen wide:w-[236px] wide:self-start wide:pt-[30px] wide:pr-3 wide:pb-6 wide:pl-5">
      <h2 className="mb-2 flex h-7 shrink-0 items-center px-3 text-section text-ink-3 max-wide:hidden">{t("Settings")}</h2>
      <div className="relative z-20 shrink-0 max-wide:px-4 max-wide:pb-2 wide:mb-3">
        <SettingsSearchBox
          inputRef={inputRef}
          value={query}
          searching={searching}
          filter={filter}
          counts={counts}
          onChange={onQuery}
          onFilter={onFilter}
          onClear={onClear}
        />
      </div>
      <nav
        ref={nav}
        aria-label={t("Settings")}
        className="flex min-h-0 flex-1 gap-0.5 max-wide:overflow-x-auto max-wide:overscroll-x-contain max-wide:px-4 max-wide:[scrollbar-width:none] wide:flex-col wide:overflow-y-auto max-wide:[&::-webkit-scrollbar]:hidden"
      >
        {SECTIONS.map((s) => {
          const Icon = ICONS[s.id];
          const on = !searching && s.id === open;
          const hits = searching ? (bySection[s.id] ?? 0) : 0;
          const muted = searching && hits === 0;
          return (
            <span key={s.id} className="contents">
              {s.id === "yaml" ? <span aria-hidden className="shrink-0 bg-line max-wide:mx-1.5 max-wide:h-6 max-wide:w-px max-wide:self-center wide:mx-3 wide:my-2 wide:h-px" /> : null}
              <Link
                to={s.id === "models" ? "/admin/settings/models" : "/admin/settings/$section"}
                params={s.id === "models" ? {} : { section: s.id }}
                onClick={searching ? onClear : undefined}
                data-tab-on={on || undefined}
                aria-current={on ? "page" : undefined}
                className={`relative flex h-9 shrink-0 items-center gap-2.5 rounded-control px-3 text-row font-medium whitespace-nowrap transition-[background-color,color] duration-[160ms] ease-quiet outline-offset-[-2px] ${
                  on
                    ? "bg-well text-ink"
                    : muted
                      ? "text-ink-3 hover:bg-well hover:text-ink"
                      : "text-ink-2 hover:bg-well hover:text-ink"
                }`}
              >
                <span className="contents max-wide:hidden">
                  <ActiveBar on={on} />
                </span>
                <Icon size={15} className={`shrink-0 ${on || hits > 0 ? "text-ink" : "text-ink-3"}`} />
                <span className="min-w-0 flex-1 truncate">{t(s.label)}</span>
                {hits > 0 ? <Count n={hits} /> : null}
              </Link>
            </span>
          );
        })}
      </nav>
    </div>
  );
}

// Search input with a quiet quick-filter menu while focused and empty.
function SettingsSearchBox({
  inputRef,
  value,
  searching,
  filter,
  counts,
  onChange,
  onFilter,
  onClear,
}: {
  inputRef: React.RefObject<HTMLInputElement | null>;
  value: string;
  searching: boolean;
  filter: SettingsFilter;
  counts: FilterCounts;
  onChange: (v: string) => void;
  onFilter: (f: SettingsFilter) => void;
  onClear: () => void;
}) {
  const [focused, setFocused] = useState(false);
  const [cursor, setCursor] = useState(-1);

  const quick: { id: SettingsFilter; label: string; count: number }[] = [];
  if (counts.unsaved > 0) quick.push({ id: "unsaved", label: t("Unsaved changes"), count: counts.unsaved });
  if (counts.yaml > 0) quick.push({ id: "yaml", label: t("In silo.yaml"), count: counts.yaml });
  if (counts.env > 0) quick.push({ id: "env", label: t("From environment"), count: counts.env });
  if (counts.machine > 0) quick.push({ id: "machine", label: t("Machine defaults"), count: counts.machine });
  if (counts.restart > 0) quick.push({ id: "restart", label: t("Restart required"), count: counts.restart });

  const showQuick = focused && !searching && quick.length > 0;

  useEffect(() => {
    if (!showQuick) setCursor(-1);
  }, [showQuick]);

  function onKeyDown(e: React.KeyboardEvent<HTMLInputElement>) {
    if (e.key === "Escape") {
      e.preventDefault();
      if (searching || value) onClear();
      else inputRef.current?.blur();
      return;
    }
    if (e.key === "Enter" && searching) {
      const first = document.querySelector<HTMLElement>(
        '[data-settings-results] [data-setting-key] input:not(:disabled), [data-settings-results] [data-setting-key] textarea:not(:disabled), [data-settings-results] [data-setting-key] button[role="switch"]:not(:disabled), [data-settings-results] [data-setting-key] button[aria-haspopup]:not(:disabled), [data-settings-results] button[data-hit-action]',
      );
      if (first) {
        e.preventDefault();
        first.focus();
      }
      return;
    }
    if (!showQuick) return;
    if (e.key === "ArrowDown") {
      e.preventDefault();
      setCursor((c) => (c + 1) % quick.length);
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      setCursor((c) => (c <= 0 ? quick.length - 1 : c - 1));
    } else if (e.key === "Enter" && cursor >= 0 && cursor < quick.length) {
      e.preventDefault();
      onFilter(quick[cursor].id);
      setCursor(-1);
    }
  }

  return (
    <div className="relative">
      <Search size={14} className="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-ink-3" />
      <input
        ref={inputRef}
        type="text"
        role="searchbox"
        aria-label={t("Search settings")}
        placeholder={t("Search settings")}
        autoComplete="off"
        spellCheck={false}
        value={value}
        onFocus={() => setFocused(true)}
        onBlur={() => setFocused(false)}
        onChange={(e) => onChange(e.target.value)}
        onKeyDown={onKeyDown}
        className={`${inputClass} w-full pl-8 text-small ${searching || value ? "pr-8" : "pr-12"}`}
      />
      {searching || value || filter !== "all" ? (
        <button
          type="button"
          onClick={onClear}
          title={t("Clear search")}
          aria-label={t("Clear search")}
          className="absolute top-1/2 right-2 flex h-6 w-6 -translate-y-1/2 items-center justify-center rounded-xs text-ink-3 transition-colors duration-[160ms] ease-quiet hover:text-ink"
        >
          <X size={14} />
        </button>
      ) : (
        <span className="pointer-events-none absolute top-1/2 right-2.5 -translate-y-1/2">
          <kbd className="rounded-xs bg-well px-1.5 py-0.5 font-mono text-micro text-ink-3">{SEARCH_KEY}</kbd>
        </span>
      )}

      {showQuick ? (
        <div
          role="listbox"
          aria-label={t("Quick filters")}
          className="absolute top-full right-0 left-0 z-30 mt-1.5 rounded-card bg-surface p-1.5 shadow-slip"
        >
          <div className="px-2.5 py-1 text-section text-ink-3">{t("Quick filters")}</div>
          {quick.map((item, idx) => (
            <button
              key={item.id}
              type="button"
              role="option"
              aria-selected={cursor === idx}
              onMouseDown={(e) => e.preventDefault()}
              onMouseMove={() => setCursor(idx)}
              onClick={() => onFilter(item.id)}
              className={`flex h-8 w-full items-center justify-between gap-2 rounded-sm px-2.5 text-left text-small transition-colors duration-[160ms] ease-quiet ${
                cursor === idx ? "bg-well text-ink" : "text-ink-2 hover:bg-well hover:text-ink"
              }`}
            >
              <span className="truncate">{item.label}</span>
              <Count n={item.count} />
            </button>
          ))}
          <p className="mt-1 px-2.5 pt-1.5 pb-1 text-micro leading-4 text-ink-3 shadow-[inset_0_1px_0_var(--color-line)]">
            {t("Name, key, env var, or model")}
          </p>
        </div>
      ) : null}
    </div>
  );
}
