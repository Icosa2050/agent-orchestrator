package chat

// Upstream's V2 permission tests run with upstream's bypass rule;
// TestForkOrchestratorKeepsTheUsersPermissions turns it off again.
func init() { forkOrchestratorBypass.Store(true) }

// SetForkOrchestratorBypassForTest switches upstream's V2 bypass rule and
// returns the restore.
func SetForkOrchestratorBypassForTest(on bool) func() {
	prev := forkOrchestratorBypass.Swap(on)
	return func() { forkOrchestratorBypass.Store(prev) }
}
