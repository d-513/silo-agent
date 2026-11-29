import { useQuery } from "@connectrpc/connect-query";
import { Download, RefreshCw, RotateCcw, Undo2 } from "lucide-react";
import { useState, type ReactNode } from "react";
import { Btn } from "../../Btn";
import { ChipRadio } from "../../ChipRadio";
import { ArmedButton, Spinner } from "../../Feedback";
import { ErrorWell, SettingRow } from "../../Field";
import { Group, Notice } from "../kit";
import { Select } from "../../Select";
import { ui } from "../../api";
import { fail } from "../../errors";
import type { Updates } from "../../gen/silo/v1/siloos_pb";
import { UI } from "../../gen/silo/v1/ui_pb";
import { msg, t } from "../../i18n.ts";
import { patch } from "../../query";
import { channelChoices, clock, shownVersion, updatePhase } from "./siloosView";

const modes = [
  { value: "off", label: msg("Off") },
  { value: "download", label: msg("Download") },
  { value: "reboot", label: msg("Download and restart") },
] as const;

const jobWords: Record<string, string> = {
  switch: msg("Moving to the new channel…"),
  check: msg("Checking for an update…"),
  download: msg("Downloading the update…"),
  rollback: msg("Going back to the previous version…"),
};

const failWords: Record<string, string> = {
  switch: msg("Moving to the new channel failed."),
  check: msg("Checking for an update failed."),
  download: msg("Downloading the update failed."),
  rollback: msg("Going back to the previous version failed."),
};

// What a press is doing: one at a time, so a second press never lands on
// the state the first is about to change.
type Busy = "" | "check" | "download" | "rollback" | "restart" | "channel" | "policy";

// UpdatesPanel is the machine's image (bootc). It leads with the one thing
// that matters now (a job at work, an update ready or found, or up to
// date) and its action; then what decides the next update (the channel and
// the automatic policy); then the way back.
export function UpdatesPanel() {
  const [restarting, setRestarting] = useState(false);
  const q = useQuery(UI.method.getSiloOSUpdates, {}, {
    refetchInterval: (query) => (restarting ? 5_000 : query.state.data?.job?.running ? 2_000 : 60_000),
  });
  const u = q.data;
  const [busy, setBusy] = useState<Busy>("");
  const [errs, setErrs] = useState<Partial<Record<Busy, string>>>({});

  // act runs one press: nothing else may start until it answers, its error
  // is shown where it was pressed, and its answer is the page's new state.
  async function act(key: Busy, call: () => Promise<Updates | void>): Promise<boolean> {
    if (busy) return false;
    setBusy(key);
    setErrs((e) => ({ ...e, [key]: "" }));
    try {
      const n = await call();
      if (n) patch(UI.method.getSiloOSUpdates, {}, () => n);
      return true;
    } catch (e) {
      setErrs((x) => ({ ...x, [key]: fail(e) }));
      return false;
    } finally {
      setBusy("");
    }
  }
  const restart = () =>
    void act("restart", async () => {
      await ui.siloOSPower({ action: "reboot" });
      setRestarting(true);
    });

  if (!u) {
    return (
      <Group title={t("Updates")} note={t("Silo and the system update together: each version of SiloOS is one image.")}>
        {q.error ? (
          <div className="px-5 py-4">
            <ErrorWell>{fail(q.error)}</ErrorWell>
          </div>
        ) : (
          <div className="flex items-center gap-2 px-5 py-4 text-small text-ink-2">
            <Spinner size={12} /> {t("Asking the machine…")}
          </div>
        )}
      </Group>
    );
  }

  const job = u.job;
  const working = !!job?.running;
  const locked = working || restarting || !!busy;
  const local = u.channel === "local";
  const failed = job && !job.running && job.error ? job : undefined;
  return (
    <Group title={t("Updates")} note={t("Silo and the system update together: each version of SiloOS is one image.")}>
      <StatusRow u={u} restarting={restarting} busy={busy} locked={locked} err={errs.check || errs.download || errs.restart} onCheck={() => void act("check", () => ui.runSiloOSUpdate({ action: "check" }))} onDownload={() => void act("download", () => ui.runSiloOSUpdate({ action: "download" }))} onRestart={restart} />
      {failed ? (
        <Notice tone="warn">
          <div className="text-ink">{t(failWords[failed.action] ?? failed.action)}</div>
          <div className="mt-0.5 break-words">{failed.error}</div>
          {failed.output ? <BootcSaid output={failed.output} /> : null}
        </Notice>
      ) : null}
      {q.error ? (
        <Notice tone="warn">{t("The machine did not answer just now; this is what it said last. {{error}}", { error: fail(q.error) })}</Notice>
      ) : null}
      <ChannelRow u={u} locked={locked} busy={busy === "channel"} err={errs.channel} onMove={(channel) => act("channel", () => ui.setSiloOSUpdateChannel({ channel }))} />
      {local ? null : <PolicyRow u={u} err={errs.policy} onSet={(policy) => act("policy", () => ui.setSiloOSUpdatePolicy({ policy }))} />}
      {u.rollback ? (
        <SettingRow
          label={t("Previous version")}
          hint={u.rollbackQueued ? t("The machine starts it at its next start.") : t("Going back takes effect at the next start.")}
          error={errs.rollback}
        >
          <div className="flex items-center gap-2">
            <span className="font-mono text-small text-ink-2">{shownVersion(u.rollback)}</span>
            {u.rollbackQueued ? null : busy === "rollback" ? (
              <BusyBtn>{t("Going back…")}</BusyBtn>
            ) : (
              <ArmedButton size="sm" armedLabel={t("Click again to go back")} icon={<Undo2 size={12} />} disabled={locked} onConfirm={() => void act("rollback", () => ui.runSiloOSUpdate({ action: "rollback" }))}>
                {t("Go back")}
              </ArmedButton>
            )}
          </div>
        </SettingRow>
      ) : null}
    </Group>
  );
}

