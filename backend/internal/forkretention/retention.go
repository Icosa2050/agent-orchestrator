// Package forkretention is the fork-only (Icosa2050, FORK.md "Provider event
// retention") daily job that deletes the raw provider-event archive
// (conversation_provider_events) of sessions terminated more than
// provider_event_retention_days ago, and returns the freed pages to the file
// system with incremental vacuum.
//
// It never touches sessions, conversations, turns, activities, worktrees,
// artifacts or session_retention_days, and it keeps every turn.completed row
// (authentication reconciliation evidence).
package forkretention

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/store"
)

const (
	// SettingsFile holds the setting, under the daemon data dir.
	SettingsFile = "fork-retention.json"
	// DefaultDays is the fork default for provider_event_retention_days.
	DefaultDays = 7
	// MaxDays bounds the setting to ten years, like session_retention_days.
	MaxDays = 3650

	defaultTick        = 24 * time.Hour
	defaultBatch       = 500
	defaultPause       = 100 * time.Millisecond
	defaultIdleRetry   = time.Minute
	defaultVacuumPages = int64(1024) // 4 MiB per step at the default page size

	// The daemon is idle when no provider event arrived for eventQuiet and no
	// live session marked active had activity for sessionQuiet. The second
	// window keeps a session stuck in "active" from blocking the job forever.
	eventQuiet   = 2 * time.Minute
	sessionQuiet = 30 * time.Minute
)

// Settings is the JSON in SettingsFile. A missing file or key means
// DefaultDays; 0 keeps every event.
type Settings struct {
	ProviderEventRetentionDays *int `json:"provider_event_retention_days"`
}

// ReadDays returns the configured retention in days. A file that cannot be
// read or parsed, or a value out of range, is an error: the run is skipped
// and nothing is deleted.
func ReadDays(dataDir string) (int, error) {
	raw, err := os.ReadFile(filepath.Join(dataDir, SettingsFile))
	if errors.Is(err, fs.ErrNotExist) {
		return DefaultDays, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read %s: %w", SettingsFile, err)
	}
	var s Settings
	if err := json.Unmarshal(raw, &s); err != nil {
		return 0, fmt.Errorf("parse %s: %w", SettingsFile, err)
	}
	if s.ProviderEventRetentionDays == nil {
		return DefaultDays, nil
	}
	days := *s.ProviderEventRetentionDays
	if days < 0 || days > MaxDays {
		return 0, fmt.Errorf("%s: provider_event_retention_days must be between 0 and %d, got %d", SettingsFile, MaxDays, days)
	}
	return days, nil
}

// Store is the part of the SQLite store the job uses.
type Store interface {
	ListForkEndedSessions(ctx context.Context) ([]store.ForkEndedSession, error)
	PurgeForkProviderEvents(ctx context.Context, session domain.SessionID, ended []domain.SessionID, limit int) (int64, error)
	ForkLastActivity(ctx context.Context) (store.ForkActivity, error)
	ForkPageStats(ctx context.Context) (pageSize, pageCount, freePages int64, err error)
	ForkAutoVacuumMode(ctx context.Context) (int, error)
	ForkIncrementalVacuum(ctx context.Context, pages int64) error
}

// Config wires the job. Zero values are the production defaults.
type Config struct {
	DataDir string
	Store   Store
	Logger  *slog.Logger
	Now     func() time.Time
	// FirstDelay is the wait before the first run (default 15-30 min, so boot
	// restore and reconciliation settle first); Tick the wait between runs.
	FirstDelay func() time.Duration
	Tick       time.Duration
	// Batch is the rows deleted per write transaction; Pause the minimum wait
	// between batches and vacuum steps (at least as long as the step took).
	Batch int
	Pause time.Duration
	// IdleRetry is how often a busy daemon is checked again.
	IdleRetry time.Duration
	// VacuumPages is the pages returned per incremental_vacuum step.
	VacuumPages int64
	// FreeDisk reports the bytes available to the user at path.
	FreeDisk func(path string) (uint64, error)
	// sleep is a test hook; nil sleeps on a timer.
	sleep func(context.Context, time.Duration) error
}

