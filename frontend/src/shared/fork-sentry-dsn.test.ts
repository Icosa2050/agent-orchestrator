import { readFileSync } from "node:fs";
import path from "node:path";
import { afterEach, expect, it, vi } from "vitest";
import { daemonSentryDsn, isPublishedSentryBuild } from "./sentry-config";

// Fork: telemetry seam (FORK.md, sync 2026-12-07 pass 2). The bundle carries
// upstream's Sentry DSNs (#9630). A local build bakes AO_PUBLISHED_BUILD="" and
// its -icosa.N versions are never "published", so even with the flag forced on
// no Icosa version resolves a DSN for the daemon or Electron main.
afterEach(() => {
	vi.unstubAllEnvs();
});

const ICOSA_VERSIONS = ["0.15.3-icosa.0", "0.15.3-icosa.2", "0.14.9-icosa.30", "netcheck"];

it("no Icosa version resolves a Sentry DSN, even with AO_PUBLISHED_BUILD=1", () => {
	vi.stubEnv("AO_PUBLISHED_BUILD", "1");
	for (const version of ICOSA_VERSIONS) {
		expect(isPublishedSentryBuild(version, false)).toBe(false);
		expect(daemonSentryDsn(undefined, version, false)).toBe("");
	}
	// Electron main resolves its DSN through the same gate.
	const main = readFileSync(path.join(process.cwd(), "src/main/sentry-main.ts"), "utf8");
	const body = main.slice(main.indexOf("export function electronMainSentryDsn"));
	expect(body.indexOf('if (!isPublishedSentryBuild(version, isDev)) return "";')).toBeGreaterThan(0);
	expect(body.indexOf('if (!isPublishedSentryBuild(version, isDev)) return "";')).toBeLessThan(body.indexOf("DEFAULT_ELECTRON_SENTRY_DSN"));
	// Sync 2026-12-13: upstream added a nightly DSN; it sits behind the same gate.
	expect(body.indexOf('if (!isPublishedSentryBuild(version, isDev)) return "";')).toBeLessThan(body.indexOf("NIGHTLY_ELECTRON_SENTRY_DSN"));
});

it("without the published-build flag no version resolves a DSN", () => {
	vi.stubEnv("AO_PUBLISHED_BUILD", "");
	for (const version of [...ICOSA_VERSIONS, "0.15.3", "0.15.8-rc.1"]) {
		expect(daemonSentryDsn(undefined, version, false)).toBe("");
	}
});
