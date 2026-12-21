package store_test

import (
	"context"
	"testing"
)

// Fork guard (Icosa2050, FORK.md): upstream #7440 added a daemon pass that
// permanently deletes archived sessions after session_retention_days. A fresh
// or migrated database must default to 0, which keeps every session, so no
// session is deleted unless the user chose a retention period.
func TestForkSessionRetentionDefaultsToKeep(t *testing.T) {
	s := newTestStore(t)
	settings, err := s.GetAppSettings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if settings.SessionRetentionDays != 0 {
		t.Fatalf("SessionRetentionDays = %d on a fresh database; want 0 (keep archived sessions)", settings.SessionRetentionDays)
	}
}

// Fork (FORK.md): upstream #7942's "credit Orchestrator on commits and PRs"
// beta stays off on a fresh database, so sessions add no Co-authored-by:
// Orchestrator trailer or PR footer unless the user turns it on.
func TestForkCommitAttributionDefaultsOff(t *testing.T) {
	s := newTestStore(t)
	settings, err := s.GetAppSettings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if settings.CommitAttribution {
		t.Fatal("CommitAttribution is on for a fresh database; want off")
	}
}

// Fork (FORK.md, "Keep sessions on merge"): upstream #11127's app-wide
// Archive on merge switch starts off, so merged workers stay open.
func TestForkArchiveOnMergeSettingDefaultsOff(t *testing.T) {
	s := newTestStore(t)
	settings, err := s.GetAppSettings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if settings.ArchiveOnMerge {
		t.Fatal("ArchiveOnMerge is on for a fresh database; want off")
	}
}
