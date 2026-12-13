// Fork: retention seam (FORK.md, "Keep sessions on merge"). The fork keeps
// worker sessions open when their PR merges unless the person turns
// archive-on-merge on. Onboarding's defaults must not turn it on for them:
// fails if INITIAL_PROJECT_DEFAULTS (upstream #8945) flips back to on.
import { afterEach, describe, expect, it } from "vitest";
import { chosenProjectConfig, INITIAL_PROJECT_DEFAULTS, projectDefaultsConfig, readProjectDefaults, saveProjectDefaults } from "./project-defaults";

afterEach(() => window.localStorage.clear());

describe("fork: new projects keep sessions on merge by default", () => {
	it("onboarding's initial choices leave archive-on-merge off", () => {
		expect(INITIAL_PROJECT_DEFAULTS.archiveOnMerge).toBe(false);
	});

	it("saving another onboarding page never turns archive-on-merge on", () => {
		saveProjectDefaults({ orchestratorAgent: "codex", workerAgent: "claude-code" });
		saveProjectDefaults({ review: true, fixChecks: true });
		const chosen = readProjectDefaults();
		expect(chosen?.archiveOnMerge).toBe(false);
		expect(projectDefaultsConfig(chosen).terminateOnPrMerge).toBe(false);
		expect(chosenProjectConfig(chosen).terminateOnPrMerge).toBe(false);
	});

	it("the onboarding page's untouched state adds projects that keep sessions", () => {
		expect(projectDefaultsConfig(INITIAL_PROJECT_DEFAULTS).terminateOnPrMerge).toBe(false);
	});

	it("still honours a person who turns it on", () => {
		saveProjectDefaults({ archiveOnMerge: true });
		expect(projectDefaultsConfig(readProjectDefaults()).terminateOnPrMerge).toBe(true);
	});
});
