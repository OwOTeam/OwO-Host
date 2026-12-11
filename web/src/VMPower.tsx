import { useRef, useState } from "react";
import t from "./locales/zh-CN.json";

type Action = "on" | "shutdown" | "restart" | "suspend" | "off";

const actions: Record<string, Action[]> = {
  poweredOff: ["on"],
  suspended: ["on"],
  poweredOn: ["shutdown", "restart", "suspend", "off"],
  paused: ["off"],
};
const labels: Record<Action, string> = {
  on: t.actionOn,
  shutdown: t.actionShutdown,
  restart: t.actionRestart,
  suspend: t.actionSuspend,
  off: t.actionOff,
};
const errors: Record<string, string> = {
  busy: t.powerBusy,
  stateConflict: t.powerState,
  confirmRequired: t.powerConfirm,
  unsupported: t.powerUnsupported,
  loginRequired: t.sessionExpired,
};

interface Props {
  id: string;
  name: string;
  power: string;
  protected: boolean;
}

export function VMPower({ id, name, power, protected: guarded }: Props) {
  const [pending, setPending] = useState<Action | null>(null);
  const [typed, setTyped] = useState("");
  const [running, setRunning] = useState(false);
  const [message, setMessage] = useState("");
  const dialog = useRef<HTMLDialogElement>(null);

  async function run(action: Action, confirm = "") {
    setRunning(true);
    setMessage(labels[action] + " · " + t.powerRunning);
    try {
      const response = await fetch(
        "/api/v1/vms/" + encodeURIComponent(id) + "/power",
        { method: "POST", body: JSON.stringify({ action, confirm }) },
      );
      const result = await response.json();
      setMessage(
        labels[action] +
          " · " +
          (response.ok ? t.powerDone : (errors[result.error] ?? t.powerFailed)),
      );
    } catch {
      setMessage(labels[action] + " · " + t.apiError);
    } finally {
      setRunning(false);
    }
  }

  function choose(action: Action) {
    if (action === "on") return void run(action);
    setTyped("");
    setPending(action);
    dialog.current?.showModal();
  }

  return (
    <div className="vm-power">
      <strong>{t.powerActions}</strong>
      <div className="buttons">
        {(actions[power] ?? []).map((action) => (
          <button
            key={action}
            type="button"
            className={
              action === "on" ? "primary" : action === "off" ? "caution" : ""
            }
            disabled={running}
            onClick={() => choose(action)}
          >
            {labels[action]}
          </button>
        ))}
      </div>
      <div role="status">{message}</div>
      <dialog
        ref={dialog}
        aria-labelledby={"confirm-" + id}
        onClose={(event) => {
          if (pending && event.currentTarget.returnValue === "yes")
            void run(pending, typed);
          event.currentTarget.returnValue = "";
          setPending(null);
        }}
      >
        <form method="dialog">
          <h3 id={"confirm-" + id}>
            {pending && labels[pending]} · {name}
          </h3>
          <p>{pending === "off" ? t.confirmOff : t.confirmInterrupt}</p>
          {guarded && (
            <label>
              {t.typeName} <strong>{name}</strong>
              <input
                value={typed}
                onChange={(e) => setTyped(e.target.value)}
                autoComplete="off"
              />
            </label>
          )}
          <div className="buttons">
            <button value="">{t.cancel}</button>
            <button
              className="danger"
              value="yes"
              disabled={guarded && typed !== name}
            >
              {t.confirm}
            </button>
          </div>
        </form>
      </dialog>
    </div>
  );
}
