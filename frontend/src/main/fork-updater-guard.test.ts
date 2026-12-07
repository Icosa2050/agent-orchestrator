import { afterEach, describe, expect, it, vi } from "vitest";
import { guardUpdater } from "./fork-updater-guard";

// Fork: updater seam (FORK.md, sync 2026-12-07 pass 2).
describe("fork updater guard", () => {
	it("never constructs the updater when disabled and stays inert", async () => {
		const construct = vi.fn(() => ({ channel: "latest" }));
		const guard = guardUpdater(construct, { disabled: true });
		const updater = guard.updater as unknown as Record<string, unknown> & {
			on: (event: string, listener: () => void) => unknown;
			checkForUpdates: () => Promise<unknown>;
			downloadUpdate: () => Promise<unknown>;
			setFeedURL: (url: unknown) => void;
		};
		updater.autoDownload = true;
		updater.on("update-available", () => undefined);
		updater.setFeedURL({ provider: "generic", url: "https://example.invalid" });
		await expect(updater.checkForUpdates()).resolves.toBeNull();
		await expect(updater.downloadUpdate()).rejects.toThrow("not available");
		expect(construct).not.toHaveBeenCalled();
		expect(guard.availability()).toBe("disabled");
	});

	it("logs a construction error once and carries on without the updater", async () => {
		const construct = vi.fn((): object => {
			throw new Error('App version is not a valid semver version: "netcheck"');
		});
		const log = vi.fn();
		const guard = guardUpdater(construct, { disabled: false, log });
		const updater = guard.updater as unknown as Record<string, unknown> & { checkForUpdates: () => Promise<unknown> };
		expect(() => { updater.disableDifferentialDownload = true; }).not.toThrow();
		expect(() => updater.channel).not.toThrow();
		await expect(updater.checkForUpdates()).resolves.toBeNull();
		expect(guard.availability()).toBe("failed");
		expect(construct).toHaveBeenCalledTimes(1);
		expect(log).toHaveBeenCalledTimes(1);
	});

	it("constructs a working updater lazily, once, and binds its methods", () => {
		class Fake { channel = "latest"; read() { return this.channel; } }
		const construct = vi.fn(() => new Fake());
		const guard = guardUpdater(construct, { disabled: false });
		expect(construct).not.toHaveBeenCalled();
		guard.updater.channel = "nightly";
		const { read } = guard.updater;
		expect(read()).toBe("nightly");
		expect(guard.availability()).toBe("available");
		expect(construct).toHaveBeenCalledTimes(1);
	});
});

// Electron main imports auto-updater.ts at load. electron-updater's MacUpdater
// throws for a non-semver version ("netcheck"); that must not escape the import.
describe("auto-updater with a non-semver app version", () => {
	afterEach(() => {
		vi.doUnmock("electron");
		vi.doUnmock("electron-updater");
		vi.doUnmock("./mac-differential-v2-updater");
		vi.doUnmock("../shared/fork-identity");
		vi.resetModules();
		vi.restoreAllMocks();
	});

	for (const local of [true, false]) {
		it(`loads and reports the updater unavailable (LOCAL_DISTRIBUTION=${local})`, async () => {
			vi.resetModules();
			const error = new Error('App version is not a valid semver version: "netcheck"');
			const reads = vi.fn();
			vi.doMock("../shared/fork-identity", async (importOriginal) => ({ ...await importOriginal<typeof import("../shared/fork-identity")>(), LOCAL_DISTRIBUTION: local }));
			vi.doMock("electron-updater", () => ({ get autoUpdater() { reads(); throw error; } }));
			vi.doMock("./mac-differential-v2-updater", () => ({ MacDifferentialV2Updater: class { constructor() { reads(); throw error; } } }));
			vi.doMock("electron", () => ({
				app: { isPackaged: true, getVersion: () => "netcheck", getPath: () => "/nonexistent", on: vi.fn(), once: vi.fn() },
				powerMonitor: { on: vi.fn(), removeListener: vi.fn() },
				autoUpdater: { on: vi.fn(), removeListener: vi.fn() },
				BrowserWindow: { getAllWindows: () => [] },
				dialog: {},
			}));
			const logged = vi.spyOn(console, "error").mockImplementation(() => undefined);
			vi.spyOn(console, "info").mockImplementation(() => undefined);
			const module = await import("./auto-updater");
			expect(module.getUpdateStatus().state).toBe("unsupported");
			if (local) {
				expect(module.updaterAvailability()).toBe("disabled");
				expect(reads).not.toHaveBeenCalled();
			} else {
				expect(module.updaterAvailability()).toBe("failed");
				expect(module.updaterAvailability()).toBe("failed");
				expect(reads).toHaveBeenCalledTimes(1);
				expect(logged.mock.calls.filter(([message]) => String(message).includes("updater unavailable"))).toHaveLength(1);
			}
		});
	}
});
