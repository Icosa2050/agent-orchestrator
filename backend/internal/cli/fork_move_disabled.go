package cli

import (
	"errors"

	"github.com/aoagents/agent-orchestrator/backend/internal/forkmove"
)

// Fork: move disabled (FORK.md, "Move disabled"). `ao session move` and
// `ao project move` refuse before they resolve a host or send a request while
// forkmove.Enabled is false; --status and --cancel still work, as the daemon
// keeps its move state and cancel routes open.
func forkRefuseMove() error {
	if forkmove.Allowed() {
		return nil
	}
	return exitError{code: exitRefused, err: errors.New("move refused: " + forkmove.Message + " (" + forkmove.Code + ")")}
}
