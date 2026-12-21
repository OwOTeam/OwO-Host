import type { Machine } from "./Inventory";
import { t } from "./i18n";
import { manageError } from "./manageApi";
import { networkLabels } from "./NewVM";
import { useConfig } from "./VMEdit";
import "./manage.css";

const baseName = (path: string) => path.split(/[\\/]/).pop() ?? path;
const gib = (bytes: number) => Math.round((bytes / 2 ** 30) * 10) / 10;

/** Read-only hardware summary with the way into the editor. */
export function VMHardware({ vm }: { vm: Machine }) {
  const { config, error } = useConfig(vm.id);
  return (
    <section className="card vm-hw" aria-labelledby={"hw-" + vm.id}>
      <div className="listHead">
        <h2 id={"hw-" + vm.id}>{t.hardware}</h2>
        <a className="button" href={"/vms/" + encodeURIComponent(vm.id) + "/edit"}>
          {t.editConfig}
        </a>
      </div>
      {error && !config ? (
        <p className="notice pad" role="status">
          {manageError(error)}
        </p>
      ) : !config ? (
        <p className="empty">{t.collecting}</p>
      ) : (
        <dl className="hw-list">
          <div>
            <dt>{t.wizFirmware}</dt>
            <dd>{config.firmware === "efi" ? t.fwEfi : t.fwBios}</dd>
          </div>
          <div>
            <dt>{t.editDisks}</dt>
            <dd>{config.disks.length ? config.disks.map((d) => d.slot + (d.sizeBytes ? " · " + gib(d.sizeBytes) + " GiB" : "")).join(t.listSeparator) : "—"}</dd>
          </div>
          <div>
            <dt>{t.editCDs}</dt>
            <dd>{config.cds.length ? config.cds.map((d) => d.slot + " · " + (d.image ? baseName(d.image) : t.cdEmpty)).join(t.listSeparator) : "—"}</dd>
          </div>
          <div>
            <dt>{t.editNICs}</dt>
            <dd>{config.nics.length ? config.nics.map((n) => n.slot + " · " + (networkLabels[n.type] ?? n.type)).join(t.listSeparator) : "—"}</dd>
          </div>
        </dl>
      )}
    </section>
  );
}
