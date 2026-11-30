import { describe, expect, it } from "vitest";
import { forkReportProblemLinks } from "./fork-report-links";

const upstream = [
	["report.github", "https://github.com/Icosa2050/agent-orchestrator/issues/new", "github"],
	["report.discord", "https://discord.gg/x", "discord"],
	["report.email", "mailto:a@untrivial.ai?cc=b@orchestrator.inc", "email"],
] as const;

describe("forkReportProblemLinks", () => {
	it("keeps only the GitHub issues link in the local-distribution build", () => {
		expect(forkReportProblemLinks(upstream)).toEqual([upstream[0]]);
		expect(forkReportProblemLinks(upstream, true)).toEqual([upstream[0]]);
	});

	it("leaves upstream's list unchanged outside the local build", () => {
		expect(forkReportProblemLinks(upstream, false)).toEqual([...upstream]);
	});
});
