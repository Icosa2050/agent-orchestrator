import { describe, expect, it } from "vitest";
import { formatCountdown, formatResetTime, usedPercent } from "./usage-limits";

describe("usedPercent", () => {
	it("is how much of the window is consumed, clamped to 0-100", () => {
		expect(usedPercent(18)).toBe(18);
		expect(usedPercent(130)).toBe(100);
		expect(usedPercent(-5)).toBe(0);
	});
});

describe("formatCountdown", () => {
	const now = new Date("2026-10-25T10:00:00Z");
	it("uses the two largest units", () => {
		expect(formatCountdown("2026-10-25T13:45:00Z", now)).toBe("3h 45m");
		expect(formatCountdown("2026-10-31T10:00:00Z", now)).toBe("6d 0h");
		expect(formatCountdown("2026-10-25T10:11:30Z", now)).toBe("12m");
	});
	it("returns nothing for a passed or missing reset", () => {
		expect(formatCountdown("2026-10-25T09:00:00Z", now)).toBeNull();
		expect(formatCountdown(null, now)).toBeNull();
	});
});
