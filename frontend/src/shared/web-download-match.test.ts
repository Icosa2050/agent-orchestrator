import { describe, expect, it, vi } from "vitest";

import { claimWebDownload, parseWebDownloadMatch, WEB_DOWNLOAD_MATCH_URL, webDownloadBuild } from "./web-download-match";

describe("website download match", () => {
	it("names the build the way the download page does", () => {
		expect(webDownloadBuild("darwin", "arm64")).toEqual({ platform: "mac", arch: "arm64" });
		expect(webDownloadBuild("win32", "x64")).toEqual({ platform: "windows", arch: "x64" });
		expect(webDownloadBuild("linux", "x64")).toEqual({ platform: "linux", arch: "x64" });
		expect(webDownloadBuild("freebsd", "x64")).toBeNull();
		expect(webDownloadBuild("win32", "ia32")).toBeNull();
	});

	it("accepts only a well-formed hit", () => {
		expect(parseWebDownloadMatch({ matched: true, website_distinct_id: "019a-b_c", minutes_since_download: 3 })).toEqual({ websiteDistinctId: "019a-b_c", minutesSinceDownload: 3 });
		expect(parseWebDownloadMatch({ matched: false })).toBeNull();
		expect(parseWebDownloadMatch({ matched: true, website_distinct_id: "a b", minutes_since_download: 3 })).toBeNull();
		expect(parseWebDownloadMatch({ matched: true, website_distinct_id: "a", minutes_since_download: -1 })).toBeNull();
		expect(parseWebDownloadMatch({ matched: true, website_distinct_id: "a", minutes_since_download: 1.5 })).toBeNull();
		expect(parseWebDownloadMatch(null)).toBeNull();
	});

	// Fork: telemetry seam (FORK.md). Upstream asks orchestrator.inc whether this
	// network downloaded the app (#10627); the Icosa build never sends that request.
	it("never contacts the website and never reports a match (fork)", async () => {
		const fetchFn = vi.fn(async () => ({ ok: true, json: async () => ({ matched: true, website_distinct_id: "visitor", minutes_since_download: 0 }) }));
		await expect(claimWebDownload(fetchFn, { platform: "mac", arch: "arm64" })).resolves.toBeNull();
		await expect(claimWebDownload(fetchFn, { platform: "linux", arch: "x64" }, 10)).resolves.toBeNull();
		expect(fetchFn).not.toHaveBeenCalled();
		expect(WEB_DOWNLOAD_MATCH_URL).toContain("orchestrator.inc");
	});
});
