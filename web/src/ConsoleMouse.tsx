import { useEffect, useState } from "react";
import { Confirm } from "./Confirm";
import { t } from "./i18n";
import type { Machine } from "./Inventory";
import { call, manageError, useManage } from "./manageApi";
import { useCan } from "./session";
import { useTier } from "./tiers";
import { notify } from "./toast";
import { Notice } from "./ui";

/** Says that a machine lacks the mouse its console needs, and adds it while the machine is off. */
export function ConsoleMouse({ vm, onAdded }: { vm: Machine; onAdded: () => void }) {
  const caps = useManage();
  const standard = useTier("standard");
  const mayManage = useCan("vms", "manage");
  const [asking, setAsking] = useState(false);
  const [busy, setBusy] = useState(false);
  const offered = !!caps && standard && mayManage && vm.power === "poweredOff";

  async function add() {
    setAsking(false);
    setBusy(true);
    const result = await call("POST", `/api/v1/vms/${encodeURIComponent(vm.id)}/config`, {
      confirm: vm.protected ? vm.name : "",
      changes: [{ op: "consolePointer" }],
    });
    setBusy(false);
    if (result.ok) {
      notify(t.consoleMouseAdded);
      onAdded();
    } else notify(manageError(result.error), true);
  }

  return (
    <>
      <Notice>
        {t.consoleMouseMissing}
        {offered && (
          <button type="button" disabled={busy} onClick={() => setAsking(true)}>
            {t.consoleMouseAdd}
          </button>
        )}
      </Notice>
      {asking && (
        <Confirm title={t.consoleMouseAdd + " · " + vm.name} name={vm.protected ? vm.name : undefined} label={t.consoleMouseAdd} onYes={() => void add()} onNo={() => setAsking(false)}>
          {vm.protected && <p className="notice">{t.protectedWarn}</p>}
          <p>{t.consoleMouseBody}</p>
        </Confirm>
      )}
    </>
  );
}

/**
 * The same for a stopped machine on its details page: there is no way to the console then, so the
 * offer has to be here as well.
 */
export function StoppedConsoleMouse({ vm }: { vm: Machine }) {
  const [missing, setMissing] = useState(false);
  useEffect(() => {
    let active = true;
    void call<{ enabled?: boolean; pointer?: boolean }>("GET", `/api/v1/vms/${encodeURIComponent(vm.id)}/console`).then(({ ok, data }) => {
      if (active) setMissing(ok && !!data.enabled && !data.pointer);
    });
    return () => {
      active = false;
    };
  }, [vm.id]);
  return missing ? <ConsoleMouse vm={vm} onAdded={() => setMissing(false)} /> : null;
}
