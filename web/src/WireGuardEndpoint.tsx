import { useEffect, useRef, useState } from "react";
import { fmt, t, withNote } from "./i18n";

/** An address WireGuard clients could dial, as GET /api/v1/wireguard/endpoints offers it. */
interface Choice {
  address: string;
  public: boolean;
  interface?: string;
  router?: boolean;
}
interface Offer {
  choices: Choice[];
  default: string;
}

/** Read once per page load: the router's address comes from the internet and changes rarely. */
let offer: Promise<Offer | null> | null = null;
function loadOffer() {
  offer ??= fetch("/api/v1/wireguard/endpoints")
    .then((r) => (r.ok ? r.json() : null))
    .catch(() => null);
  return offer;
}

const custom = "\u0000custom";
const isV6 = (c: Choice) => c.address.includes(":");

/**
 * The endpoint clients dial: one of this host's public or LAN addresses, the router's public IPv4
 * address, or a domain typed in. With fill, an empty value takes the suggested one (a public IPv4
 * address, else the LAN address); IPv6 is offered but never suggested.
 */
export function EndpointField({ id, value, onChange, port, fill = false }: { id: string; value: string; onChange: (value: string) => void; port: number; fill?: boolean }) {
  const [data, setData] = useState<Offer | null | undefined>(undefined);
  const [typing, setTyping] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  // The suggestion is filled in once; after that an empty value is the user's choice.
  const filled = useRef(false);
  useEffect(() => {
    void loadOffer().then(setData);
  }, []);
  useEffect(() => {
    if (!fill || !data || filled.current) return;
    filled.current = true;
    if (data.default && value === "") onChange(data.default);
  }, [fill, data, value, onChange]);

  const choices = data?.choices ?? [];
  const chosen = choices.find((c) => c.address === value);
  const own = typing || (value !== "" && !chosen);
  const hint = own || !chosen ? t.wgEndpointHint : chosen.router ? fmt(t.wgEndpointRouter, { port }) : !chosen.public ? t.wgEndpointLan : isV6(chosen) ? t.wgEndpointV6 : t.wgEndpointPublic;
  const groups = [
    { label: t.wgEndpointPublic4, items: choices.filter((c) => c.public && !isV6(c)) },
    { label: t.wgEndpointPublic6, items: choices.filter((c) => c.public && isV6(c)) },
    { label: t.wgEndpointLanGroup, items: choices.filter((c) => !c.public) },
  ].filter((g) => g.items.length > 0);

  return (
    <div className="field wg-endpoint">
      <label htmlFor={id}>{t.wgEndpoint}</label>
      {data && choices.length > 0 && (
        <select
          id={id}
          value={own ? custom : value}
          onChange={(e) => {
            const next = e.target.value;
            setTyping(next === custom);
            if (next === custom) {
              onChange("");
              requestAnimationFrame(() => input.current?.focus());
            } else onChange(next);
          }}
          aria-describedby={id + "-hint"}
        >
          {value === "" && !own && <option value="">{t.wgEndpointPick}</option>}
          {groups.map((g) => (
            <optgroup key={g.label} label={g.label}>
              {g.items.map((c) => (
                <option key={c.address} value={c.address}>
                  {withNote(c.address, c.router ? t.wgEndpointRouterShort : (c.interface ?? ""))}
                </option>
              ))}
            </optgroup>
          ))}
          <option value={custom}>{t.wgEndpointCustom}</option>
        </select>
      )}
      {(own || !data || choices.length === 0) && (
        <input
          id={data && choices.length > 0 ? id + "-custom" : id}
          ref={input}
          required
          spellCheck={false}
          autoCapitalize="off"
          placeholder="vpn.example.com"
          aria-label={data && choices.length > 0 ? t.wgEndpointCustom : undefined}
          value={value}
          onChange={(e) => onChange(e.target.value)}
          aria-describedby={id + "-hint"}
        />
      )}
      <small id={id + "-hint"}>{hint}</small>
    </div>
  );
}
