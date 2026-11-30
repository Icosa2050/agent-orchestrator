import { LOCAL_DISTRIBUTION } from "../../shared/fork-identity";

/**
 * Fork (Icosa2050): Report a problem offers only the fork's GitHub issues in
 * the local-distribution build: no upstream email (untrivial.ai /
 * orchestrator.inc) and no upstream Discord. Upstream's list stays in
 * ReportProblemContent, so its edits keep merging; this filters it.
 */
export function forkReportProblemLinks<T extends readonly [label: string, href: string, destination: string]>(
	links: readonly T[],
	localDistribution: boolean = LOCAL_DISTRIBUTION,
): T[] {
	return localDistribution ? links.filter(([, , destination]) => destination === "github") : [...links];
}
