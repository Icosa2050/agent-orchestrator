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
	projectRulesCurrentNotice = "Current Orchestrator project instructions. Follow these; they replace any project-specific rules in your system prompt:"
	projectRulesRemovedNotice = "Orchestrator project instructions were removed since this session started. Ignore the project-specific rules in your system prompt."
	// projectRulesUnknown marks a session whose agent may lack the rules it was last given.
	projectRulesUnknown = ""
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

func projectRulesRevision(rules string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(rules)))
	return hex.EncodeToString(sum[:])
}

func (m *Manager) currentProjectRules(ctx context.Context, kind domain.SessionKind, projectID domain.ProjectID) (string, bool, error) {
	if projectID == "" {
		return "", false, nil
	}
	project, err := m.loadProject(ctx, projectID)
	if err != nil {
		return "", false, err
	}
	return sessionProjectRules(kind, project)
}

// recordStartingProjectRules remembers the rules a newly created session's
// system prompt is built with. Resumes never record: a resumed agent may keep
// an older system prompt.
func (m *Manager) recordStartingProjectRules(ctx context.Context, kind domain.SessionKind, projectID domain.ProjectID, id domain.SessionID) {
	store, ok := m.store.(projectRulesStore)
	if !ok || id == "" {
		return
	}
	rules, applies, err := m.currentProjectRules(ctx, kind, projectID)
	if err != nil || !applies {
		return
	}
	if err := store.RecordSessionProjectRulesHash(ctx, id, projectRulesRevision(rules), true); err != nil {
		m.logger.Warn("record session project rules failed", "sessionID", id, "error", err)
	}
}

// ProjectInstructionsNotice returns a note with session id's current project
// instructions and their revision when its agent has not been given them yet.
// The revision is recorded only once the provider accepts the note.
func (m *Manager) ProjectInstructionsNotice(ctx context.Context, id domain.SessionID) (string, string) {
	store, ok := m.store.(projectRulesStore)
	if !ok {
		return "", ""
	}
	rec, err := m.getRecord(ctx, id)
	if err != nil {
		return "", ""
	}
	rules, applies, err := m.currentProjectRules(ctx, rec.Kind, rec.ProjectID)
	if err != nil {
		m.logger.Warn("project instructions notice: read rules failed", "sessionID", id, "error", err)
		return "", ""
	}
	if !applies {
		return "", ""
	}
	current := projectRulesRevision(rules)
	told, recorded, err := store.SessionProjectRulesHash(ctx, id)
	if err != nil {
		m.logger.Warn("project instructions notice: read record failed", "sessionID", id, "error", err)
		return "", ""
	}
	known := recorded && told != projectRulesUnknown
	rules = strings.TrimSpace(rules)
	switch {
	case known && told == current:
		return "", ""
	case !known && rules == "" && recorded:
		return projectRulesRemovedNotice, current
	case !known && rules == "":
		m.ProjectInstructionsDelivered(ctx, id, current)
		return "", ""
	case !known:
		return projectRulesCurrentNotice + "\n\n" + rules, current
	case rules == "":
		return projectRulesRemovedNotice, current
	default:
		return projectRulesChangedNotice + "\n\n" + rules, current
	}
}

// ProjectInstructionsDelivered records revision as the project instructions
// session id's agent was last given.
func (m *Manager) ProjectInstructionsDelivered(ctx context.Context, id domain.SessionID, revision string) {
	store, ok := m.store.(projectRulesStore)
	if !ok || revision == "" {
		return
	}
	if err := store.RecordSessionProjectRulesHash(ctx, id, revision, false); err != nil {
		m.logger.Warn("record session project rules failed", "sessionID", id, "error", err)
	}
}

// ProjectInstructionsHistoryChanged marks session id's delivered rules as
// unknown after an edit, branch switch or rollback replaced its history.
func (m *Manager) ProjectInstructionsHistoryChanged(ctx context.Context, id domain.SessionID) {
	store, ok := m.store.(projectRulesStore)
	if !ok {
		return
	}
	if _, recorded, err := store.SessionProjectRulesHash(ctx, id); err != nil || !recorded {
		return
	}
	if err := store.RecordSessionProjectRulesHash(ctx, id, projectRulesUnknown, false); err != nil {
		m.logger.Warn("record session project rules failed", "sessionID", id, "error", err)
	}
}
