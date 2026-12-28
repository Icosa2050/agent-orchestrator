// Fork: telemetry seam (FORK.md, "Telemetry events the fork never sends").
// Events and properties upstream added after the fork's consent rules were
// settled that the Icosa build never sends, even with usage analytics on.
// PostHog's before_send (telemetry.ts) runs every capture, including the
// SDK's own, through forkFilterPostHogEvent first.

/** Whole events: dropped before they leave the renderer. */
export const FORK_DENIED_EVENTS: ReadonlySet<string> = new Set([
	// #10627: joins an install to an orchestrator.inc website visitor.
	"ao.app.web_download_matched",
	// #10655: the project-click target preference.
	"ao.projects.click_target_changed",
	// #11127: the archive-on-merge switch and its notice.
	"ao.sessions.archive_on_merge_changed",
	// #12537: Orchestrator V2 adoption and switch-back funnel.
	"ao.orchestrators.mode_changed",
]);

/** Properties stripped from every event that still goes out. */
export const FORK_DENIED_PROPERTIES: readonly string[] = [
	// #10659: dead-click zones, error toast keys, queued steers.
	"dead_click_zones",
	"toast_key",
	"queued_steer_count",
	// #10655: carried on ao.app.loaded / ao.app.active.
	"project_click_opens_orchestrator",
	// #10627: the website match's payload, should it ride on another event.
	"website_distinct_id",
	"minutes_since_download",
	"match_method",
	// #12537, #12994: the V1/V2 mode on the heartbeat and session-state rollup.
	"orchestrator_mode",
];

type PostHogEventLike = { event?: unknown; properties?: Record<string, unknown> | null };

/** The event without the fork-denied properties, or null for a fork-denied event. */
export function forkFilterPostHogEvent<T extends PostHogEventLike>(event: T): T | null {
	if (typeof event.event === "string" && FORK_DENIED_EVENTS.has(event.event)) return null;
	const properties = event.properties;
	if (properties && typeof properties === "object") {
		for (const key of FORK_DENIED_PROPERTIES) delete properties[key];
		const set = properties.$set;
		if (set && typeof set === "object") for (const key of FORK_DENIED_PROPERTIES) delete (set as Record<string, unknown>)[key];
	}
	return event;
}
