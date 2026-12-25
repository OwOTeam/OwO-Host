import { useEffect, useState } from "react";
import type { AlertView } from "./Alerts";
import { endpoint, forwardName, type Forward } from "./Forwards";
import { t } from "./i18n";
import type { LightDevice } from "./Lighting";
import type { Entry } from "./Operations";
import type { Peer } from "./Peers";
import { serviceStates, type Service } from "./Processes";
import { alertRows, brief, operationRows, peerRows, planRows, tunnelRows, type Plan } from "./ViewCards";
import type { View as Tunnels } from "./WireGuard";

type Lines = { name: string; note: string }[];
type Samples = Partial<Record<"forwards" | "services" | "lights" | "alerts" | "schedules" | "operations" | "wireguard" | "peers", Lines>>;

async function read<T>(url: string): Promise<T | null> {
  try {
    const response = await fetch(url, { signal: AbortSignal.timeout(5000) });
    return response.ok ? await response.json() : null;
  } catch {
    return null;
  }
}

/** What the picker shows of cards that read their own data; read once when editing starts. Without
 * lights on this host there is no entry for them. */
export function useSamples(editing: boolean, offers: Record<string, boolean>, vmware: boolean): Samples {
  const [samples, setSamples] = useState<Samples>({});
  const { forwards, services, lights, alerts, schedules, operations, wireguard, peers } = offers;
  useEffect(() => {
    if (!editing) return;
    let active = true;
    const add = (part: Samples) => active && setSamples((old) => ({ ...old, ...part }));
    if (forwards)
      void read<{ forwards: Forward[] }>("/api/v1/forwards").then((d) =>
        add({ forwards: d?.forwards.map((f) => ({ name: forwardName(f), note: f.enabled ? endpoint(f.targetIp, f.targetPort) : t.fwdOff })) }),
      );
    if (services)
      void read<{ services: Service[] }>("/api/v1/admin/services").then((d) =>
        add({ services: d?.services.filter((s) => s.allowed).map((s) => ({ name: s.name, note: serviceStates[s.state][1] })) }),
      );
    if (lights)
      void read<{ available: boolean; devices: LightDevice[] | null }>("/api/v1/rgb").then((d) => {
        if (d?.available && d.devices?.length) add({ lights: d.devices.map((l) => ({ name: l.name, note: l.mode })) });
      });
    if (alerts) void read<AlertView>("/api/v1/alerts").then((d) => add({ alerts: d ? alertRows(d).map(brief) : undefined }));
    if (schedules) void read<Plan>("/api/v1/schedules").then((d) => add({ schedules: d ? planRows(d, vmware).map(brief) : undefined }));
    if (operations) void read<{ entries: Entry[] }>("/api/v1/operations").then((d) => add({ operations: d ? operationRows(d.entries).map(brief) : undefined }));
    if (wireguard) void read<Tunnels>("/api/v1/admin/wireguard").then((d) => add({ wireguard: d ? tunnelRows(d).map(brief) : undefined }));
    if (peers) void read<{ peers: Peer[] }>("/api/v1/peers").then((d) => add({ peers: d ? peerRows(d.peers).map(brief) : undefined }));
    return () => {
      active = false;
    };
  }, [editing, forwards, services, lights, alerts, schedules, operations, wireguard, peers, vmware]);
  return samples;
}
