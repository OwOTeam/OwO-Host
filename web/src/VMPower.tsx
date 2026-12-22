import { useEffect, useRef, useState } from "react";
import { failure } from "./failure";
import { Icon } from "./Icon";
import { t } from "./i18n";
import { useTier } from "./tiers";
import { Outcome, type Report } from "./toast";

export type Action = "on" | "shutdown" | "restart" | "suspend" | "off" | "pause" | "unpause";

/** Everyday action shown in the list row, by power state. */
const primary: Record<string, Action> = {
  poweredOff: "on",
  suspended: "on",
  poweredOn: "shutdown",
  paused: "unpause",
};
/** Actions that interrupt services; kept apart in the detail row. */
const risky: Record<string, Action[]> = {
  poweredOn: ["restart", "pause", "suspend", "off"],
  paused: ["off"],
};
export const labels: Record<Action, string> = {
  on: t.actionOn,
  shutdown: t.actionShutdown,
  restart: t.actionRestart,
  suspend: t.actionSuspend,
  off: t.actionOff,
  pause: t.actionPause,
  unpause: t.actionUnpause,
};
const doing: Record<Action, string> = {
  on: t.doingOn,
  shutdown: t.doingShutdown,
  restart: t.doingRestart,
  suspend: t.doingSuspend,
  off: t.doingOff,
  pause: t.doingPause,
  unpause: t.doingUnpause,
};
const errors: Record<string, string> = {
  busy: t.powerBusy,
  stateConflict: t.powerState,
  confirmRequired: t.powerConfirm,
  unsupported: t.powerUnsupported,
  vmrestForbidden: t.opVmrestForbidden,
};

export interface PowerTarget {
  id: string;
  name: string;
  power: string;
  protected: boolean;
}
export interface Transition {
  from: string;
  label: string;
  ttl: number;
}

/** Runs power actions for one VM and owns the confirmation dialog. */
export function usePower(
  vm: PowerTarget,
  onStart: (transition: Transition) => void,
) {
  const [pending, setPending] = useState<Action | null>(null);
  const [typed, setTyped] = useState("");
  const [running, setRunning] = useState(false);
  const [message, setMessage] = useState<Report>({ text: "", failed: false });
  const dialog = useRef<HTMLDialogElement>(null);
  const standard = useTier("standard");

  async function run(action: Action, confirm = "") {
    setRunning(true);
    setMessage({ text: labels[action] + " · " + t.powerRunning, failed: false, busy: true });
    try {
      const response = await fetch(
        "/api/v1/vms/" + encodeURIComponent(vm.id) + "/power",
        { method: "POST", body: JSON.stringify({ action, confirm }) },
      );
      const result = await response.json();
      if (response.ok) {
        setMessage({ text: labels[action] + " · " + t.powerDone, failed: false });
        onStart({
          from: vm.power,
          label: doing[action],
          ttl: action === "restart" ? 15000 : 60000,
        });
      } else {
        setMessage({
          text: labels[action] + " · " + (failure(result.error, errors, t.powerFailed)),
          failed: true,
        });
      }
    } catch {
      setMessage({ text: labels[action] + " · " + t.apiError, failed: true });
    } finally {
      setRunning(false);
    }
  }

  function choose(action: Action) {
    // Starting and resuming interrupt nothing, so they run without asking.
    if (action === "on" || action === "unpause") return void run(action);
    setTyped("");
    setPending(action);
    dialog.current?.showModal();
  }

  return {
    vm,
    running,
    message,
    pending,
    typed,
    setTyped,
    setPending,
    dialog,
    run,
    choose,
    quick: primary[vm.power],
    // The basic level keeps to a clean restart; the others can lose work or confuse.
    risky: (risky[vm.power] ?? []).filter((action) => standard || action === "restart"),
  };
}
export type Power = ReturnType<typeof usePower>;

function ActionButton({
  power,
  action,
  disabled,
  quick = false,
}: {
  power: Power;
  action: Action;
  disabled: boolean;
  /** The everyday action carries an icon. */
  quick?: boolean;
}) {
  return (
    <button
      type="button"
      className={quick ? "quick" : action === "off" ? "caution" : ""}
      disabled={disabled || power.running}
      onClick={() => power.choose(action)}
    >
      {quick && <Icon name={action === "shutdown" ? "power" : "play"} />}
      {labels[action]}
    </button>
  );
}

/** The one everyday action for the row. */
export function QuickAction({ power, stale }: { power: Power; stale: boolean }) {
  return (
    <>
      {power.quick && (
        <ActionButton power={power} action={power.quick} disabled={stale} quick />
      )}
      {stale && <small className="hint">{t.stalePower}</small>}
      <Outcome report={power.message} className="result" />
    </>
  );
}

/** Interrupting actions, set apart so they are never next to the safe one. */
export function RiskActions({ power, stale }: { power: Power; stale: boolean }) {
  if (!power.risky.length) return null;
  return (
    <div className="vm-power risk">
      <strong>{t.riskActions}</strong>
      <small>{t.riskHint}</small>
      <div className="buttons">
        {power.risky.map((action) => (
          <ActionButton key={action} power={power} action={action} disabled={stale} />
        ))}
      </div>
    </div>
  );
}

export function PowerDialog({ power }: { power: Power }) {
  const { vm, pending, typed } = power;
  const titleId = "confirm-" + vm.id;
  return (
    <dialog
      ref={power.dialog}
      className="confirm"
      aria-labelledby={titleId}
      onClose={(event) => {
        if (pending && event.currentTarget.returnValue === "yes")
          void power.run(pending, typed);
        event.currentTarget.returnValue = "";
        power.setPending(null);
      }}
    >
      <form method="dialog">
        <h3 id={titleId}>
          {pending && labels[pending]} · {vm.name}
        </h3>
        {vm.protected && <p className="notice">{t.protectedWarn}</p>}
        <p>{pending === "off" ? t.confirmOff : t.confirmInterrupt}</p>
        {vm.protected && (
          <label>
            {t.typeName} <strong>{vm.name}</strong>
            <input
              value={typed}
              onChange={(e) => power.setTyped(e.target.value)}
              autoComplete="off"
            />
          </label>
        )}
        <div className="buttons">
          <button value="">{t.cancel}</button>
          <button
            className="danger"
            value="yes"
            disabled={vm.protected && typed !== vm.name}
          >
            {t.confirm}
          </button>
        </div>
      </form>
    </dialog>
  );
}

/** Shows "shutting down…" until the next poll reports a new state, or the wait runs out. */
export function useTransition(power: string) {
  const [transition, setTransition] = useState<Transition | null>(null);
  useEffect(() => {
    if (!transition) return;
    const timer = window.setTimeout(() => setTransition(null), transition.ttl);
    return () => clearTimeout(timer);
  }, [transition]);
  const moving = transition && transition.from === power ? transition : null;
  return { moving, start: setTransition };
}