// StatusRow is the group's head row: what the machine runs and the one
// thing to do about it now.
function StatusRow({
  u,
  restarting,
  busy,
  locked,
  err,
  onCheck,
  onDownload,
  onRestart,
}: {
  u: Updates;
  restarting: boolean;
  busy: Busy;
  locked: boolean;
  err?: string;
  onCheck: () => void;
  onDownload: () => void;
  onRestart: () => void;
}) {
  const phase = updatePhase(u, restarting);
  const running = u.version && u.version !== "dev" ? u.version : shownVersion(u.booted) || "—";
  const checked = u.job && u.job.action === "check" && !u.job.running && !u.job.error && u.job.endedAt ? clock(u.job.endedAt, new Date()) : "";
  const check =
    phase === "local" || phase === "working" || phase === "restarting" ? null : busy === "check" ? (
      <BusyBtn>{t("Checking…")}</BusyBtn>
    ) : (
      <Btn size="sm" disabled={locked} icon={<RefreshCw size={12} />} onClick={onCheck}>
        {t("Check now")}
      </Btn>
    );
  const restartBtn =
    busy === "restart" ? (
      <BusyBtn kind="primary">{t("Restarting…")}</BusyBtn>
    ) : (
      <ArmedButton size="sm" kind="primary" armedLabel={t("Click again to restart")} icon={<RotateCcw size={12} />} disabled={locked} onConfirm={onRestart}>
        {t("Restart now")}
      </ArmedButton>
    );

  let label: ReactNode;
  let hint: ReactNode;
  let actions: ReactNode = check;
  switch (phase) {
    case "restarting":
      label = t("Restarting…");
      hint = t("Silo is away while the machine restarts; this page comes back with it.");
      actions = <Spinner size={14} />;
      break;
    case "working":
      label = t(jobWords[u.job?.action ?? ""] ?? u.job?.action ?? "");
      hint = t("Started {{when}}. It goes on if you leave this page.", { when: clock(u.job?.startedAt ?? "", new Date()) });
      actions = <Spinner size={14} />;
      break;
    case "back":
      label = t("Going back to {{version}} at the next start", { version: shownVersion(u.rollback) });
      hint = t("Running {{version}}. Restart to go back now.", { version: running });
      actions = restartBtn;
      break;
    case "staged":
      label = t("{{version}} is ready", { version: shownVersion(u.staged) });
      hint = t("Running {{version}}. The new one is downloaded and is used when the machine restarts.", { version: running });
      actions = restartBtn;
      break;
    case "available":
      label = t("{{version}} is available", { version: shownVersion(u.available) });
      hint = t("Running {{version}}. Download it now, or let automatic updates fetch it.", { version: running });
      actions = (
        <>
          {check}
          {busy === "download" ? (
            <BusyBtn kind="primary">{t("Starting…")}</BusyBtn>
          ) : (
            <Btn size="sm" kind="primary" disabled={locked} icon={<Download size={12} />} onClick={onDownload}>
              {t("Download")}
            </Btn>
          )}
        </>
      );
      break;
    case "local":
      label = t("Running {{version}}", { version: running });
      hint = t("A local build follows no channel, so nothing updates it. Move it to a channel below to get updates.");
      actions = null;
      break;
    default:
      label = t("Up to date");
      hint = checked ? t("Running {{version}} · checked {{when}}", { version: running, when: checked }) : t("Running {{version}}", { version: running });
  }
  return (
    <SettingRow label={label} hint={hint} error={err}>
      <div className="flex flex-wrap items-center justify-end gap-2">{actions}</div>
    </SettingRow>
  );
}

