import { useQuery } from "@connectrpc/connect-query";
import { useState } from "react";
import { useArmedRow } from "../../Feedback";
import { ErrorWell, SettingRow } from "../../Field";
import { Status } from "../../Lamp";
import { Switch } from "../../Switch";
import { ui } from "../../api";
import { fail } from "../../errors";
import type { OptionalService } from "../../gen/silo/v1/siloos_pb";
import { UI } from "../../gen/silo/v1/ui_pb";
import { t } from "../../i18n.ts";
import { patch } from "../../query";
import { serviceLook } from "../../statusLook";
import { Group } from "../kit";
import { needsSecondPress, wordsOf } from "./services";

// ServicesPanel is the machine's optional services: what SiloOS runs beside
// Silo that Silo works without, each switched on or off. The list is
// siloosd's; the words are services.ts.
export function ServicesPanel() {
  const q = useQuery(UI.method.listSiloOSServices, {}, { refetchInterval: 10_000 });
  const [err, setErr] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState("");
  const { armed, fire } = useArmedRow(5000);
  const list = q.data?.services ?? [];
  if (!q.error && list.length === 0) return null;

  async function set(svc: OptionalService, enabled: boolean) {
    setErr({});
    setBusy(svc.id);
    try {
      const res = await ui.setSiloOSService({ id: svc.id, enabled });
      patch(UI.method.listSiloOSServices, {}, () => res);
    } catch (e) {
      setErr({ [svc.id]: fail(e) });
    } finally {
      setBusy("");
    }
  }

  return (
    <Group title={t("Optional services")} note={t("What this machine runs beside Silo and Silo works without. Off, a service is stopped and stays off across restarts and updates.")}>
      {q.error ? <ErrorWell>{fail(q.error)}</ErrorWell> : null}
      {list.map((svc) => {
        const w = wordsOf(svc.id);
        const isArmed = armed === svc.id;
        const hint = isArmed
          ? `${t(w.loses)} ${t("Press again to switch it off.")}`
          : [w.hint ? t(w.hint) : "", svc.enabled && !svc.inUse ? t("Silo is not set to use it now.") : ""].filter(Boolean).join(" ");
        return (
          <SettingRow key={svc.id} label={w.hint ? t(w.name) : w.name} hint={<span className={isArmed ? "text-vermilion" : undefined}>{hint}</span>} error={err[svc.id]} meta={<Status look={serviceLook(svc.enabled, svc.state)} />}>
            <div className="flex justify-end">
              <Switch
                on={svc.enabled}
                disabled={busy === svc.id}
                title={svc.enabled ? t("Switch off") : t("Switch on")}
                onChange={(to) => {
                  if (needsSecondPress(svc, to)) fire(svc.id, () => void set(svc, to));
                  else void set(svc, to);
                }}
              />
            </div>
          </SettingRow>
        );
      })}
    </Group>
  );
}
