// Fork: move disabled (FORK.md, "Move disabled"). Upstream's session and
// project move between computers (#11233) has known data-loss and double-run
// issues (PR #67 review), so the fork turns it off at every entry point
// instead of patching upstream's move code. The desktop refuses the
// remotes:startMove IPC before it calls the daemon, and offers no host or
// project move targets; the daemon and the CLI refuse too
// (backend/internal/forkmove). To turn moving back on, set FORK_MOVE_ENABLED
// to true here and forkmove.Enabled in the backend, then update the guard
// tests (fork-move-disabled.test.ts, TestForkMoveDisabled*).
export const FORK_MOVE_ENABLED: boolean = false;

export const FORK_MOVE_DISABLED_CODE = "MOVE_DISABLED_IN_FORK";

export const FORK_MOVE_DISABLED_MESSAGE =
	"Moving sessions between computers is turned off in this build until upstream fixes known data-loss issues";

/** The remotes:startMove result while moving is off: the daemon's refusal shape, without asking the daemon. */
export function forkMoveRefusal(): { ok: false; status: 403; body: { error: string; code: string; message: string } } {
	return { ok: false, status: 403, body: { error: "forbidden", code: FORK_MOVE_DISABLED_CODE, message: FORK_MOVE_DISABLED_MESSAGE } };
}
