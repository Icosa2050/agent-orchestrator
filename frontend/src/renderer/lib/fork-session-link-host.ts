// Fork: fleet seam (FORK.md, sync 2026-12-07 pass 2, M6). A session link from
// the API (`ao session ls --host <name> --json`, a session's `url`) names the
// machine that made it with ?host=<daemon host id>. Session ids are allocated
// per project on each machine, so the same project/session pair is normal on
// two machines: such a link resolves on its own machine only and never falls
// back to another one.
export type SessionLinkHostScope =
	| { kind: "any" } // no ?host=: this machine first, then saved remotes (upstream behaviour)
	| { kind: "local" }
	| { kind: "remote"; hostId: string }
	| { kind: "unknown"; hostId: string }; // neither this machine nor a saved remote

export function sessionLinkHostScope(
	host: string | undefined,
	localHostId: string | undefined,
	remoteHostIds: readonly string[],
): SessionLinkHostScope {
	if (!host) return { kind: "any" };
	if (localHostId && host === localHostId) return { kind: "local" };
	if (remoteHostIds.includes(host)) return { kind: "remote", hostId: host };
	return { kind: "unknown", hostId: host };
}

// Strips the query a deep link may still carry before the in-app ao:// parser
// (which rejects one) reads it.
export function withoutLinkQuery(link: string): string {
	const cut = link.search(/[?#]/);
	return cut === -1 ? link : link.slice(0, cut);
}
