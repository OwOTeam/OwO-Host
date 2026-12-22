import { useEffect, useId, useState, type FormEvent } from "react";
import { failure } from "./failure";
import { fmt, t } from "./i18n";
import { missing, useNeeds } from "./needs";
import { useCan } from "./session";
import { Outcome, type Report } from "./toast";
import { Notice } from "./ui";
import "./alerts.css";

interface Rule {
  enabled: boolean;
  value: number;
  duration: number;
  severity?: "warning" | "critical";
}

interface MetricRules {
  cpu: Rule;
  memory: Rule;
  disk: Rule;
  netUp: Rule;
  netDown: Rule;
}

interface Thresholds {
  schemaVersion: number;
  host: MetricRules;
  vms: Record<string, MetricRules>;
}

interface VMItem {
  id: string;
  name: string;
}

const defaultHost = (): MetricRules => ({
  cpu: { enabled: false, value: 90, duration: 30, severity: "warning" },
  memory: { enabled: false, value: 90, duration: 30, severity: "warning" },
  disk: { enabled: true, value: 90, duration: 0, severity: "warning" },
  netUp: { enabled: false, value: 50, duration: 30, severity: "warning" },
  netDown: { enabled: false, value: 50, duration: 30, severity: "warning" },
});

const defaultVM = (): MetricRules => ({
  cpu: { enabled: false, value: 90, duration: 30, severity: "warning" },
  memory: { enabled: false, value: 90, duration: 30, severity: "warning" },
  disk: { enabled: false, value: 100, duration: 0, severity: "warning" },
  netUp: { enabled: false, value: 5000, duration: 30, severity: "warning" },
  netDown: { enabled: false, value: 5000, duration: 30, severity: "warning" },
});

function countEnabled(rules?: MetricRules) {
  if (!rules) return 0;
  return [rules.cpu, rules.memory, rules.disk, rules.netUp, rules.netDown].filter((r) => r.enabled).length;
}

