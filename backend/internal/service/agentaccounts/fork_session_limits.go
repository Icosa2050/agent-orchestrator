package agentaccounts

import (
	"context"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// sessionLimiter is a provider whose own login may learn its limits only from
// the replies its sessions get (Claude's CLAUDE_CODE_OAUTH_TOKEN login).
type sessionLimiter interface {
	DeviceSessionLimits(ctx context.Context, now time.Time) (domain.AgentAccountLimits, bool)
}

// withSessionLimits fills in the computer's own token login, which reports no
// identity and no limits, with what its sessions last reported. Only the
// listed view changes: the reading, its history and account moves do not.
func (s *Service) withSessionLimits(ctx context.Context, view AccountView) AccountView {
	if !view.Account.Device() || !view.SignedIn || view.Account.Email != "" || (view.Limits != nil && len(view.Limits.Windows) > 0) {
		return view
	}
	provider, ok := s.providers[view.Account.Provider].(sessionLimiter)
	if !ok {
		return view
	}
	if found, ok := provider.DeviceSessionLimits(ctx, s.now()); ok {
		limits := domain.AgentAccountLimits{}
		if view.Limits != nil {
			limits = *view.Limits
		}
		limits.Windows, limits.FetchedAt = found.Windows, found.FetchedAt
		view.Limits = &limits
	}
	return view
}
