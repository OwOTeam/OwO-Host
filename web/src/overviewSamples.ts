import { useEffect, useState } from "react";
import { endpoint, forwardName, type Forward } from "./Forwards";
import { t } from "./i18n";
import type { LightDevice } from "./Lighting";
import { serviceStates, type Service } from "./Processes";

type Lines = { name: string; note: string }[];
type Samples = Partial<Record<"forwards" | "services" | "lights", Lines>>;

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
export function useSamples(editing: boolean, offers: Record<string, boolean>): Samples {
  const [samples, setSamples] = useState<Samples>({});
  const { forwards, services, lights } = offers;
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
    return () => {
      active = false;
    };
  }, [editing, forwards, services, lights]);
  return samples;
}
