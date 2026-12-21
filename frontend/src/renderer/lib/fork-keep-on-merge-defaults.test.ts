// Fork: retention seam (FORK.md, "Keep sessions on merge"). The fork keeps
// worker sessions open when their PR merges unless the person turns
// archive-on-merge on. Upstream #11127 moved the choice from onboarding's
// project defaults to the daemon's Archive on merge setting (off in the fork);
// onboarding's defaults must never turn it on per project.
import { afterEach, describe, expect, it } from "vitest";
import { chosenProjectConfig, INITIAL_PROJECT_DEFAULTS, projectDefaultsConfig, readProjectDefaults, saveProjectDefaults } from "./project-defaults";

afterEach(() => window.localStorage.clear());

describe("fork: new projects keep sessions on merge by default", () => {
	it("onboarding's initial choices carry no archive-on-merge", () => {
		expect(INITIAL_PROJECT_DEFAULTS).not.toHaveProperty("archiveOnMerge");
	});

	it("saving onboarding pages never sets archive-on-merge on a project", () => {
		saveProjectDefaults({ orchestratorAgent: "codex", workerAgent: "claude-code" });
		saveProjectDefaults({ review: true, fixChecks: true });
		const chosen = readProjectDefaults();
		expect(projectDefaultsConfig(chosen).terminateOnPrMerge).not.toBe(true);
		expect(chosenProjectConfig(chosen).terminateOnPrMerge).not.toBe(true);
	});

	it("the onboarding page's untouched state adds projects that keep sessions", () => {
		expect(projectDefaultsConfig(INITIAL_PROJECT_DEFAULTS).terminateOnPrMerge).not.toBe(true);
		expect(chosenProjectConfig(INITIAL_PROJECT_DEFAULTS).terminateOnPrMerge).not.toBe(true);
	});

	it("a stored pre-#11127 archiveOnMerge choice does not reach new projects", () => {
		window.localStorage.setItem("ao.projectDefaults", JSON.stringify({ ...INITIAL_PROJECT_DEFAULTS, archiveOnMerge: true }));
		expect(projectDefaultsConfig(readProjectDefaults()).terminateOnPrMerge).not.toBe(true);
	});
});
