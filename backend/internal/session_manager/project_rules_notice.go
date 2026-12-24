package sessionmanager

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

type projectRulesStore interface {
	SessionProjectRulesHash(ctx context.Context, id domain.SessionID) (string, bool, error)
	RecordSessionProjectRulesHash(ctx context.Context, id domain.SessionID, hash string, onlyIfAbsent bool) error
}

const (
	projectRulesChangedNotice = "Orchestrator project instructions changed since this session started. Follow these current project instructions; they replace the project-specific rules in your system prompt:"
	projectRulesRemovedNotice = "Orchestrator project instructions were removed since this session started. Ignore the project-specific rules in your system prompt."
)

// sessionProjectRules returns the project instructions a session of kind gets;
// ok is false for kinds that get none.
func sessionProjectRules(kind domain.SessionKind, project domain.ProjectRecord) (string, bool, error) {
	var cfg projectRulesConfig
	switch kind {
	case domain.KindOrchestrator:
		cfg = projectRulesConfig{ProjectPath: project.Path, Rules: project.Config.OrchestratorRules, RulesFile: project.Config.OrchestratorRulesFile, RulesFileField: "orchestratorRulesFile"}
	case domain.KindWorker:
		cfg = projectRulesConfig{ProjectPath: project.Path, Rules: project.Config.AgentRules, RulesFile: project.Config.AgentRulesFile, RulesFileField: "agentRulesFile"}
	default:
		return "", false, nil
	}
	rules, err := buildProjectRules(cfg)
	if err != nil {
		return "", false, err
	}
	return rules, true, nil
}

func projectRulesHash(rules string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(rules)))
	return hex.EncodeToString(sum[:])
}

// recordStartingProjectRules remembers the rules a session's system prompt was
// first built with. Later builds keep that record, since a resumed agent may
// keep its first system prompt.
func (m *Manager) recordStartingProjectRules(ctx context.Context, id domain.SessionID, rules string) {
	store, ok := m.store.(projectRulesStore)
	if !ok || id == "" {
		return
	}
	if err := store.RecordSessionProjectRulesHash(ctx, id, projectRulesHash(rules), true); err != nil {
		m.logger.Warn("record session project rules failed", "sessionID", id, "error", err)
	}
}

// ProjectInstructionsNotice returns a note telling rec's agent that its
// project instructions changed since it was last given them, and the current
// text. accepted records the current rules once the note reached the agent.
func (m *Manager) ProjectInstructionsNotice(ctx context.Context, rec domain.SessionRecord) (string, func()) {
	noop := func() {}
	store, ok := m.store.(projectRulesStore)
	if !ok || rec.ProjectID == "" {
		return "", noop
	}
	project, err := m.loadProject(ctx, rec.ProjectID)
	if err != nil {
		m.logger.Warn("project instructions notice: load project failed", "sessionID", rec.ID, "error", err)
		return "", noop
	}
	rules, applies, err := sessionProjectRules(rec.Kind, project)
	if err != nil {
		m.logger.Warn("project instructions notice: read rules failed", "sessionID", rec.ID, "error", err)
		return "", noop
	}
	if !applies {
		return "", noop
	}
	current := projectRulesHash(rules)
	told, recorded, err := store.SessionProjectRulesHash(ctx, rec.ID)
	if err != nil {
		m.logger.Warn("project instructions notice: read record failed", "sessionID", rec.ID, "error", err)
		return "", noop
	}
	if told == current {
		return "", noop
	}
	record := func() {
		if err := store.RecordSessionProjectRulesHash(context.WithoutCancel(ctx), rec.ID, current, false); err != nil {
			m.logger.Warn("record session project rules failed", "sessionID", rec.ID, "error", err)
		}
	}
	if !recorded {
		record()
		return "", noop
	}
	return projectRulesNoticeText(rules), record
}

func projectRulesNoticeText(rules string) string {
	rules = strings.TrimSpace(rules)
	if rules == "" {
		return projectRulesRemovedNotice
	}
	return projectRulesChangedNotice + "\n\n" + rules
}
