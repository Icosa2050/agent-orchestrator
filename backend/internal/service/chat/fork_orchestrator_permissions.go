package chat

import "sync/atomic"

// forkOrchestratorBypass is upstream #11786's V2 rule that an orchestrator chat
// always runs with permissions bypassed. The fork never bypasses (standing
// owner decision, FORK.md "No permission bypass"): orchestrator chats keep the
// user's mode and its picker. Only tests turn it on, to run upstream's tests.
var forkOrchestratorBypass atomic.Bool
