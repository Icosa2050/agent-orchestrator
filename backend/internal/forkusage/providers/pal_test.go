package providers

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/forkusage/palledger"
)

// The pal switch reads local files only: enabling it sends nothing and
// reads no key; its row reports this month's ledger scan.
func TestProvidersPALSwitchIsLocalOnly(t *testing.T) {
	f := newFakeProviders(t)
	clock := &testClock{t: time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)}
	svc := newTestService(t, f, staticKeys{OpenRouter: sentinelKey, DeepSeek: sentinelKey}, clock, nil)
	ledgerDir := t.TempDir()
	month := filepath.Join(ledgerDir, "2026-11")
	if err := os.MkdirAll(month, 0o700); err != nil {
		t.Fatal(err)
	}
	line := `{"v":1,"ts_end":"2026-11-25T11:00:00.000Z","generation_id":"g","key_id":"aaaaaaaaaaaa","model":"m","client":"codex","cost_usd":0.01}` + "\n"
	if err := os.WriteFile(filepath.Join(month, "h-1-x.jsonl"), []byte(line+"{broken\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dataDir := svc.cfg.DataDir
	svc.cfg.Ledger = &palledger.Reader{Enabled: func() bool { return IsEnabled(dataDir, PAL) },
		Dir: func() (string, error) { return ledgerDir, nil }, Now: clock.now}

	if r := rowOf(t, svc.Status(context.Background(), true), PAL); r.Status != StatusDisabled || r.Ledger != nil {
		t.Fatalf("default pal row %+v", r)
	}
	if err := svc.SetEnabled(PAL, true); err != nil {
		t.Fatal(err)
	}
	r := rowOf(t, svc.Status(context.Background(), true), PAL)
	if r.Status != StatusOK || r.Ledger == nil || r.Ledger.Calls != 1 || r.Ledger.Skipped != 1 || r.KeyID != "" {
		t.Fatalf("pal row %+v ledger %+v", r, r.Ledger)
	}
	if n := f.requests(); n != 0 {
		t.Fatalf("pal sent %d requests", n)
	}
	if svc.KeyReadings() != nil {
		t.Fatal("key reading without openrouter polling")
	}
	if !IsEnabled(dataDir, PAL) || IsEnabled(dataDir, OpenRouter) {
		t.Fatal("switches")
	}
}

// KeyReadings hands the held OpenRouter reading to the PAL reconciliation
// without a request of its own, and never carries the key.
func TestProvidersKeyReadingsUseHeldReading(t *testing.T) {
	f := newFakeProviders(t)
	clock := &testClock{t: time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)}
	svc := newTestService(t, f, staticKeys{OpenRouter: sentinelKey}, clock, nil)
	if err := svc.SetEnabled(OpenRouter, true); err != nil {
		t.Fatal(err)
	}
	if svc.KeyReadings() != nil {
		t.Fatal("reading before any fetch")
	}
	svc.Status(context.Background(), true)
	before := f.requests()
	got := svc.KeyReadings()
	if f.requests() != before {
		t.Fatal("KeyReadings sent a request")
	}
	if len(got) != 1 || got[0].KeyID != KeyID(sentinelKey) || got[0].UsageDaily.String() != "0.62" || !got[0].FetchedAt.Equal(clock.now()) {
		t.Fatalf("readings %+v", got)
	}
	b, _ := json.Marshal(got)
	if strings.Contains(string(b), sentinelKey) {
		t.Fatal("key in reading")
	}
}
