import { useEffect } from "react";
import { StoppedConsoleMouse } from "./ConsoleMouse";
import { clock, mebibytes } from "./format";
import { Icon } from "./Icon";
import { t } from "./i18n";
import {
  stateLabels,
  stateTone,
  useInventory,
  type Machine,
  type Snapshot,
} from "./Inventory";
import { OperationTable, useOperations } from "./Operations";
import { useCan } from "./session";
import { Connection, Dot, Notice, PageHeader } from "./ui";
import { VMUsage } from "./VMUsage";
import { VMNetwork } from "./VMNetwork";
import { VMNote } from "./VMNote";
import { useManage } from "./manageApi";
import { VMClone } from "./VMClone";
import { VMDelete } from "./VMDelete";
import { VMMaintain } from "./VMMaintain";
import { VMHardware } from "./VMHardware";
import { VMSnapshots } from "./VMSnapshots";
import { VMStuck } from "./VMStuck";
import { setPageTitle } from "./panelTitle";
import { useTier } from "./tiers";
import { PowerDialog, QuickAction, RiskActions, usePower, useTransition } from "./VMPower";

function Detail({
  vm,
  snapshot,
  status,
  stale,
}: {
  vm: Machine;
  snapshot: Snapshot;
  status: string;
  stale: boolean;
}) {
  const { moving, start } = useTransition(vm.power);
  const power = usePower(vm, start);
  const { entries, failed } = useOperations(vm.id);
  const operable = snapshot.canOperate;
  const caps = useManage();
  const standard = useTier("standard");
  const mayManage = useCan("vms", "manage");
  const manageable = operable && !!caps && standard && mayManage;
  useEffect(() => {
    setPageTitle(vm.name);
  }, [vm.name]);
  return (
    <>
      <PageHeader
        title={vm.name}
        status={
          <span className="identity">
            <span className={"pill " + (moving ? "hold" : (stateTone[vm.power] ?? ""))}>
              <Dot />
              {moving ? moving.label : (stateLabels[vm.power] ?? vm.power)}
            </span>
            {vm.protected && (
              <span className="badge lock">
                <Icon name="lock" />
                {t.protected}
              </span>
            )}
          </span>
        }
      >
        {operable && (
          <div className="identity-actions">
            <QuickAction power={power} stale={stale} />
            {vm.power === "poweredOn" && (
              <a className="button" href={`/vms/${encodeURIComponent(vm.id)}/console`}>
                <Icon name="vms" />
                {t.console}
              </a>
            )}
            <PowerDialog power={power} />
          </div>
        )}
      </PageHeader>
      <code className="vm-path">{vm.path}</code>
      {vm.partial && <Notice>{t.partialRow}</Notice>}
      {operable && <VMStuck key={vm.id} vm={vm} />}
      {manageable && vm.power === "poweredOff" && <StoppedConsoleMouse key={vm.id} vm={vm} />}
      <div className="vm-columns">
        <div>
          <VMUsage vm={vm} />
          <VMNetwork key={vm.id + vm.power} id={vm.id} />
        </div>
        <div>
          <section className="card vm-facts" aria-labelledby="facts-title">
            <div className="listHead">
              <h2 id="facts-title">{t.facts}</h2>
              <Connection tone={status === "connected" ? "ok" : "warn"}>
                {t[status as keyof typeof t] as string}
                {stale && " · " + t.stale}
              </Connection>
            </div>
            <dl>
              <div>
                <dt>{t.cpu}</dt>
                <dd>{vm.cpu ?? "—"}</dd>
              </div>
              <div>
                <dt>{t.memory}</dt>
                <dd>{mebibytes(vm.memoryMiB)}</dd>
              </div>
              <div>
                <dt>{t.source}</dt>
                <dd>{t[snapshot.source]}</dd>
              </div>
              <div>
                <dt>{t.updated}</dt>
                <dd>{snapshot.updatedAt ? clock(snapshot.updatedAt) : t.never}</dd>
              </div>
            </dl>
          </section>
          {operable && <RiskActions power={power} stale={stale} />}
          <VMNote id={vm.id} note={vm.note} editable={snapshot.canNote && standard} />
        </div>
      </div>
      {manageable && <VMHardware vm={vm} />}
      {manageable && <VMSnapshots vm={vm} stale={stale} />}
      {manageable && <VMClone vm={vm} stale={stale} canCreate={!!caps?.canCreate} />}
      {manageable && <VMMaintain vm={vm} stale={stale} />}
      <section className="card" aria-labelledby="vm-ops-title">
        <div className="listHead">
          <h2 id="vm-ops-title">{t.opThisVM}</h2>
        </div>
        <OperationTable entries={entries} failed={failed} showTarget={false} />
      </section>
      {manageable && <VMDelete vm={vm} stale={stale} />}
    </>
  );
}

export function VMDetail({ id }: { id: string }) {
  const { snapshot, status } = useInventory();
  const vm = snapshot?.vms.find((v) => v.id === id);
  const valid = !!snapshot?.updatedAt;
  const stale = valid && status !== "connected" && status !== "partial";
  return (
    <main id="vm-detail" tabIndex={-1}>
      <a className="back" href="/vms">
        ‹ {t.backToList}
      </a>
      {snapshot && vm ? (
        <Detail vm={vm} snapshot={snapshot} status={status} stale={stale} />
      ) : snapshot && valid ? (
        <>
          <h1>{t.vmDetail}</h1>
          <Notice>{t.vmMissing}</Notice>
        </>
      ) : (
        <>
          <h1>{t.vmDetail}</h1>
          <p className="empty">{status === "loading" ? t.loading : t[status]}</p>
        </>
      )}
    </main>
  );
}
