import { useState } from "react";
import { Confirm } from "./Confirm";
import type { Machine } from "./Inventory";
import { fmt, t } from "./i18n";
import { call, manageError } from "./manageApi";
import { go } from "./nav";
import { notify, Outcome, type Report } from "./toast";
import "./manage.css";

/** The one place a VM can be deleted from: stopped, not protected, name typed. */
export function VMDelete({ vm, stale }: { vm: Machine; stale: boolean }) {
  const [asking, setAsking] = useState(false);
  const [busy, setBusy] = useState(false);
  const [report, setReport] = useState<Report>({ text: "", failed: false });
  const reason = vm.protected ? t.deleteProtected : vm.power !== "poweredOff" ? t.deleteNeedsOff : stale ? t.stalePower : "";
  async function remove() {
    setAsking(false);
    setBusy(true);
    setReport({ text: "", failed: false });
    const result = await call("DELETE", "/api/v1/vms/" + encodeURIComponent(vm.id), { confirm: vm.name });
    if (result.ok) {
      notify(fmt(t.deletedVM, { name: vm.name }));
      go("/vms");
      return;
    }
    setBusy(false);
    setReport({ text: manageError(result.error), failed: true });
  }
  return (
    <section className="vm-power risk vm-delete" aria-labelledby={"del-" + vm.id}>
      <strong id={"del-" + vm.id}>{t.deleteVM}</strong>
      <small>{t.deleteHint}</small>
      <div className="buttons">
        <button type="button" className="caution" disabled={!!reason || busy} onClick={() => setAsking(true)}>
          {t.deleteVM}
        </button>
      </div>
      {reason && <small>{reason}</small>}
      <Outcome report={report} />
      {asking && (
        <Confirm title={t.deleteVM + " · " + vm.name} name={vm.name} label={t.deleteVM} onYes={() => void remove()} onNo={() => setAsking(false)}>
          <p>{t.deleteBody}</p>
        </Confirm>
      )}
    </section>
  );
}
