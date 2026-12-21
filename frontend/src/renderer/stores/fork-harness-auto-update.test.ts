// Fork (FORK.md, "Agent updates are opt-in"): automatic agent updates start
// off and only ever run on this computer's daemon, never fanned out to hosts.
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { afterEach, describe, expect, it, vi } from "vitest";

async function freshStore() {
	vi.resetModules();
	return (await import("./harness-auto-update-store")).useHarnessAutoUpdateStore;
}

afterEach(() => window.localStorage.clear());

describe("fork: automatic agent updates are opt-in", () => {
	it("are off on a fresh install", async () => {
		expect((await freshStore()).getState().enabled).toBe(false);
	});

	it("stay off for any stored value but an explicit opt-in", async () => {
		window.localStorage.setItem("ao.harnessAutoUpdate", "");
		expect((await freshStore()).getState().enabled).toBe(false);
		window.localStorage.setItem("ao.harnessAutoUpdate", "true");
		expect((await freshStore()).getState().enabled).toBe(true);
	});

	it("the automatic run updates only this computer's daemon", () => {
		const source = readFileSync(resolve(process.cwd(), "src/renderer/components/HarnessUpdateNotice.tsx"), "utf8");
		expect(source).toContain("useStartHarnessUpdate();");
		expect(source).not.toMatch(/useStartHarnessUpdate\([^)]/);
		expect(source).not.toMatch(/clientForSessionHost|remoteHosts/);
	});
});
