import type { components } from "../../api/schema";
import type { AgentAccountProvider } from "../hooks/useAgentAccounts";

// Fork (Icosa2050): the fleet Limits table and limit history read these.
export type UsageLimitWindows = components["schemas"]["UsageLimitWindowsResponse"];
export type UsageLimitLogin = components["schemas"]["UsageLimitLogin"];

export const PROVIDER_HARNESS: Record<AgentAccountProvider, string> = { codex: "codex", claude: "claude-code", agy: "agy" };

/** Consumed share of a limit window, clamped to 0-100. Providers report it as used, so it is drawn as-is. */
export function usedPercent(value: number): number {
	return Math.max(0, Math.min(100, value));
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
