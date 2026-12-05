import { HalyardClient } from "@sourcehaven/halyard";
import { caps } from "@sourcehaven/halyard-components";

/** The path of rela's Halyard HTTP binding (halyardui.Prefix). */
export const API_PATH = "/api/halyard";

/**
 * Wraps fetch so every call carries the page's origin. rela answers 403 to an
 * /api/ request without Origin or Referer. The wrapper sets Origin, which a
 * runtime outside the browser sends as is. A browser drops it as a forbidden
 * header and omits Origin on a same-origin GET such as the page or the
 * stream, so the wrapper also pins the referrer policy to same-origin: the
 * Referer then always names this origin, whatever policy the document has.
 */
export function originFetch(origin: string, inner: typeof fetch): typeof fetch {
  return (input, init) => {
    const headers = new Headers(init?.headers);
    headers.set("Origin", origin);
    return inner(input, { ...init, headers, credentials: "same-origin", referrerPolicy: "same-origin" });
  };
}

/** Builds the client of the app: rela's binding on this origin, caps from the renderer registry. */
export function createClient(loc: Pick<Location, "href" | "origin">, inner: typeof fetch): HalyardClient {
  return new HalyardClient({
    base: new URL(API_PATH, loc.href).href,
    caps: caps(),
    fetch: originFetch(loc.origin, inner),
  });
}
