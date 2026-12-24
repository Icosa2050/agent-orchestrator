package sessionmanager

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

type projectRulesStore interface {
	SessionProjectRulesHash(ctx context.Context, id domain.SessionID) (string, bool, error)
	RecordSessionProjectRulesHash(ctx context.Context, id domain.SessionID, hash string, onlyIfAbsent bool) error
}

const (
	projectRulesChangedNotice = "Orchestrator project instructions changed since this session started (revision %s). Follow these current project instructions; they replace the project-specific rules in your system prompt:"
	projectRulesCurrentNotice = "Current Orchestrator project instructions (revision %s). Follow these; they replace any project-specific rules in your system prompt:"
	projectRulesRemovedNotice = "Orchestrator project instructions were removed since this session started (revision %s). Ignore the project-specific rules in your system prompt."
)

// projectRulesUnknown marks a session whose agent may lack the rules it was last given.
const projectRulesUnknown = ""

var projectRulesRevisionPattern = regexp.MustCompile(`Orchestrator project instructions[^\n]*\(revision ([0-9a-f]{16})\)`)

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
	return hex.EncodeToString(sum[:])[:16]
}

// recordStartingProjectRules remembers the rules a session's system prompt was
// first built with. Later builds keep that record, since a resumed agent may
// keep its first system prompt.
func (m *Manager) recordStartingProjectRules(ctx context.Context, id domain.SessionID, rules string) {
	store, ok := m.store.(projectRulesStore)
	if !ok || id == "" {
		return
	}
	if err := store.RecordSessionProjectRulesHash(ctx, id, projectRulesRevision(rules), true); err != nil {
		m.logger.Warn("record session project rules failed", "sessionID", id, "error", err)
	}
}

// ProjectInstructionsNotice returns a note with rec's current project
// instructions when its agent has not been given them yet, or "" when it has.
func (m *Manager) ProjectInstructionsNotice(ctx context.Context, rec domain.SessionRecord) string {
	store, ok := m.store.(projectRulesStore)
	if !ok || rec.ProjectID == "" {
		return ""
	}
	project, err := m.loadProject(ctx, rec.ProjectID)
	if err != nil {
		m.logger.Warn("project instructions notice: load project failed", "sessionID", rec.ID, "error", err)
		return ""
	}
	rules, applies, err := sessionProjectRules(rec.Kind, project)
	if err != nil {
		m.logger.Warn("project instructions notice: read rules failed", "sessionID", rec.ID, "error", err)
		return ""
	}
	if !applies {
		return ""
	}
	current := projectRulesRevision(rules)
	told, recorded, err := store.SessionProjectRulesHash(ctx, rec.ID)
	if err != nil {
		m.logger.Warn("project instructions notice: read record failed", "sessionID", rec.ID, "error", err)
		return ""
	}
	rules = strings.TrimSpace(rules)
	known := recorded && told != projectRulesUnknown
	switch {
	case known && told == current:
		return ""
	case !known && rules == "":
		if err := store.RecordSessionProjectRulesHash(ctx, rec.ID, current, false); err != nil {
			m.logger.Warn("record session project rules failed", "sessionID", rec.ID, "error", err)
		}
		return ""
	case !known:
		return fmt.Sprintf(projectRulesCurrentNotice, current) + "\n\n" + rules
	case rules == "":
		return fmt.Sprintf(projectRulesRemovedNotice, current)
	default:
		return fmt.Sprintf(projectRulesChangedNotice, current) + "\n\n" + rules
	}
}

// ProjectInstructionsDelivered records the newest project-instructions
// revision in text, input the provider accepted for session id.
func (m *Manager) ProjectInstructionsDelivered(ctx context.Context, id domain.SessionID, text string) {
	store, ok := m.store.(projectRulesStore)
	if !ok {
		return
	}
	matches := projectRulesRevisionPattern.FindAllStringSubmatch(text, -1)
	if len(matches) == 0 {
		return
	}
	revision := matches[len(matches)-1][1]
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
