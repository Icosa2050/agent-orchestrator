// @vitest-environment node
import { normalizeSessionDeepLink } from "../shared/deep-links";
import { beforeEach, describe, expect, it, vi } from "vitest";

const electron = vi.hoisted(() => ({ app: { isPackaged: false, setAsDefaultProtocolClient: vi.fn() } }));
vi.mock("electron", () => electron);

import {
	classifySessionDeepLink,
	findSessionDeepLinkArg,
	registerSessionProtocol,
} from "./session-deep-link";

const ok = (url: string) => ({ ok: true, url });
const rejected = (reason: "malformed" | "unsupported") => ({ ok: false, reason });

describe("classifySessionDeepLink", () => {
	it("accepts a session route and hands it on as the icosa-orchestrator:// form", () => {
		expect(classifySessionDeepLink("ao://sessions/proj/s-1")).toEqual(ok("icosa-orchestrator://sessions/proj/s-1"));
		expect(classifySessionDeepLink("AO://Sessions/proj/s-1/")).toEqual(ok("icosa-orchestrator://sessions/proj/s-1"));
	});

	it("keeps ids stable across decode and re-encode", () => {
		expect(classifySessionDeepLink("ao://sessions/my_project/s%C3%A9")).toEqual(ok("icosa-orchestrator://sessions/my_project/s%C3%A9"));
		expect(classifySessionDeepLink("ao://sessions/a%2Dz/s%31")).toEqual(ok("icosa-orchestrator://sessions/a-z/s1"));
	});

	it("accepts artifact routes, which the shell resolves like ao-app:// ones", () => {
		expect(classifySessionDeepLink("ao://sessions/proj/s-1/artifacts/dir/notes%20a.md")).toEqual(
			ok("icosa-orchestrator://sessions/proj/s-1/artifacts/dir/notes%20a.md"),
		);
		expect(classifySessionDeepLink("ao://sessions/proj/s-1/artifacts/..")).toEqual(rejected("malformed"));
		expect(classifySessionDeepLink("ao://sessions/proj/s-1/artifacts/a%0Ab")).toEqual(rejected("malformed"));
	});

	it.each([
		"",
		"ao://",
		"ao://sessions",
		"ao://sessions/proj",
		"ao://sessions//s-1",
		"ao://sessions/proj/s-1/extra",
		"ao://sessions/proj/s-1?x=1",
		"ao://sessions/proj/s-1#frag",
		"ao://user:pw@sessions/proj/s-1",
		"ao://user@sessions/proj/s-1",
		"ao://sessions:80/proj/s-1",
		"ao://sessions/%E0%A4%A/s-1",
		"ao://sessions/proj%2Fx/s-1",
		"ao://sessions/proj/s-1%00",
		"ao://sessions/proj/s%0A1",
		"ao://sessions/pro j/s-1",
		"ao://sessions/proj/s-1\n",
		"ao://sessions/%20/s-1",
		`ao://sessions/${"a".repeat(3000)}/s-1`,
		"https://sessions/proj/s-1",
		"ao-app://sessions/proj/s-1",
	])("rejects malformed link %j", (link) => {
		expect(classifySessionDeepLink(link)).toEqual(rejected("malformed"));
	});

	it("reports well-formed links to other routes as unsupported", () => {
		expect(classifySessionDeepLink("ao://settings")).toEqual(rejected("unsupported"));
		expect(classifySessionDeepLink("ao://kill/proj/s-1")).toEqual(rejected("unsupported"));
	});

	it("never carries actions: a route-looking verb is not a session link", () => {
		expect(classifySessionDeepLink("ao://sessions/proj/s-1/kill")).toEqual(rejected("malformed"));
	});

	// Fork: scheme seam (FORK.md): the hand-off is the fork's own session scheme.
	it("produces links the existing icosa-orchestrator:// handler accepts", () => {
		const verdict = classifySessionDeepLink("ao://sessions/proj/s-1");
		expect(verdict.ok && normalizeSessionDeepLink(verdict.url)).toBe("icosa-orchestrator://sessions/proj/s-1");
	});
});

describe("findSessionDeepLinkArg", () => {
	it("finds the ao:// entry in argv and ignores ao-app://", () => {
		expect(findSessionDeepLinkArg(["app", "--flag", "ao://sessions/p/s"])).toBe("ao://sessions/p/s");
		expect(findSessionDeepLinkArg(["app", "ao-app://callback?token=1"])).toBeUndefined();
	});
});

describe("registerSessionProtocol", () => {
	beforeEach(() => electron.app.setAsDefaultProtocolClient.mockClear());

	// Fork: scheme seam (FORK.md, M7): only icosa-orchestrator:// is registered.
	it("never claims ao://, even for a packaged app", () => {
		expect(registerSessionProtocol(true)).toBe(false);
		expect(registerSessionProtocol(true, false)).toBe(false);
		expect(registerSessionProtocol(true, true)).toBe(false);
		expect(electron.app.setAsDefaultProtocolClient).not.toHaveBeenCalled();
	});

	it("leaves an AppImage's claim to its own desktop entry", () => {
		// Fork: the AppImage entry carries icosa-orchestrator only (linux-url-handler.ts).
		expect(registerSessionProtocol(true, true)).toBe(false);
		expect(electron.app.setAsDefaultProtocolClient).not.toHaveBeenCalled();
	});

	it("does not take the scheme from the installed app in an unpackaged build", () => {
		expect(registerSessionProtocol(false)).toBe(false);
		expect(registerSessionProtocol()).toBe(false);
		expect(electron.app.setAsDefaultProtocolClient).not.toHaveBeenCalled();
	});
});
