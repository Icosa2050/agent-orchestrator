package telemetry

import (
	"github.com/aoagents/agent-orchestrator/backend/internal/observe/failuretelemetry"
	"github.com/aoagents/agent-orchestrator/backend/internal/telemetrymeta"
)

// Fork: telemetry seam (FORK.md, "Telemetry events the fork never sends").
// Events upstream added after the fork's consent rules were settled that the
// Icosa build never exports, even when the user opted in to usage analytics:
// they measure upstream product funnels (GitHub feedback latency and SCM poll
// health, upstream #10877) rather than anything the local user asked for.
// Emit drops them before the queue and sendQueued drops them again, so no
// request leaves for them.
var forkDeniedEvents = map[string]struct{}{
	"ao.pr_feedback.delivered":        {}, // #10877
	"ao.pr_feedback.picked_up":        {}, // #10877
	telemetrymeta.SCMPollSummaryEvent: {}, // #10877, ao.scm_polls.summarized
	"ao.scm_providers.rate_limited":   {}, // #10877
	// #11378: usage-limit and agent-switch funnels; they carry which other
	// agents are ready and reset timing.
	"ao.sessions.usage_limited":             {},
	"ao.sessions.usage_limit_resolved":      {},
	telemetrymeta.AgentSwitchStartedEvent:   {},
	telemetrymeta.AgentSwitchSucceededEvent: {},
	telemetrymeta.AgentSwitchFailedEvent:    {},
	telemetrymeta.AgentSwitchQueuedEvent:    {},
}

// forkDeniedPayloadKeys are properties upstream added to events the fork still
// sends; they are dropped from every payload. #12537: the V1/V2 mode.
var forkDeniedPayloadKeys = map[string]struct{}{
	"orchestrator_mode": {},
}

// forkDeniedEvent also covers every failure-alert event (#12142,
// failuretelemetry.Keys), including ones a later sync adds there.
func forkDeniedEvent(name string) bool {
	if _, denied := forkDeniedEvents[name]; denied {
		return true
	}
	_, failure := failuretelemetry.Keys[name]
	return failure
}

func forkDeniedPayloadKey(key string) bool {
	_, denied := forkDeniedPayloadKeys[key]
	return denied
}
