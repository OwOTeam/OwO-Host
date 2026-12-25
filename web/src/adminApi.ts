import { useCallback, useEffect, useRef, useState } from "react";
import { change, json, type Send } from "./Elevate";
import { failure } from "./failure";
import { t, withNote } from "./i18n";

/** Error codes of the host access helper, as messages. */
export const adminMessages: Record<string, string> = {
  agentOff: t.admOff,
  agentOld: t.admOldBody,
  notAllowed: t.svErrNotAllowed,
  actionFailed: t.svErrAction,
  servicesFailed: t.svErrList,
  eventsFailed: t.hlEventsFailed,
  invalid: t.admErrInvalid,
  name: t.admErrName,
  exists: t.admErrExists,
  changed: t.admErrChanged,
  homeExists: t.admErrHomeExists,
  notFound: t.admErrNotFound,
  protected: t.admErrProtected,
  password: t.admErrPassword,
  sudoPassword: t.admErrSudoPassword,
  sudoWrongPassword: t.admErrSudoWrong,
  sudoLocked: t.admErrSudoLocked,
  sudoNoPassword: t.admErrSudoNoPassword,
  authUnavailable: t.loginUnavailable,
  superOnly: t.admErrSuperOnly,
  passphrase: t.admErrPassphrase,
  group: t.admErrGroup,
  ssh: t.admErrInvalid,
  busy: t.admErrBusy,
  primaryGroup: t.admErrPrimaryGroup,
  commandFailed: t.admErrCommand,
  sshdMissing: t.admErrSshdMissing,
  includeMissing: t.admErrInclude,
  sshdInvalid: t.admErrSshdInvalid,
  overridden: t.admErrOverridden,
  reloadFailed: t.admErrReload,
  sshFailed: t.admErrSshFailed,
  keys: t.admErrKeys,
  tooManyKeys: t.admErrTooManyKeys,
  keysTooLarge: t.admErrKeysTooLarge,
  noHome: t.admErrNoHome,
  noCA: t.admErrNoCA,
  days: t.admErrInvalid,
  notInstalled: t.wgNotInstalled,
  noApt: t.wgErrNoApt,
  installFailed: t.wgErrInstall,
  packagesBusy: t.admErrPackagesBusy,
  address: t.wgErrAddress,
  address6: t.wgErrAddress6,
  port: t.wgErrPort,
  portTaken: t.wgErrPortTaken,
  endpoint: t.wgErrEndpoint,
  dns: t.wgErrDns,
  routes: t.wgErrRoutes,
  publicKey: t.wgErrPublicKey,
  networkFull: t.wgErrNetworkFull,
  notManaged: t.wgErrNotManaged,
  startFailed: t.wgErrStart,
  stopFailed: t.wgErrService,
  serviceFailed: t.wgErrService,
  syncFailed: t.wgErrSync,
  restartFailed: t.wgErrRestart,
  networkTaken: t.wgErrNetworkTaken,
  lineBreak: t.wgErrLineBreak,
  changedOutside: t.wgErrChangedOutside,
  cannotAdopt: t.wgErrCannotAdopt,
  notEquivalent: t.wgErrNotEquivalent,
  gatewayTaken: t.wgErrGatewayTaken,
  lanDevice: t.wgErrLanDevice,
  lan: t.wgErrLan,
  lan6: t.wgErrLan6,
  forwardFailed: t.wgErrForward,
  guardFailed: t.wgErrGuard,
  backupFailed: t.wgErrBackup,
  qrFailed: t.wgErrQr,
  privateKey: t.wgcErrPrivateKey,
  presharedKey: t.wgcErrPresharedKey,
  serverEndpoint: t.wgcErrEndpoint,
  allowedIps: t.wgcErrAllowed,
  mtu: t.wgcErrMtu,
  keepalive: t.wgcErrKeepalive,
  configKey: t.wgcErrConfigKey,
  configFormat: t.wgcErrConfigFormat,
  onePeer: t.wgcErrOnePeer,
  noHandshake: t.wgcErrNoHandshake,
  noHandshakeStillUp: t.wgcErrStillUp,
  default: t.fwErrDefault,
  tooManyRules: t.fwErrRules,
  ruleId: t.fwErrRuleId,
  action: t.fwErrAction,
  protocol: t.fwErrProtocol,
  ports: t.fwErrPorts,
  source: t.fwErrSource,
  comment: t.fwErrComment,
  denyAll: t.fwErrDenyAll,
  trialPending: t.fwErrTrial,
  noTrial: t.fwErrNoTrial,
  firewallUnavailable: t.fwErrUnavailable,
  firewallFailed: t.fwErrFailed,
  interface: t.dnErrInterface,
  suffix: t.dnErrSuffix,
  upstream: t.dnErrUpstream,
  duplicate: t.dnErrDuplicate,
  tooMany: t.dnErrTooMany,
  dnsPortTaken: t.dnErrPortTaken,
  dnsFailed: t.dnErrFailed,
  systemDisk: t.usbErrSystem,
  mounted: t.usbErrMounted,
  notMounted: t.usbErrNotMounted,
  fsType: t.usbErrFsType,
  inUse: t.usbErrInUse,
  mountFailed: t.usbErrMount,
  unmountFailed: t.usbErrUnmount,
  ejectFailed: t.usbErrEject,
  cleanupFailed: t.clErrFailed,
  failed: t.mgFailed,
};

/** A failure's message, with the program's own words when the helper sent them. */
export function adminError(body: { error?: string; detail?: string }) {
  const text = failure(body.error, adminMessages);
  return body.detail ? withNote(text, body.detail) : text;
}

/** The host access pages this panel offers: none without a password or on other systems. */
/** What the privileged helper offers; null until the panel has answered. */
export function useAdminFeatures(enabled: boolean) {
  const [features, setFeatures] = useState<string[] | null>(null);
  useEffect(() => {
    if (!enabled) return;
    fetch("/api/v1/admin")
      .then((r) => (r.ok ? r.json() : null))
      .then((data) => setFeatures(data?.features ?? []), () => setFeatures([]));
  }, [enabled]);
  return features;
}

export type Load<T> = { data: T | null; state: "loading" | "ready" | "off" | "error"; reload: () => Promise<void> };

/**
 * Reads one of the helper's lists. "off" means the helper is not running. With every set, it reads
 * again at that interval while the tab is visible; a failed refresh keeps what is shown.
 */
export function useAdmin<T>(path: string, every = 0): Load<T> {
  const [data, setData] = useState<T | null>(null);
  const [state, setState] = useState<Load<T>["state"]>("loading");
  const shown = useRef(false);
  const reload = useCallback(async () => {
    try {
      const response = await fetch("/api/v1/admin" + path);
      const body = await response.json().catch(() => ({}));
      if (response.ok) {
        setData(body);
        setState("ready");
        shown.current = true;
      } else if (!shown.current || body.error === "agentOff") setState(body.error === "agentOff" ? "off" : "error");
    } catch {
      if (!shown.current) setState("error");
    }
  }, [path]);
  useEffect(() => void reload(), [reload]);
  useEffect(() => {
    if (!every) return;
    const timer = window.setInterval(() => document.visibilityState === "visible" && void reload(), every);
    return () => clearInterval(timer);
  }, [every, reload]);
  return { data, state, reload };
}

/** Sends a change to the helper; the password prompt comes up when needed. */
export async function adminChange(send: Send, path: string, method: string, body: unknown = {}, done = "") {
  const result = await change(send, "/api/v1/admin" + path, json(method, body), adminMessages, done);
  if (result.message.failed && result.body.error) result.message.text = adminError(result.body);
  return result;
}
