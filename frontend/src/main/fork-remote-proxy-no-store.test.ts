import { describe, expect, it } from "vitest";
import type { OutgoingHttpHeaders } from "node:http";
import { forkProxyAPINoStore } from "./fork-remote-proxy-no-store";

const apply = (path: string, headers: OutgoingHttpHeaders = {}, prefix = ""): OutgoingHttpHeaders => {
	forkProxyAPINoStore(headers, path, prefix);
	return headers;
};

describe("forkProxyAPINoStore (fork disk seam)", () => {
	it.each([
		"/api/v1",
		"/api/v1/sessions",
		"/api/v1/sessions?project=p&limit=200",
		"/api/v1/sessions/ao-1",
		"/api/v1/sessions/ao-1/messages",
		"/api/v1/sessions/ao-1/preview",
		"/api/v1/projects#x",
		"/api/v1/sessions/ao-1/renders/chart.html",
	])("sets no-store on %s without Cache-Control", (path) => {
		expect(apply(path)["cache-control"]).toBe("no-store");
	});

	it.each([
		"/healthz",
		"/",
		"/api",
		"/api/v1x",
		"/api/v2/sessions",
		"/app/api/v1/sessions",
		"/api/v1/sessions/ao-1/preview/app/index.html",
		"/api/v1/sessions/ao-1/preview/files/docs/report.md?raw=true&source=artifact",
		"/api/v1/sessions/ao-1/agent-browser/stats",
		"/api/v1/sessions/ao-1/device/hub/socket",
	])("leaves %s alone", (path) => {
		expect(apply(path)["cache-control"]).toBeUndefined();
	});

	it("keeps an upstream Cache-Control, but fills an empty one like the daemon", () => {
		expect(apply("/api/v1/sessions", { "cache-control": "private, no-cache" })["cache-control"]).toBe("private, no-cache");
		expect(apply("/api/v1/sessions", { "cache-control": "" })["cache-control"]).toBe("no-store");
	});

	it("strips the host's path prefix and ignores paths outside it", () => {
		expect(apply("/ao/api/v1/sessions", {}, "/ao")["cache-control"]).toBe("no-store");
		expect(apply("/ao/api/v1/sessions?project=p", {}, "/ao")["cache-control"]).toBe("no-store");
		expect(apply("/ao/api/v1/sessions/ao-1/preview/files/x?raw=true", {}, "/ao")["cache-control"]).toBeUndefined();
		expect(apply("/ao/api/v1/sessions/ao-1/preview/files/x", {}, "/ao")["cache-control"]).toBeUndefined();
		expect(apply("/aox/api/v1/sessions", {}, "/ao")["cache-control"]).toBeUndefined();
		expect(apply("/api/v1/sessions", {}, "/ao")["cache-control"]).toBeUndefined();
	});

	it("does not touch other headers", () => {
		const headers = apply("/api/v1/sessions", { "content-type": "application/json", etag: '"1"' });
		expect(headers).toEqual({ "content-type": "application/json", etag: '"1"', "cache-control": "no-store" });
	});
});
