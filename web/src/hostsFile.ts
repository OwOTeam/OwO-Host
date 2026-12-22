// Reads the lines of a hosts file into DNS records. The helper checks every record again.

export interface NewRecord {
  name: string;
  address: string;
  address6: string;
  below: boolean;
  comment: string;
  /** Orders the page; empty for none. */
  group: string;
  enabled: boolean;
}
export interface Skipped {
  text: string;
  why: "exists" | "local" | "invalid";
}

/** The name as it will be kept: lower case, and below the suffix when it has no dot. */
export function fullName(text: string, suffix: string) {
  const name = text.trim().toLowerCase().replace(/\.$/, "");
  return name && !name.includes(".") && name !== suffix ? name + "." + suffix : name;
}

const isIPv4 = (s: string) => /^(\d{1,3})(\.\d{1,3}){3}$/.test(s) && s.split(".").every((n) => Number(n) < 256);
const isIPv6 = (s: string) => s.includes(":") && URL.canParse(`http://[${s}]`);
const isName = (s: string) => /^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$/.test(s);
/** Entries every system has for itself; they mean nothing to other devices. */
const isLocal = (address: string, name: string) =>
  /^(127\.|0\.0\.0\.0$|255\.|2(2[4-9]|3\d)\.|::1?$|f[ef])/i.test(address) || /^(localhost|broadcasthost|ip6-.*)$/i.test(name) || /\.(local|localhost|localdomain)$/i.test(name);

/** The records to add, IPv4 and IPv6 of one name joined, and the entries left out. */
export function parseHosts(text: string, suffix: string, existing: string[]) {
  const records = new Map<string, NewRecord>();
  const skipped: Skipped[] = [];
  for (const line of text.split(/\r?\n/)) {
    const [entry, ...rest] = line.split("#");
    const [address, ...names] = entry.trim().split(/\s+/);
    if (!address) continue;
    if (names.length === 0) skipped.push({ text: address, why: "invalid" });
    for (const given of names) {
      const name = fullName(given, suffix);
      const skip = (why: Skipped["why"]) => skipped.push({ text: `${address} ${given}`, why });
      const family = isIPv4(address) ? "address" : isIPv6(address) ? "address6" : null;
      if (!family || !isName(name)) skip("invalid");
      else if (isLocal(address, given)) skip("local");
      else if (existing.includes(name) || records.get(name)?.[family]) skip("exists");
      else {
        const record = records.get(name) ?? { name, address: "", address6: "", below: false, comment: [...rest.join("#").trim()].slice(0, 60).join(""), group: "", enabled: true };
        record[family] = address;
        records.set(name, record);
      }
    }
  }
  return { records: [...records.values()], skipped };
}
