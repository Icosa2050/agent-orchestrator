import type { components } from "../../api/schema";
import type { AgentAccountProvider } from "../hooks/useAgentAccounts";

// Fork (Icosa2050): the fleet Limits table and limit history read these.
export type UsageLimitWindows = components["schemas"]["UsageLimitWindowsResponse"];
export type UsageLimitLogin = components["schemas"]["UsageLimitLogin"];

export const PROVIDER_HARNESS: Record<AgentAccountProvider, string> = { codex: "codex", claude: "claude-code", agy: "agy", opencode: "opencode" };

/** Consumed share of a limit window, clamped to 0-100. Providers report it as used, so it is drawn as-is. */
export function usedPercent(value: number): number {
	return Math.max(0, Math.min(100, value));
}

/**
 * When a limit window resets, as a person reads it at a glance: the clock time
 * within the next day ("3:10 PM"), the weekday within the week ("Mon"), else
 * the date. Null once the reset has passed or when none is known.
 */
export function formatResetTime(resetsAt: string | null | undefined, now: Date, locale: string): string | null {
	if (!resetsAt) return null;
	const at = new Date(resetsAt);
	const ms = at.getTime() - now.getTime();
	if (!Number.isFinite(ms) || ms <= 0) return null;
	if (ms < 24 * 3_600_000) return new Intl.DateTimeFormat(locale, { hour: "numeric", minute: "2-digit" }).format(at);
	if (ms < 7 * 24 * 3_600_000) return new Intl.DateTimeFormat(locale, { weekday: "short" }).format(at);
	return new Intl.DateTimeFormat(locale, { month: "short", day: "numeric" }).format(at);
}

export function formatCountdown(resetsAt: string | null | undefined, now: Date): string | null {
	if (!resetsAt) return null;
	const ms = new Date(resetsAt).getTime() - now.getTime();
	if (!Number.isFinite(ms) || ms <= 0) return null;
	const minutes = Math.ceil(ms / 60_000);
	const days = Math.floor(minutes / 1440);
	const hours = Math.floor((minutes % 1440) / 60);
	if (days > 0) return `${days}d ${hours}h`;
	if (hours > 0) return `${hours}h ${minutes % 60}m`;
	return `${minutes}m`;
}

/** The bar tone for a used share of a limit window (upstream UsageLimits.tsx, which the fork's fleet view replaced). */
export function usedTone(used: number): string | null {
	return used >= 100 ? "bg-error" : used >= 75 ? "bg-warning" : null;
}
