package chat_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/store"
)

const rulesNote = "RULES-NOTE"

type fakeProjectInstructions struct {
	mu             sync.Mutex
	revision       string
	pending        bool
	delivered      []string
	historyChanges int
}

func (f *fakeProjectInstructions) ProjectInstructionsNotice(context.Context, domain.SessionID) (string, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.pending {
		return "", ""
	}
	return rulesNote + " " + f.revision, f.revision
}

func (f *fakeProjectInstructions) ProjectInstructionsDelivered(_ context.Context, _ domain.SessionID, revision string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.delivered = append(f.delivered, revision)
	if revision == f.revision {
		f.pending = false
	}
}

func (f *fakeProjectInstructions) ProjectInstructionsHistoryChanged(context.Context, domain.SessionID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.historyChanges++
	f.pending = true
}

func (f *fakeProjectInstructions) edit(revision string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.revision, f.pending = revision, true
}

func (f *fakeProjectInstructions) state() ([]string, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.delivered...), f.historyChanges
}

func installProjectInstructions(h *harness) *fakeProjectInstructions {
	rules := &fakeProjectInstructions{revision: "rev-1"}
	h.svc.SetProjectInstructions(rules)
	h.ctrl.SetProjectInstructions(rules)
	return rules
}

func TestProjectInstructionsRideOnTheNextProviderTurnOnly(t *testing.T) {
	h := newHarness(t)
	rules := installProjectInstructions(h)
	rules.edit("rev-1")
	completeTurn(t, h, "hello", "provider-turn-1")
	sent := h.conv.sentMessages()
	if len(sent) != 1 || !strings.Contains(continuationProviderContext(sent[0]), rulesNote+" rev-1") {
		t.Fatalf("provider input = %+v, want the rules note", sent)
	}
	snapshot := h.awaitSnapshot(t, func(s store.ConversationSnapshot) bool { return len(s.Messages) == 2 })
	if snapshot.Messages[0].Text != "hello" {
		t.Fatalf("stored message = %q, want the note kept out of the transcript", snapshot.Messages[0].Text)
	}
	if delivered, _ := rules.state(); len(delivered) != 1 || delivered[0] != "rev-1" {
		t.Fatalf("delivered = %v, want rev-1 once", delivered)
	}
	completeTurn(t, h, "again", "provider-turn-2")
	h.awaitSnapshot(t, func(store.ConversationSnapshot) bool { return len(h.conv.sentMessages()) == 2 })
	if text := continuationProviderContext(h.conv.sentMessages()[1]); strings.Contains(text, rulesNote) {
		t.Fatalf("second turn repeated the note: %q", text)
	}
}

func TestQueuedBatchCarriesOneCurrentRulesNote(t *testing.T) {
	h := newHarness(t)
	rules := installProjectInstructions(h)
	ctx := context.Background()
	active, err := h.svc.Send(ctx, testSession, ports.ChatUserMessage{
		Text: "active", ClientMessageID: "rules-active", Origin: domain.MessageOriginHuman,
	})
	if err != nil {
		t.Fatal(err)
	}
	h.conv.emit(ports.ChatEvent{Kind: ports.ChatEventTurnStarted, ProviderTurnID: active.ProviderTurnID})
	rules.edit("rev-stale")
	for _, text := range []string{"queued one", "queued two"} {
		if _, err := h.svc.Send(ctx, testSession, ports.ChatUserMessage{
			Text: text, ClientMessageID: text, Origin: domain.MessageOriginAutomation,
		}); err != nil {
			t.Fatal(err)
		}
	}
	rules.edit("rev-current")
	h.conv.emit(ports.ChatEvent{Kind: ports.ChatEventTurnCompleted,
		ProviderTurnID: active.ProviderTurnID, TurnState: domain.TurnStateCompleted})
	h.awaitSnapshot(t, func(store.ConversationSnapshot) bool { return len(h.conv.sentMessages()) == 2 })
	batch := continuationProviderContext(h.conv.sentMessages()[1])
	if strings.Count(batch, rulesNote) != 1 || !strings.Contains(batch, rulesNote+" rev-current") {
		t.Fatalf("batch input = %q, want exactly one current note", batch)
	}
	if delivered, _ := rules.state(); len(delivered) != 1 || delivered[0] != "rev-current" {
		t.Fatalf("delivered = %v, want only rev-current", delivered)
	}
}

func TestCodexOverflowPointerKeepsTheRulesNote(t *testing.T) {
	h := newHarnessInWorkspace(t, nil, keepStore, domain.HarnessCodex, t.TempDir())
	rules := installProjectInstructions(h)
	rules.edit("rev-1")
	if _, err := h.svc.Send(context.Background(), testSession, ports.ChatUserMessage{
		Text: longText("[from worker-1] build finished"), ClientMessageID: "x-1",
		Origin: domain.MessageOriginAutomation, SenderSessionID: "worker-1",
	}); err != nil {
		t.Fatal(err)
	}
	h.awaitSnapshot(t, func(store.ConversationSnapshot) bool { return len(h.conv.sentMessages()) == 1 })
	text := continuationProviderContext(h.conv.sentMessages()[0])
	if !strings.Contains(text, "for the full text of 1 update:") || !strings.Contains(text, rulesNote+" rev-1") {
		t.Fatalf("provider input = %q, want the pointer and the rules note", text)
	}
	if delivered, _ := rules.state(); len(delivered) != 1 || delivered[0] != "rev-1" {
		t.Fatalf("delivered = %v, want rev-1", delivered)
	}
}

