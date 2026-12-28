// Fork (FORK.md, "Agent updates are opt-in"): automatic agent updates start
// off and only ever run on this computer's daemon, never fanned out to hosts.
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { QueryClient } from "@tanstack/react-query";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { SavedRemoteHost } from "../lib/saved-remote-hosts";

const remoteGet = vi.hoisted(() => vi.fn());
vi.mock("../lib/host-clients", async (importOriginal) => ({
	...(await importOriginal<typeof import("../lib/host-clients")>()),
	clientForSessionHost: () => ({ GET: remoteGet, POST: remoteGet }),
}));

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

	it("an update started here is never pushed to a connected remote host", async () => {
		const { syncHarnessUpdateToHosts } = await import("../hooks/useHarnessUpdates");
		const host = { hostId: "host-studio", label: "Studio", status: "connected" } as SavedRemoteHost;
		await expect(syncHarnessUpdateToHosts(new QueryClient(), "claude-code", [host])).resolves.toEqual([]);
		expect(remoteGet).not.toHaveBeenCalled();
	});

	it("Settings offers no switch to push agent updates to hosts", () => {
		const source = readFileSync(resolve(process.cwd(), "src/renderer/components/settings/RemoteHostsSettings.tsx"), "utf8");
		expect(source).toMatch(/FORK_HARNESS_UPDATE_FANOUT && saved\.length > 0 \? \(\s*<SettingsRow label=\{t\("remote\.syncHarnessUpdates"\)\}/);
	});
});
