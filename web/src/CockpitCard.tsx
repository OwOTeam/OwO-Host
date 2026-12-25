import { useCallback, useEffect, useId, useState } from "react";
import { adminChange, useAdminFeatures } from "./adminApi";
import { Confirm } from "./Confirm";
import { useElevation } from "./Elevate";
import { t } from "./i18n";
import { notify } from "./toast";
import { CopyButton } from "./ui";
import "./cockpit.css";

const installCommand = "sudo apt install --no-install-recommends cockpit cockpit-packagekit cockpit-storaged";

/** Cockpit, the host's web console for package updates, storage and the like: a link when it
 * answers, otherwise the command to install it or an install the helper runs in the background. */
export function CockpitCard() {
  const id = useId();
  const features = useAdminFeatures(true) ?? [];
  const [url, setUrl] = useState<string | null>(null);
  const [asking, setAsking] = useState(false);
  const [installing, setInstalling] = useState(false);
  const { send, dialog } = useElevation();
  const check = useCallback(async () => {
    const data = await fetch("/api/v1/cockpit")
      .then((r) => (r.ok ? r.json() : null))
      .catch(() => null);
    setUrl(data?.url ?? "");
  }, []);
  useEffect(() => void check(), [check]);
  const helper = features.includes("cockpit");

  async function install() {
    setInstalling(true);
    const result = await adminChange(send, "/cockpit/install", "POST", {}, t.ckInstalled);
    if (result.body.error === "noApt") notify(t.ckNoApt, true);
    else if (result.message.text) notify(result.message.text, result.message.failed);
    // The panel checks the port at most every 15 seconds.
    for (let i = 0; result.ok && i < 6; i++) {
      await new Promise((done) => setTimeout(done, 5000));
      await check();
    }
    setInstalling(false);
  }

  if (url === null) return null;
  return (
    <section className="card ck-card" aria-labelledby={id}>
      <div className="listHead">
        <h2 id={id}>Cockpit</h2>
      </div>
      <div className="card-body ck-body">
        {url ? (
          <>
            <p>{t.ckFound}</p>
            <p>
              <a className="button" href={url} target="_blank" rel="noreferrer">
                {t.cockpitOpen}
              </a>{" "}
              <code>{url}</code>
            </p>
          </>
        ) : (
          <>
            <p>{t.ckMissing}</p>
            <p className="ck-command">
              <code>{installCommand}</code>
              <CopyButton text={installCommand} label={t.ckCopy} />
            </p>
            {helper ? (
              <div className="buttons">
                <button disabled={installing} onClick={() => setAsking(true)}>
                  {installing ? t.ckInstalling : t.ckInstall}
                </button>
              </div>
            ) : (
              <small className="ck-muted">{t.ckNoHelper}</small>
            )}
          </>
        )}
      </div>
      {asking && (
        <Confirm
          title={t.ckConfirmTitle}
          label={t.ckInstall}
          onYes={() => {
            setAsking(false);
            void install();
          }}
          onNo={() => setAsking(false)}
        >
          <p>{t.ckConfirmBody}</p>
        </Confirm>
      )}
      {dialog}
    </section>
  );
}