func TestEditAndBranchActivationResendTheRules(t *testing.T) {
	h, _, driver := newEditHarness(t, true)
	rules := installProjectInstructions(h)
	ctx := context.Background()
	first := completeTurn(t, h, "ORIGINAL_TASK", "provider-turn-1")
	h.awaitSnapshot(t, func(s store.ConversationSnapshot) bool { return len(s.Messages) == 2 })
	edited, err := h.svc.EditMessage(ctx, testSession, first, ports.ChatUserMessage{Text: "EDITED_TASK"})
	if err != nil {
		t.Fatal(err)
	}
	h.conv = driver.fresh
	if text := continuationProviderContext(h.conv.sentMessages()[0]); !strings.Contains(text, "EDITED_TASK") ||
		!strings.Contains(text, rulesNote) {
		t.Fatalf("edited input = %q, want the rules note", text)
	}
	settleContinuationTestTurn(t, h, edited.Turn, "EDIT_DONE", domain.TurnStateCompleted)
	if _, err := h.svc.ActivateBranch(ctx, testSession, edited.SourceBranchID); err != nil {
		t.Fatal(err)
	}
	h.conv = driver.resumed["thread-1"]
	if _, err := h.svc.Send(ctx, testSession, ports.ChatUserMessage{Text: "ACTIVATED_TASK"}); err != nil {
		t.Fatal(err)
	}
	if text := continuationProviderContext(h.conv.sentMessages()[0]); !strings.Contains(text, rulesNote) {
		t.Fatalf("activated input = %q, want the rules note", text)
	}
	if delivered, changes := rules.state(); changes != 2 || len(delivered) != 2 {
		t.Fatalf("history changes = %d, delivered = %v, want 2 and 2", changes, delivered)
	}
}

func TestRetryOfReplayedInputEndsWithTheCurrentRules(t *testing.T) {
	h := newHarness(t)
	rules := installProjectInstructions(h)
	ctx := context.Background()
	rules.edit("rev-old")
	failed, err := h.svc.Send(ctx, testSession, ports.ChatUserMessage{Text: "first", Origin: domain.MessageOriginHuman})
	if err != nil {
		t.Fatal(err)
	}
	h.conv.emit(ports.ChatEvent{Kind: ports.ChatEventTurnCompleted,
		ProviderTurnID: failed.ProviderTurnID, TurnState: domain.TurnStateFailed, Err: errors.New("provider failed")})
	failedTurnSnapshot(t, h, failed.ID)
	rules.edit("rev-new")
	second := completeTurn(t, h, "second", "provider-turn-2")
	h.awaitSnapshot(t, func(s store.ConversationSnapshot) bool {
		turn, ok := turnByID(s, second)
		return ok && turn.State == domain.TurnStateCompleted
	})
	if _, err := h.svc.RetryTurn(ctx, testSession, failed.ID); err != nil {
		t.Fatal(err)
	}
	h.awaitSnapshot(t, func(store.ConversationSnapshot) bool { return len(h.conv.sentMessages()) == 3 })
	text := continuationProviderContext(h.conv.sentMessages()[2])
	if !strings.Contains(text, rulesNote+" rev-old") || strings.LastIndex(text, rulesNote) != strings.LastIndex(text, rulesNote+" rev-new") {
		t.Fatalf("retried input = %q, want the replayed note followed by the current one", text)
	}
	snapshot := h.awaitSnapshot(t, func(s store.ConversationSnapshot) bool { return len(s.Turns) == 3 })
	retryRows := 0
	for _, msg := range snapshot.Messages {
		if strings.Contains(msg.Text, rulesNote) {
			t.Fatalf("stored message %q exposes the rules note", msg.Text)
		}
		if msg.Role == domain.MessageRoleUser && msg.Text == "first" {
			retryRows++
		}
	}
	if retryRows != 2 {
		t.Fatalf("user rows with the original text = %d, want the failed one and its retry", retryRows)
	}
	if delivered, changes := rules.state(); changes != 1 || delivered[len(delivered)-1] != "rev-new" {
		t.Fatalf("history changes = %d, delivered = %v", changes, delivered)
	}
}

func TestFreshSessionResendsTheCurrentRules(t *testing.T) {
	h, _, driver := newEditHarness(t, false)
	rules := installProjectInstructions(h)
	ctx := context.Background()
	rules.edit("rev-1")
	completeTurn(t, h, "before reset", "provider-turn-1")
	h.awaitSnapshot(t, func(s store.ConversationSnapshot) bool {
		return len(s.Turns) == 1 && s.Turns[0].State == domain.TurnStateCompleted
	})
	request := domain.ProviderSwitchRequest{TargetHarness: domain.HarnessCodex, ResetContext: true, IdempotencyKey: "fresh:rules"}
	if _, err := h.svc.SwitchProviderAndSend(ctx, testSession, request, ports.ChatUserMessage{
		Text: "after reset", ClientMessageID: "fresh-rules", Origin: domain.MessageOriginHuman,
	}); err != nil {
		t.Fatal(err)
	}
	awaitSentTexts(driver.fresh, 1)
	if text := continuationProviderContext(driver.fresh.sentMessages()[0]); !strings.Contains(text, rulesNote+" rev-1") {
		t.Fatalf("first input after reset = %q, want the current rules", text)
	}
	if delivered, changes := rules.state(); changes != 1 || len(delivered) != 2 {
		t.Fatalf("history changes = %d, delivered = %v", changes, delivered)
	}
}