function RuleRows({
  prefix,
  rules,
  items,
  onChange,
  disabled,
}: {
  prefix: string;
  rules: MetricRules;
  items: { key: keyof MetricRules; label: string; unit: string; percent?: boolean; step: string }[];
  onChange: (key: keyof MetricRules, patch: Partial<Rule>) => void;
  disabled: boolean;
}) {
  return (
    <div className="at-table-wrap">
      <table className="at-table">
        <thead>
          <tr>
            <th scope="col">{t.thMetric}</th>
            <th scope="col" className="at-check-cell">
              {t.thEnabled}
            </th>
            <th scope="col">{t.thLimit}</th>
            <th scope="col">{t.thDuration}</th>
            <th scope="col">{t.thSeverity}</th>
          </tr>
        </thead>
        <tbody>
          {items.map((item) => {
            const rule = rules[item.key];
            const rowId = `${prefix}-${item.key}`;
            return (
              <tr key={item.key}>
                <td data-label={t.thMetric}>
                  <label htmlFor={`${rowId}-on`}>{item.label}</label>
                </td>
                <td data-label={t.thEnabled} className="at-check-cell">
                  <input
                    id={`${rowId}-on`}
                    type="checkbox"
                    checked={rule.enabled}
                    disabled={disabled}
                    onChange={(e) => onChange(item.key, { enabled: e.target.checked })}
                  />
                </td>
                <td data-label={t.thLimit}>
                  <div className="at-input-unit">
                    <input
                      id={`${rowId}-val`}
                      aria-label={`${item.label} ${t.thLimit}`}
                      type="number"
                      min={item.percent ? 1 : 0.1}
                      max={item.percent ? 100 : undefined}
                      step={item.step}
                      value={Number.isFinite(rule.value) ? rule.value : ""}
                      disabled={disabled || !rule.enabled}
                      onChange={(e) => onChange(item.key, { value: Number(e.target.value) })}
                    />
                    <span>{item.unit}</span>
                  </div>
                </td>
                <td data-label={t.thDuration}>
                  <input
                    id={`${rowId}-dur`}
                    aria-label={`${item.label} ${t.thDuration}`}
                    className="at-duration"
                    type="number"
                    min={0}
                    max={3600}
                    step={5}
                    value={Number.isFinite(rule.duration) ? rule.duration : 0}
                    disabled={disabled || !rule.enabled}
                    onChange={(e) => onChange(item.key, { duration: Math.max(0, Math.round(Number(e.target.value))) })}
                  />
                </td>
                <td data-label={t.thSeverity}>
                  <select
                    id={`${rowId}-sev`}
                    aria-label={`${item.label} ${t.thSeverity}`}
                    className="at-severity"
                    value={rule.severity === "critical" ? "critical" : "warning"}
                    disabled={disabled || !rule.enabled}
                    onChange={(e) => onChange(item.key, { severity: e.target.value as "warning" | "critical" })}
                  >
                    <option value="warning">{t.sevWarning}</option>
                    <option value="critical">{t.sevCritical}</option>
                  </select>
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

/** Host and per-VM performance threshold rules backed by /api/v1/alerts/thresholds. */
export function AlertThresholds({ onSaved }: { onSaved?: () => void }) {
  const id = useId();
  const [tab, setTab] = useState<"host" | "vm">("host");
  const [thresholds, setThresholds] = useState<Thresholds | null>(null);
  const [vms, setVMs] = useState<VMItem[]>([]);
  const [selectedVM, setSelectedVM] = useState("");
  const [loadFailed, setLoadFailed] = useState(false);
  const readOnly = !useCan("system", "manage");
  // Without Workstation there are no machines to set thresholds for.
  const vmware = !missing(useNeeds(), "vmware");
  const [busy, setBusy] = useState(false);
  const [report, setReport] = useState<Report>({ text: "", failed: false });

  useEffect(() => {
    let active = true;
    Promise.all([
      fetch("/api/v1/alerts/thresholds", { signal: AbortSignal.timeout(5000) }),
      fetch("/api/v1/inventory", { signal: AbortSignal.timeout(5000) }).catch(() => null),
    ])
      .then(async ([thRes, invRes]) => {
        if (!active) return;
        if (!thRes.ok) {
          setLoadFailed(true);
          return;
        }
        const thData = await thRes.json();
        const loaded: Thresholds = thData.thresholds ?? { schemaVersion: 1, host: defaultHost(), vms: {} };
        loaded.vms = loaded.vms ?? {};
        setThresholds(loaded);
        if (invRes && invRes.ok) {
          const invData = await invRes.json();
          const list: VMItem[] = (invData.vms ?? []).map((m: { id: string; name: string }) => ({ id: m.id, name: m.name }));
          setVMs(list);
          setSelectedVM((cur) => (cur && list.some((m) => m.id === cur) ? cur : list[0]?.id ?? ""));
        }
      })
      .catch(() => {
        if (active) setLoadFailed(true);
      });
    return () => {
      active = false;
    };
  }, []);

  function updateHost(key: keyof MetricRules, patch: Partial<Rule>) {
    setThresholds((prev) => {
      if (!prev) return prev;
      return { ...prev, host: { ...prev.host, [key]: { ...prev.host[key], ...patch } } };
    });
  }

  function updateVM(vmID: string, key: keyof MetricRules, patch: Partial<Rule>) {
    setThresholds((prev) => {
      if (!prev) return prev;
      const cur = prev.vms[vmID] ?? defaultVM();
      return { ...prev, vms: { ...prev.vms, [vmID]: { ...cur, [key]: { ...cur[key], ...patch } } } };
    });
  }

  async function save(e: FormEvent) {
    e.preventDefault();
    if (!thresholds || busy || readOnly) return;
    setBusy(true);
    setReport({ text: t.thSaving, failed: false, busy: true });
    try {
      const response = await fetch("/api/v1/alerts/thresholds", {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ ...thresholds, schemaVersion: 1 }),
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) {
        setReport({ text: failure(data.error, { invalid: t.thErrInvalid }, t.thErrSave), failed: true });
        return;
      }
      const next: Thresholds = data.thresholds;
      next.vms = next.vms ?? {};
      setThresholds(next);
      setReport({ text: t.thSaved, failed: false });
      onSaved?.();
    } catch {
      setReport({ text: t.apiError, failed: true });
    } finally {
      setBusy(false);
    }
  }

  const hostItems = [
    { key: "cpu" as const, label: t.thHostCPU, unit: "%", percent: true, step: "1" },
    { key: "memory" as const, label: t.thHostMemory, unit: "%", percent: true, step: "1" },
    { key: "disk" as const, label: t.thHostDisk, unit: "%", percent: true, step: "1" },
    { key: "netUp" as const, label: t.thHostNetUp, unit: "MiB/s", step: "any" },
    { key: "netDown" as const, label: t.thHostNetDown, unit: "MiB/s", step: "any" },
  ];
  const vmItems = [
    { key: "cpu" as const, label: t.thVMCPU, unit: "%", percent: true, step: "1" },
    { key: "memory" as const, label: t.thVMMemory, unit: "%", percent: true, step: "1" },
    { key: "disk" as const, label: t.thVMDisk, unit: "GiB", step: "any" },
    { key: "netUp" as const, label: t.thVMNetUp, unit: "pps", step: "any" },
    { key: "netDown" as const, label: t.thVMNetDown, unit: "pps", step: "any" },
  ];

  const vmRules = selectedVM && thresholds ? (thresholds.vms[selectedVM] ?? defaultVM()) : defaultVM();
  const vmEnabledCount = countEnabled(vmRules);

  return (
    <section className="card" aria-labelledby={id + "title"}>
      <div className="listHead at-head">
        <h2 id={id + "title"}>{t.thTitle}</h2>
        {vmware && (
          <div className="at-tabs" role="tablist" aria-label={t.thTitle}>
            <button type="button" role="tab" aria-selected={tab === "host"} onClick={() => setTab("host")}>
              {t.thTabHost}
            </button>
            <button type="button" role="tab" aria-selected={tab === "vm"} onClick={() => setTab("vm")}>
              {t.thTabVM}
            </button>
          </div>
        )}
      </div>
      <div className="card-body">
        {loadFailed && !thresholds && <Notice role="status">{t.thLoadFailed}</Notice>}
        {readOnly && <Notice>{t.thErrReadOnly}</Notice>}
        {thresholds && (
          <form className="at-body" onSubmit={save}>
            <p className="at-intro">{t.thIntro}</p>
            {tab === "host" ? (
              <RuleRows prefix={`${id}-host`} rules={thresholds.host} items={hostItems} onChange={updateHost} disabled={busy || readOnly} />
            ) : vms.length === 0 ? (
              <p className="at-intro">{t.thVMNone}</p>
            ) : (
              <>
                <div className="at-vm-bar">
                  <label htmlFor={id + "vm"}>{t.thVMSelect}</label>
                  <select id={id + "vm"} value={selectedVM} onChange={(e) => setSelectedVM(e.target.value)}>
                    {vms.map((m) => {
                      const n = countEnabled(thresholds.vms[m.id]);
                      return (
                        <option key={m.id} value={m.id}>
                          {n > 0 ? `${m.name} (${n})` : m.name}
                        </option>
                      );
                    })}
                  </select>
                  <span className="at-vm-badge">{fmt(t.thVMCustom, { n: vmEnabledCount })}</span>
                </div>
                <RuleRows
                  prefix={`${id}-vm-${selectedVM}`}
                  rules={vmRules}
                  items={vmItems}
                  onChange={(k, patch) => updateVM(selectedVM, k, patch)}
                  disabled={busy || readOnly}
                />
                <p className="at-intro">{t.thVMNetNote}</p>
              </>
            )}
            <div className="at-foot">
              <button type="submit" className="primary" disabled={busy || readOnly}>
                {t.thSave}
              </button>
              <Outcome report={report} />
            </div>
          </form>
        )}
      </div>
    </section>
  );
}
