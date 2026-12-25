import { useCallback, useEffect, useState } from "react";
import { Confirm } from "./Confirm";
import { failure } from "./failure";
import { fmt, t } from "./i18n";
import type { Machine } from "./Inventory";
import { call } from "./manageApi";
import { Outcome, type Report } from "./toast";

/** What VMware asks, for the questions seen holding up a power off; others show their id. */
const prompts: Record<string, string> = { "msg.tools.toolsImage": t.stuckToolsPrompt };
const errors: Record<string, string> = {
  notStuck: t.stuckGone,
  vmrestUnmanaged: t.stuckUnmanaged,
  stillStuck: t.stuckStill,
  confirmRequired: t.powerConfirm,
  unsupported: t.stuckUnsupported,
};

type Step = "release" | "end";

/**
 * Shown when a machine waits, while powering off, for an answer nobody can give: VMware has no way
 * to answer it from here. Releasing restarts vmrest; ending the process is the next step when the
 * question stays.
 */
export function VMStuck({ vm }: { vm: Machine }) {
  const url = "/api/v1/vms/" + encodeURIComponent(vm.id);
  const [prompt, setPrompt] = useState("");
  const [asking, setAsking] = useState<Step | null>(null);
  const [running, setRunning] = useState(false);
  // Releasing is tried first: it lets the machine finish by itself.
  const [mayEnd, setMayEnd] = useState(false);
  const [note, setNote] = useState<Report>({ text: "", failed: false });

  const load = useCallback(async () => {
    const result = await call<{ prompt?: string }>("GET", url + "/prompt");
    if (result.ok) setPrompt(result.data.prompt ?? "");
  }, [url]);
  useEffect(() => {
    if (vm.power === "poweredOff") return setPrompt("");
    void load();
    const timer = window.setInterval(() => void load(), 10000);
    return () => clearInterval(timer);
  }, [vm.power, load]);

  async function run(step: Step) {
    const label = step === "end" ? t.stuckEnd : t.stuckRelease;
    setAsking(null);
    setRunning(true);
    setNote({ text: label + " · " + t.powerRunning, failed: false, busy: true });
    const result = await call("POST", url + "/release", { action: step, confirm: step === "end" && vm.protected ? vm.name : "" });
    setRunning(false);
    if (result.error === "stillStuck" || result.error === "vmrestUnmanaged") setMayEnd(true);
    setNote(
      result.ok
        ? { text: label + " · " + t.powerDone, failed: false }
        : { text: label + " · " + failure(result.error, errors, t.powerFailed), failed: true },
    );
    await load();
  }

  return (
    <>
      {prompt && (
        <div className="notice" role="alert">
          <span>{fmt(t.stuckBody, { prompt: prompts[prompt] ?? prompt })}</span>
          <button type="button" disabled={running} onClick={() => setAsking("release")}>
            {t.stuckRelease}
          </button>
          {mayEnd && (
            <button type="button" className="caution" disabled={running} onClick={() => setAsking("end")}>
              {t.stuckEnd}
            </button>
          )}
        </div>
      )}
      <Outcome report={note} className="result" />
      {asking && (
        <Confirm
          title={(asking === "end" ? t.stuckEnd : t.stuckRelease) + " · " + vm.name}
          name={asking === "end" && vm.protected ? vm.name : undefined}
          onYes={() => void run(asking)}
          onNo={() => setAsking(null)}
        >
          <p>{asking === "end" ? t.stuckEndBody : t.stuckReleaseBody}</p>
        </Confirm>
      )}
    </>
  );
}
