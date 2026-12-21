// Fork (FORK.md, "No permission bypass"): upstream #11786 runs Orchestrator V2
// chats with permissions bypassed and hides their permission picker. The fork
// never bypasses, so the picker stays and the daemon keeps the user's mode.
export const FORK_ORCHESTRATOR_PERMISSIONS_FIXED: boolean = false;
