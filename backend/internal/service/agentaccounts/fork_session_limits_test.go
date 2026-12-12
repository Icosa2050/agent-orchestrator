package agentaccounts

import (
	"context"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

type tokenLoginClaude struct {
	*fakeClaude
	identity domain.AgentAccountIdentityCheck
	own      []domain.AgentAccountLimitWindow
}

func (p *tokenLoginClaude) Identity(context.Context, string) (domain.AgentAccountIdentityCheck, error) {
	return p.identity, nil
}

func (p *tokenLoginClaude) Limits(context.Context, string) (domain.AgentAccountLimits, error) {
	return domain.AgentAccountLimits{Windows: p.own, FetchedAt: time.Unix(9, 0)}, nil
}

func (p *tokenLoginClaude) DeviceSessionLimits(context.Context, time.Time) (domain.AgentAccountLimits, bool) {
	return domain.AgentAccountLimits{Windows: []domain.AgentAccountLimitWindow{{ID: "seven_day", Label: "Weekly", UsedPercent: 58}}, FetchedAt: time.Unix(5, 0)}, true
}

// Only the computer's own login that names no email and reports no windows
// shows its sessions' reading, and account moves never see it.
func TestSessionLimitsFillOnlyTheTokenLogin(t *testing.T) {
	for name, tc := range map[string]struct {
		identity domain.AgentAccountIdentityCheck
		own      []domain.AgentAccountLimitWindow
		want     float64
	}{
		"token login": {domain.AgentAccountIdentityCheck{SignedIn: true, LoggedIn: true}, nil, 58},
		"email login": {domain.AgentAccountIdentityCheck{SignedIn: true, LoggedIn: true, Email: "a@example.com"}, nil, -1},
		"own reading": {domain.AgentAccountIdentityCheck{SignedIn: true, LoggedIn: true}, []domain.AgentAccountLimitWindow{{ID: "seven_day", UsedPercent: 7}}, 7},
		"signed out":  {domain.AgentAccountIdentityCheck{}, nil, -1},
	} {
		t.Run(name, func(t *testing.T) {
			provider := &tokenLoginClaude{fakeClaude: &fakeClaude{}, identity: tc.identity, own: tc.own}
			store := &memStore{defaults: map[domain.AgentAccountProvider]string{}, bindings: map[domain.SessionID]string{}}
			svc := New(store, []ports.AgentAccountProviderCLI{provider}, t.TempDir(), nil, nil)
			views, err := svc.List(context.Background(), true)
			if err != nil || len(views) != 1 {
				t.Fatalf("views = %+v, %v", views, err)
			}
			got := -1.0
			if l := views[0].Limits; l != nil && len(l.Windows) > 0 {
				got = l.Windows[0].UsedPercent
			}
			if got != tc.want {
				t.Fatalf("used = %v, want %v", got, tc.want)
			}
			if r := svc.cachedReading("device-claude"); r != nil && r.limits != nil && len(r.limits.Windows) != len(tc.own) {
				t.Fatalf("the account's own reading changed: %+v", r.limits)
			}
		})
	}
}
