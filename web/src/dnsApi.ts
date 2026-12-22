// What the internal DNS page and its groups share: a record as the helper reports it, and changes.
import { adminChange, adminError } from "./adminApi";
import type { Send } from "./Elevate";
import { t, withNote } from "./i18n";

export interface Rec {
  name: string;
  address?: string;
  address6?: string;
  below: boolean;
  comment: string;
  group: string;
  enabled: boolean;
  /** Replaces a public name. */
  public: boolean;
  /** Connected devices have no route to one of its addresses. */
  unreachable: boolean;
  thisHost: boolean;
}
/** Codes that mean something else here than on the other host pages. */
const messages: Record<string, string> = {
  notInstalled: t.dnErrNotInstalled,
  name: t.dnErrName,
  address: t.dnErrAddress,
  comment: t.dnErrComment,
  group: t.dnErrGroup,
  groupExists: t.dnErrGroupExists,
  groupEmpty: t.dnErrGroupEmpty,
  groupGone: t.dnErrGroupGone,
  notFound: t.dnErrNotFound,
};
export function dnsError(body: { error?: string; detail?: string }) {
  const own = messages[body.error ?? ""];
  if (!own) return adminError(body);
  return body.detail ? withNote(own, body.detail) : own;
}

/** Sends a change to the internal DNS; its failure says what is wrong in this page's words. */
export async function change(send: Send, path: string, method: string, body: unknown, done = "") {
  const result = await adminChange(send, "/dns" + path, method, body, done);
  if (result.message.failed && result.body.error) result.message.text = dnsError(result.body);
  return result;
}