// PolicyRow is the daily update. A choice shows at once and is sent in the
// background; an error puts the saved one back.
function PolicyRow({ u, err, onSet }: { u: Updates; err?: string; onSet: (p: { mode: string; hour: number }) => Promise<boolean> }) {
  const [edit, setEdit] = useState<{ mode: string; hour: number } | null>(null);
  const saved = { mode: u.policy?.mode ?? "download", hour: u.policy?.hour ?? 4 };
  const shown = edit ?? saved;
  const set = (p: { mode: string; hour: number }) => {
    setEdit(p);
    void onSet(p).then(() => setEdit(null));
  };
  const next = u.nextRunAt && !edit ? t("Next: {{when}}.", { when: clock(u.nextRunAt, new Date()) }) : "";
  const what =
    shown.mode === "reboot"
      ? t("Each day at this hour a new version is downloaded, and the machine restarts into it.")
      : shown.mode === "download"
        ? t("Each day at this hour a new version is downloaded; it is used at the next restart.")
        : t("Nothing happens by itself: check and download here.");
  return (
    <SettingRow label={t("Automatic updates")} hint={[what, next].filter(Boolean).join(" ")} error={err}>
      <div className="flex flex-wrap items-center justify-end gap-2">
        <ChipRadio size="sm" label={t("Automatic updates")} value={shown.mode} onChange={(mode) => set({ ...shown, mode })} options={modes.map((m) => ({ value: m.value, label: t(m.label) }))} />
        {shown.mode !== "off" ? (
          <div className="w-[96px]">
            <Select
              ariaLabel={t("Hour")}
              value={String(shown.hour)}
              onChange={(h) => set({ ...shown, hour: Number(h) })}
              options={Array.from({ length: 24 }, (_, h) => ({ value: String(h), label: `${String(h).padStart(2, "0")}:00` }))}
            />
          </div>
        ) : null}
      </div>
    </SettingRow>
  );
}

// ChannelRow says what the machine follows and moves it to another channel
// of its repository: latest, master or a release version the registry has,
// never an image older than the one running (siloosd refuses it; the list
// shows why). The new image is downloaded now and used at the next start,
// like any update.
function ChannelRow({ u, locked, busy, err, onMove }: { u: Updates; locked: boolean; busy: boolean; err?: string; onMove: (channel: string) => Promise<boolean> }) {
  const listed = useQuery(UI.method.listSiloOSUpdateChannels, {}, { enabled: !!u.repository, staleTime: 5 * 60_000, refetchInterval: false });
  const { choices, current } = channelChoices(u.channel, u.tag, u.version, listed.data?.channels);
  // null follows what the machine is on, however late the registry answers.
  const [pick, setPick] = useState<string | null>(null);
  if (!u.repository) return null;
  const value = pick ?? current;
  const picked = choices.find((c) => c.value === value);
  const words: Record<string, string> = {
    local: t("A local build: it follows no channel."),
    latest: t("Stable releases."),
    master: t("A build of every change to Silo: the newest, and the least tried."),
    pinned: t("This one version: nothing newer arrives until you move it."),
    custom: t("An image from another repository: {{image}}", { image: u.booted?.image ?? "" }),
  };
  const moving = value && value !== current && !picked?.disabled;
  return (
    <SettingRow
      label={t("Channel")}
      hint={moving ? t("Moving downloads {{channel}} now; the machine uses it at its next start. An image older than the one running is never offered: go back with Previous version instead.", { channel: value }) : (words[u.channel] ?? u.channel)}
      error={err || (listed.error ? t("The registry did not list its versions: {{error}}", { error: fail(listed.error) }) : undefined)}
    >
      <div className="flex flex-wrap items-center justify-end gap-2">
        <div className="w-[240px]">
          <Select
            ariaLabel={t("Channel")}
            value={value}
            onChange={setPick}
            placeholder={listed.isLoading ? t("Asking the registry…") : t("Pick a channel")}
            options={choices.map((c) => ({ value: c.value, label: c.label, hint: c.hint, disabled: c.disabled }))}
          />
        </div>
        {moving ? (
          busy ? (
            <BusyBtn kind="primary">{t("Asking the registry…")}</BusyBtn>
          ) : (
            <ArmedButton size="sm" kind="primary" armedLabel={t("Click again to move")} disabled={locked} onConfirm={() => void onMove(value).then((ok) => ok && setPick(null))}>
              {t("Move to {{channel}}", { channel: value })}
            </ArmedButton>
          )
        ) : null}
      </div>
    </SettingRow>
  );
}

function BusyBtn({ kind = "secondary", children }: { kind?: "primary" | "secondary"; children: ReactNode }) {
  return (
    <Btn size="sm" kind={kind} disabled aria-busy icon={<Spinner size={11} tone={kind === "primary" ? "on-ink" : "ink"} />}>
      {children}
    </Btn>
  );
}

function BootcSaid({ output }: { output: string }) {
  return (
    <details className="mt-2">
      <summary className="cursor-pointer text-label text-ink-3">{t("What bootc said")}</summary>
      <pre className="mt-2 max-h-[240px] overflow-auto whitespace-pre-wrap break-words rounded-sm bg-surface p-3 font-mono text-label leading-5 text-ink-2">{output}</pre>
    </details>
  );
}