// Result describes one run.
type Result struct {
	Days           int
	Sessions       int
	Rows           int64
	FreedBytes     int64
	ReclaimedBytes int64
	DBBytes        int64
	Vacuum         string
	Duration       time.Duration
}

// Service runs the job.
type Service struct{ cfg Config }

// New fills the defaults.
func New(cfg Config) *Service {
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.FirstDelay == nil {
		cfg.FirstDelay = func() time.Duration { return 15*time.Minute + rand.N(15*time.Minute) } //nolint:gosec // Scheduling jitter, not security.
	}
	if cfg.Tick <= 0 {
		cfg.Tick = defaultTick
	}
	if cfg.Batch <= 0 {
		cfg.Batch = defaultBatch
	}
	if cfg.Pause <= 0 {
		cfg.Pause = defaultPause
	}
	if cfg.IdleRetry <= 0 {
		cfg.IdleRetry = defaultIdleRetry
	}
	if cfg.VacuumPages <= 0 {
		cfg.VacuumPages = defaultVacuumPages
	}
	if cfg.FreeDisk == nil {
		cfg.FreeDisk = freeDiskBytes
	}
	if cfg.sleep == nil {
		cfg.sleep = sleepCtx
	}
	return &Service{cfg: cfg}
}

// Run runs the job after FirstDelay and then every Tick until ctx ends.
func (s *Service) Run(ctx context.Context) {
	wait := s.cfg.FirstDelay()
	for {
		if s.cfg.sleep(ctx, wait) != nil {
			return
		}
		if _, err := s.RunOnce(ctx); err != nil && ctx.Err() == nil {
			s.cfg.Logger.Warn("provider event retention failed", "err", err)
		}
		wait = s.cfg.Tick
	}
}

// RunOnce deletes the expired provider events, then reclaims the freed pages.
// It logs one INFO line when it finishes, and nothing when the setting is
// unreadable (a WARN) or ctx ends.
func (s *Service) RunOnce(ctx context.Context) (Result, error) {
	start := time.Now()
	days, err := ReadDays(s.cfg.DataDir)
	if err != nil {
		return Result{}, err
	}
	res := Result{Days: days, Vacuum: "none"}
	if days > 0 {
		if err := s.purge(ctx, days, &res); err != nil {
			return res, err
		}
	}
	if err := s.vacuum(ctx, &res); err != nil {
		return res, err
	}
	res.Duration = time.Since(start)
	s.cfg.Logger.Info("provider event retention",
		"retention_days", res.Days, "sessions", res.Sessions, "rows_deleted", res.Rows,
		"freed_bytes", res.FreedBytes, "reclaimed_bytes", res.ReclaimedBytes, "db_bytes", res.DBBytes,
		"vacuum", res.Vacuum, "duration", res.Duration.Round(time.Millisecond))
	return res, nil
}

func (s *Service) purge(ctx context.Context, days int, res *Result) error {
	cutoff := s.cfg.Now().UTC().AddDate(0, 0, -days)
	ended, err := s.endedBefore(ctx, cutoff)
	if err != nil || len(ended) == 0 {
		return err
	}
	pageSize, _, free0, err := s.cfg.Store.ForkPageStats(ctx)
	if err != nil {
		return err
	}
	for _, id := range ended {
		deleted := int64(0)
		for {
			if err := s.waitIdle(ctx); err != nil {
				return err
			}
			// Listed again before every batch: a session restored (or
			// restored and ended again) since the last batch leaves the set,
			// and the purge statement re-checks termination atomically.
			current, err := s.endedBefore(ctx, cutoff)
			if err != nil {
				return err
			}
			if !slices.Contains(current, id) {
				break
			}
			stepStart := time.Now()
			n, err := s.cfg.Store.PurgeForkProviderEvents(ctx, id, current, s.cfg.Batch)
			if err != nil {
				return err
			}
			deleted += n
			if n > 0 {
				if err := s.pause(ctx, time.Since(stepStart)); err != nil {
					return err
				}
			}
			if n < int64(s.cfg.Batch) {
				break
			}
		}
		if deleted > 0 {
			res.Sessions++
			res.Rows += deleted
		}
	}
	if _, _, free1, err := s.cfg.Store.ForkPageStats(ctx); err == nil && free1 > free0 {
		res.FreedBytes = (free1 - free0) * pageSize
	}
	return nil
}

