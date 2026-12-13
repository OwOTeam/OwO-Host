import { useState } from "react";
import { Confirm } from "./Confirm";
import type { Machine } from "./Inventory";
import { t } from "./i18n";
import { call, manageError } from "./manageApi";
import "./manage.css";

/** The one place a VM can be deleted from: stopped, not protected, name typed. */
export function VMDelete({ vm, stale }: { vm: Machine; stale: boolean }) {
  const [asking, setAsking] = useState<"" | "delete" | "unregister">("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const reason = vm.protected ? t.deleteProtected : vm.power !== "poweredOff" ? t.deleteNeedsOff : stale ? t.stalePower : "";
  async function remove(kind: "delete" | "unregister") {
    setAsking("");
    setBusy(true);
    setError("");
    const route = "/api/v1/vms/" + encodeURIComponent(vm.id);
    const result =
      kind === "delete" ? await call("DELETE", route, { confirm: vm.name }) : await call("POST", route + "/unregister", { confirm: vm.name });
    if (result.ok) {
      location.assign("/vms");
      return;
    }
    setBusy(false);
    setError(manageError(result.error));
  }
  return (
    <section className="vm-power risk vm-delete" aria-labelledby={"del-" + vm.id}>
      <strong id={"del-" + vm.id}>{t.removeVMTitle}</strong>
      <small>{t.deleteHint}</small>
      <div className="buttons">
        <button type="button" className="caution" disabled={!!reason || busy} onClick={() => setAsking("delete")}>
          {t.deleteVM}
        </button>
        <button type="button" disabled={!!reason || busy} onClick={() => setAsking("unregister")}>
          {t.unregisterVM}
        </button>
      </div>
      <small>{t.unregisterHint}</small>
      {reason && <small>{reason}</small>}
      <div role="status" className="result warn">
        {error}
      </div>
      {asking === "delete" && (
        <Confirm title={t.deleteVM + " · " + vm.name} name={vm.name} label={t.deleteVM} onYes={() => void remove("delete")} onNo={() => setAsking("")}>
          <p>{t.deleteBody}</p>
        </Confirm>
      )}
      {asking === "unregister" && (
        <Confirm title={t.unregisterVM + " · " + vm.name} name={vm.name} label={t.unregisterVM} onYes={() => void remove("unregister")} onNo={() => setAsking("")}>
          <p>{t.unregisterBody}</p>
        </Confirm>
      )}
    </section>
  );
}
