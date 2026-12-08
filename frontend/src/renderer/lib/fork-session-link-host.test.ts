import { expect, it } from "vitest";
import { sessionLinkHostScope, withoutLinkQuery } from "./fork-session-link-host";

// Fork: fleet seam (FORK.md, M6).
it("scopes a session link to the machine named by ?host=", () => {
	expect(sessionLinkHostScope(undefined, "h_local", ["h_mini"])).toEqual({ kind: "any" });
	expect(sessionLinkHostScope("h_local", "h_local", ["h_mini"])).toEqual({ kind: "local" });
	expect(sessionLinkHostScope("h_mini", "h_local", ["h_mini"])).toEqual({ kind: "remote", hostId: "h_mini" });
	expect(sessionLinkHostScope("h_other", "h_local", ["h_mini"])).toEqual({ kind: "unknown", hostId: "h_other" });
	// Before this machine's id is known, a non-remote host is not assumed local.
	expect(sessionLinkHostScope("h_local", undefined, ["h_mini"])).toEqual({ kind: "unknown", hostId: "h_local" });
});

it("strips the query and hash before the in-app parser", () => {
	expect(withoutLinkQuery("ao://sessions/ao/ao-1?host=h_mini")).toBe("ao://sessions/ao/ao-1");
	expect(withoutLinkQuery("ao://sessions/ao/ao-1")).toBe("ao://sessions/ao/ao-1");
});