// endedBefore lists the sessions that ended at or before cutoff.
func (s *Service) endedBefore(ctx context.Context, cutoff time.Time) ([]domain.SessionID, error) {
	sessions, err := s.cfg.Store.ListForkEndedSessions(ctx)
	if err != nil {
		return nil, err
	}
	var ended []domain.SessionID
	for _, sess := range sessions {
		if !sess.EndedAt.After(cutoff) {
			ended = append(ended, sess.ID)
		}
	}
	return ended, nil
}

// vacuum returns free pages to the file system in VacuumPages steps, only
// while the daemon is idle and only when the free disk space is at least the
// database size (the WAL holds every moved page until the next checkpoint).
func (s *Service) vacuum(ctx context.Context, res *Result) error {
	pageSize, pageCount, free, err := s.cfg.Store.ForkPageStats(ctx)
	if err != nil {
		return err
	}
	res.DBBytes = pageCount * pageSize
	if free < s.cfg.VacuumPages {
		return nil
	}
	mode, err := s.cfg.Store.ForkAutoVacuumMode(ctx)
	if err != nil {
		return err
	}
	if mode != 2 {
		res.Vacuum = "skipped: auto_vacuum is not incremental"
		return nil
	}
	if skip := s.diskTooFull(res.DBBytes); skip != "" {
		res.Vacuum = skip
		return nil
	}
	startCount := pageCount
	res.Vacuum = "incremental"
	for free >= s.cfg.VacuumPages {
		if err := s.waitIdle(ctx); err != nil {
			return err
		}
		if skip := s.diskTooFull(pageCount * pageSize); skip != "" {
			res.Vacuum = "stopped: " + strings.TrimPrefix(skip, "skipped: ")
			break
		}
		stepStart := time.Now()
		if err := s.cfg.Store.ForkIncrementalVacuum(ctx, s.cfg.VacuumPages); err != nil {
			return err
		}
		_, count, remaining, err := s.cfg.Store.ForkPageStats(ctx)
		if err != nil {
			return err
		}
		pageCount = count
		if remaining >= free {
			break // no progress; leave the rest on the freelist
		}
		free = remaining
		if err := s.pause(ctx, time.Since(stepStart)); err != nil {
			return err
		}
	}
	if startCount > pageCount {
		res.ReclaimedBytes = (startCount - pageCount) * pageSize
	}
	res.DBBytes = pageCount * pageSize
	return nil
}

// diskTooFull says why the vacuum must not run now, or "" when free disk is at
// least the database size. It is checked before every step: the WAL holds the
// moved pages until the next checkpoint.
func (s *Service) diskTooFull(dbBytes int64) string {
	avail, err := s.cfg.FreeDisk(s.cfg.DataDir)
	if err != nil {
		return "skipped: free disk unknown"
	}
	if avail < uint64(max(dbBytes, 0)) { //nolint:gosec // clamped to non-negative
		return fmt.Sprintf("skipped: free disk %d < database %d", avail, dbBytes)
	}
	return ""
}

// waitIdle returns once no provider event arrived for eventQuiet and no live
// session marked active had activity for sessionQuiet.
func (s *Service) waitIdle(ctx context.Context) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		act, err := s.cfg.Store.ForkLastActivity(ctx)
		if err != nil {
			return err
		}
		now := s.cfg.Now()
		if now.Sub(act.LastProviderEvent) >= eventQuiet && now.Sub(act.LastActiveSession) >= sessionQuiet {
			return nil
		}
		if err := s.cfg.sleep(ctx, s.cfg.IdleRetry); err != nil {
			return err
		}
	}
}

// pause waits at least Pause and at least as long as the step took, so the
// job holds the writer at most half the time.
func (s *Service) pause(ctx context.Context, took time.Duration) error {
	return s.cfg.sleep(ctx, max(s.cfg.Pause, took))
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
