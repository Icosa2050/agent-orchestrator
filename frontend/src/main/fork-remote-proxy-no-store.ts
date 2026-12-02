import type { OutgoingHttpHeaders } from "node:http";

// Fork: disk seam (FORK.md). Defense in depth for the daemon's forkAPINoStore
// (backend/internal/httpd/fork_disk_writes.go).
//
// The desktop remote proxy forwards a host's response headers unchanged. A
// host on a build without forkAPINoStore answers its JSON API with no
// Cache-Control, so Chromium's network process stores every polled session
// list (100-200 KB every few seconds) in ~/.ao/electron/Cache. This applies
// the daemon's rule on the desktop side: an API response without its own
// Cache-Control is marked "no-store"; an upstream Cache-Control is kept.
//
// Like the daemon, it leaves the reverse-proxied routes alone (preview/app,
// agent-browser, device/hub): those carry the proxied app's own caching. It
// also leaves preview files (artifacts, static previews) and renders alone,
// which may be reached on the token origin too and carry their own
// validators on hosts that send them. Preview-origin traffic never gets here:
// the caller applies this only to the token (API) origin.

/** The upstream path without the host's path prefix and query, or null when it is not under the prefix. */
function apiPath(upstreamPath: string, prefix: string): string | null {
	const end = upstreamPath.search(/[?#]/);
	const path = end === -1 ? upstreamPath : upstreamPath.slice(0, end);
	if (!prefix) return path;
	return path === prefix || path.startsWith(`${prefix}/`) ? path.slice(prefix.length) || "/" : null;
}

function isAPIPath(path: string): boolean {
	return path === "/api/v1" || path.startsWith("/api/v1/");
}

// /api/v1/sessions/{id}/<tail>: routes whose caching belongs to what they serve.
const OWN_CACHING_TAILS = ["preview/", "agent-browser/", "device/hub/", "renders/"];

function servesOwnCaching(path: string): boolean {
	const rest = path.startsWith("/api/v1/sessions/") ? path.slice("/api/v1/sessions/".length) : null;
	if (rest === null) return false;
	const slash = rest.indexOf("/");
	if (slash === -1) return false;
	const tail = rest.slice(slash + 1);
	return OWN_CACHING_TAILS.some((prefix) => tail.startsWith(prefix));
}

/**
 * Sets `cache-control: no-store` on a relayed API response that has none.
 * `headers` are the outgoing (already filtered) response headers, keyed in
 * lower case as Node delivers them; `upstreamPath` is the path sent upstream,
 * including the host's `prefix` and any query.
 */
export function forkProxyAPINoStore(headers: OutgoingHttpHeaders, upstreamPath: string, prefix: string): void {
	const path = apiPath(upstreamPath, prefix);
	if (path === null || !isAPIPath(path) || servesOwnCaching(path)) return;
	// Node joins a repeated Cache-Control into one string; an empty one counts as none, as in the daemon.
	if (!headers["cache-control"]) headers["cache-control"] = "no-store";
}
