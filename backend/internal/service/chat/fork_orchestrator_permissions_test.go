package chat_test

import (
	"context"
	"errors"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	chatsvc "github.com/aoagents/agent-orchestrator/backend/internal/service/chat"
)

// Fork (FORK.md, "No permission bypass"): under Orchestrator V2 an
// orchestrator chat keeps the user's saved mode on resume, is not saved as
// bypass, and its approval mode can still be changed.
func TestForkOrchestratorKeepsTheUsersPermissions(t *testing.T) {
	t.Cleanup(chatsvc.SetForkOrchestratorBypassForTest(false))
	ctx := context.Background()
	svc, id, resumed, _ := resumeWithSavedAuto(t, domain.KindOrchestrator, true)
	if resumed.Permissions == ports.PermissionModeBypassPermissions {
		t.Fatal("a V2 orchestrator resumed with permissions bypassed; the fork keeps the user's mode")
	}
	controller, err := svc.Controller(id)
	if err != nil {
		t.Fatal(err)
	}
	if got := controller.Settings().ApprovalMode; got == domain.PermissionModeBypassPermissions {
		t.Fatalf("saved approval mode = %q; the fork never fixes bypass", got)
	}
	settings := controller.Settings()
	settings.ApprovalMode = domain.PermissionModeAcceptEdits
	if _, err := svc.SetTurnSettings(ctx, id, settings); errors.Is(err, chatsvc.ErrOrchestratorPermissionsFixed) {
		t.Fatal("changing a V2 orchestrator's approval mode is refused; the fork keeps the picker")
	}
}
