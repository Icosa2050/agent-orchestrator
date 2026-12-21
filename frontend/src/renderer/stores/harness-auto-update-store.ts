import { create } from "zustand";
import type { AgentUpdateAdvisory } from "../hooks/useHarnessUpdates";
import type { AgentId } from "../lib/agent-options";

export const harnessAutoUpdateStorageKey = "ao.harnessAutoUpdate";

/** Releases already started this launch, kept outside the notice so a remount never retries one. */
export const autoAttemptedReleases = new Set<string>();

/** Starts refused this launch, with the advisory each acted on, so a remounted notice still explains them. */
export const refusedHarnessStarts = new Map<AgentId, { error: string; advisory: AgentUpdateAdvisory }>();

function storage() {
	if (typeof window === "undefined" || !window.localStorage) return null;
	return window.localStorage;
}

// Fork (FORK.md, "Agent updates are opt-in"): upstream #11881 turns automatic
// agent updates on unless turned off. The fork starts them off; only an
// explicit "true" saved by Settings turns them on. CLI updates stay with the
// fleet updater.
function initialEnabled(): boolean {
	try {
		return storage()?.getItem(harnessAutoUpdateStorageKey) === "true";
	} catch {
		return false;
	}
}

type HarnessAutoUpdateState = {
	enabled: boolean;
	setEnabled: (enabled: boolean) => void;
};

export const useHarnessAutoUpdateStore = create<HarnessAutoUpdateState>((set) => ({
	enabled: initialEnabled(),
	setEnabled: (enabled) => {
		try {
			storage()?.setItem(harnessAutoUpdateStorageKey, enabled ? "true" : "false");
		} catch {
			// Storage can be unavailable; the choice still holds for this launch.
		}
		set({ enabled });
	},
}));
