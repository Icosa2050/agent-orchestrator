package cli

import "errors"

// Fork: update seam (FORK.md, "ao update refuses"). Upstream's `ao update`
// downloads OrchestratorInc's installer (or setup-self-hosted.sh --upgrade on a
// self-hosted host) and runs it, which would replace a fork host's release with
// upstream's and drop the fork's local-only protections. Fork hosts update
// through Icosa releases (the fleet updater); the command refuses before it
// reads a version, starts a process or makes a request.
func forkRefuseUpdate() error {
	return exitError{code: exitRefused, err: errors.New(
		"ao update is unavailable in this Icosa build: it would install OrchestratorInc's release over this host. " +
			"Update with an Icosa release instead (the fleet updater, or install the newer Icosa build)")}
}
