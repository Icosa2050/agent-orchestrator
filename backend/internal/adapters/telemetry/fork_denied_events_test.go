package telemetry

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/telemetrymeta"
)

// Fork (FORK.md, "Telemetry events the fork never sends"): with analytics
// consent granted, the events upstream #10877 added never reach PostHog, while
// an ordinary consented event still does (so the test cannot pass vacuously).
func TestForkDeniedEventsNeverExported(t *testing.T) {
	var mu sync.Mutex
	var bodies []string
	sink, err := newConsentedPostHogSink(t, t.TempDir(), "phc_test", "https://posthog.test", "1.0.0", "", roundTripClient(func(req *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(req.Body)
		mu.Lock()
		bodies = append(bodies, string(raw))
		mu.Unlock()
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("{}"))}, nil
	}), nil)
	if err != nil {
		t.Fatal(err)
	}
	denied := []string{"ao.pr_feedback.delivered", "ao.pr_feedback.picked_up", telemetrymeta.SCMPollSummaryEvent, "ao.scm_providers.rate_limited",
		"ao.sessions.usage_limited", "ao.sessions.usage_limit_resolved", telemetrymeta.AgentSwitchStartedEvent, telemetrymeta.AgentSwitchSucceededEvent, telemetrymeta.AgentSwitchFailedEvent, telemetrymeta.AgentSwitchQueuedEvent}
	for _, name := range denied {
		if !forkDeniedEvent(name) {
			t.Fatalf("%s is not in the fork deny list", name)
		}
		sink.Emit(context.Background(), ports.TelemetryEvent{Name: name, Source: "daemon", OccurredAt: time.Now(), Level: ports.TelemetryLevelInfo, Payload: map[string]any{"harness": "claude-code", "feedback_kind": "ci_failed"}})
		// The send path refuses them too, in case a later sync bypasses Emit.
		sink.send(context.Background(), ports.TelemetryEvent{Name: name, Source: "daemon", OccurredAt: time.Now(), Level: ports.TelemetryLevelInfo})
	}
	sink.Emit(context.Background(), ports.TelemetryEvent{Name: "ao.app.installed", Source: "daemon", OccurredAt: time.Now(), Level: ports.TelemetryLevelInfo})
	if err := sink.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	all := strings.Join(bodies, "\n")
	for _, name := range denied {
		if strings.Contains(all, `"`+name+`"`) {
			t.Fatalf("denied event %s was exported: %s", name, all)
		}
	}
	if !strings.Contains(all, `"ao.app.installed"`) {
		t.Fatalf("the consented control event was not exported (test would pass vacuously): %q", all)
	}
}
