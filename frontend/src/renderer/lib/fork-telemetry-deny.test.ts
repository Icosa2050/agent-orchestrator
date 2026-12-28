// Fork: telemetry seam (FORK.md, "Telemetry events the fork never sends").
// Fails if an upstream sync lets the events and properties from #10627,
// #10655 and #10659 leave the renderer, even with usage analytics granted.
import { describe, expect, it } from "vitest";
import { FORK_DENIED_EVENTS, FORK_DENIED_PROPERTIES, forkFilterPostHogEvent } from "./fork-telemetry-deny";
import { buildPostHogConfig } from "./telemetry";

type Sent = { event: string; properties: Record<string, unknown> } | null;
const beforeSend = () => buildPostHogConfig("ins_fork-deny").before_send as (event: unknown) => Sent;

describe("fork telemetry deny list", () => {
	it("names the upstream events and properties the fork never sends", () => {
		expect([...FORK_DENIED_EVENTS].sort()).toEqual(["ao.app.web_download_matched", "ao.orchestrators.mode_changed", "ao.projects.click_target_changed", "ao.sessions.archive_on_merge_changed"]);
		for (const key of ["orchestrator_mode", "dead_click_zones", "toast_key", "queued_steer_count", "project_click_opens_orchestrator", "website_distinct_id", "minutes_since_download", "match_method"]) {
			expect(FORK_DENIED_PROPERTIES).toContain(key);
		}
	});

	it("drops every denied event in PostHog's before_send", () => {
		const send = beforeSend();
		expect(send({ event: "ao.app.web_download_matched", properties: { website_distinct_id: "visitor", minutes_since_download: 3, match_method: "ip" } })).toBeNull();
		expect(send({ event: "ao.projects.click_target_changed", properties: { project_click_opens_orchestrator: true, source: "settings" } })).toBeNull();
		expect(send({ event: "ao.orchestrators.mode_changed", properties: { from: "v1", to: "v2", source: "settings" } })).toBeNull();
	});

	it("strips the denied properties from events that still go out", () => {
		const send = beforeSend();
		const event = {
			event: "ao.app.active",
			properties: { orchestrator_mode: "v2", project_click_opens_orchestrator: false, dead_click_zones: ["sidebar"], toast_key: "error.x", queued_steer_count: 2, $set: { project_click_opens_orchestrator: true } },
		};
		const sent = send(event);
		const body = JSON.stringify(sent ?? {});
		for (const key of FORK_DENIED_PROPERTIES) expect(body).not.toContain(key);
	});

	it("leaves an ordinary event alone", () => {
		const event = { event: "ao.app.loaded", properties: { surface: "desktop" } };
		expect(forkFilterPostHogEvent(event)).toBe(event);
		expect(event.properties).toEqual({ surface: "desktop" });
	});
});
