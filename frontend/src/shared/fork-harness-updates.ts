// Fork (FORK.md, "Agent updates are opt-in"): upstream #11562 can push an agent
// update started here to every connected remote host. The fork never fans
// agent updates out; each host updates itself, CLI updates stay with the fleet
// updater.
export const FORK_HARNESS_UPDATE_FANOUT: boolean = false;
