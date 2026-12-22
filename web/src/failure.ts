import { t } from "./i18n";

/** Refusals that any request can meet, by error code. */
const refusals: Record<string, string> = { forbidden: t.changeForbidden, loginRequired: t.sessionExpired, apiError: t.apiError };

/**
 * A failed request's message: the page's own words for the code, a missing right, an ended session,
 * or other when the server refused for a reason without words. The code "apiError" means that no
 * answer came.
 */
export function failure(code = "failed", messages: Record<string, string> = {}, other = t.mgFailed) {
  return messages[code] ?? refusals[code] ?? other;
}
