package sessionmanager

import (
	"strings"
	"testing"
)

// Fork (FORK.md, sync 2026-12-07 pass 2, G7): the first-run onboarding agent
// describes the local build: no hosted links, no Cloud, no paid plan, no
// Sign in highlight, and analytics off by default.
func TestForkOnboardingPromptIsLocal(t *testing.T) {
	if _, missing := forkLocalOnboardingGuide(onboardingGuide); len(missing) > 0 {
		t.Fatalf("upstream onboarding guide changed; review these fork rules: %q", missing)
	}
	got := onboardingSystemPrompt()
	for _, banned := range []string{"orchestrator.inc", "Orchestrator Cloud", "cloud-sign-in", "#pricing", "paid Orchestrator plan", "can be turned off", "needs an Orchestrator account", "Sign in"} {
		if strings.Contains(got, banned) {
			t.Fatalf("onboarding prompt contains %q:\n%s", banned, got)
		}
	}
	for _, want := range []string{"## Orchestrator Onboarding Chat", "ao project add --path", "ao app highlight add-project", "Pairing needs no account", "sends no usage analytics unless"} {
		if !strings.Contains(got, want) {
			t.Fatalf("onboarding prompt missing %q:\n%s", want, got)
		}
	}
}
