package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/forkusage/palledger"
)

// forkPALLedger writes PAL ledger lines (one call each) ending at the
// fixture time plus minute offsets.
func forkPALLedger(t *testing.T, calls ...map[string]any) string {
	t.Helper()
	dir := t.TempDir()
	at := forkFixtureTime()
	month := filepath.Join(dir, at.Format("2006-01"))
	if err := os.MkdirAll(month, 0o700); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for i, c := range calls {
		line := map[string]any{"v": 1, "ts_start": at.Format(time.RFC3339), "ts_end": at.Add(time.Duration(i) * time.Second).Format(time.RFC3339),
			"generation_id": fmt.Sprintf("gen-%d", i), "key_id": "aaaaaaaaaaaa", "model": "deepseek/deepseek-v4.1-flash", "client": "claude",
			"prompt_tokens": 100, "cached_tokens": 40, "completion_tokens": 10, "status": "ok"}
		for k, v := range c {
			line[k] = v
		}
		raw, _ := json.Marshal(line)
		b.Write(raw)
		b.WriteString("\n")
	}
	b.WriteString(`{"v":1,"ts_end":`) // a write in flight
	if err := os.WriteFile(filepath.Join(month, "host-1-x.jsonl"), []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func forkPALState(t *testing.T, dir string) *forkReportState {
	s := forkReportFixture()
	s.pal = &palledger.Reader{Enabled: func() bool { return true }, Dir: func() (string, error) { return dir, nil }}
	return s
}

type forkPALMergedRow struct {
	SessionID string         `json:"sessionId"`
	Harness   string         `json:"harness"`
	Model     string         `json:"model"`
	CostNanos int64          `json:"costNanos"`
	Events    int64          `json:"events"`
	Ext       map[string]any `json:"ext"`
}

// PAL cost (provider-reported) ranks a session above the DeepSeek and codex
// sessions under --by session --top; calls without an AO session are the
// "PAL / outside AO" bucket by client.
func TestForkUsageReportPALSessionRowsRank(t *testing.T) {
	dir := forkPALLedger(t,
		map[string]any{"ao_session_id": "ao-9", "ao_project_id": "p", "cost_usd": 1.5},
		map[string]any{"ao_session_id": "ao-9", "ao_project_id": "p", "model": "@preset/pal-cheap", "served_model": "qwen/qwen3", "cost_usd": 0.5},
		map[string]any{"client": "codex", "cost_usd": 0.25},
		map[string]any{"client": "codex", "cost_usd": nil},
	)
	out, _, err := runForkReportCLI(t, forkPALState(t, dir), "ok", nil, "usage", "report", "--by", "session", "--top", "2")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		SessionRows []forkPALMergedRow `json:"sessionRows"`
		Ext         struct {
			Status string            `json:"status"`
			PAL    *palledger.Report `json:"pal"`
		} `json:"ext"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	rows := doc.SessionRows
	if len(rows) != 2 || rows[0].SessionID != "ao-9" || rows[0].Harness != "pal" || rows[0].CostNanos != 1_500_000_000 ||
		rows[1].SessionID != "ds-1" {
		t.Fatalf("ranked rows:\n%s", out)
	}
	if rows[0].Ext["source"] != "pal-ledger" || rows[0].Ext["costBasis"] != "provider-reported" {
		t.Fatalf("pal row ext %+v", rows[0].Ext)
	}
	pal := doc.Ext.PAL
	if doc.Ext.Status != "ok" || pal == nil || pal.Status != "ok" || pal.Scan.Stats.PartialLines != 1 || len(pal.Calls) != 0 {
		t.Fatalf("pal block:\n%s", out)
	}
	if u := pal.Totals.OutsideAOByClient["codex"]; u.Events != 2 || u.CostNanos != 250_000_000 || u.CostMissingEvents != 1 {
		t.Fatalf("outside AO %+v", pal.Totals.OutsideAOByClient)
	}
	if pal.SessionCosts["ao-9"].CostNanos != 2_000_000_000 {
		t.Fatalf("session costs %+v", pal.SessionCosts)
	}

	// Without --top every PAL session row is listed, outside-AO rows with
	// an empty sessionId and the bucket label.
	out, _, err = runForkReportCLI(t, forkPALState(t, dir), "ok", nil, "usage", "report", "--by", "session")
	if err != nil {
		t.Fatal(err)
	}
	doc.SessionRows = nil
	_ = json.Unmarshal([]byte(out), &doc)
	var outside int
	for _, r := range doc.SessionRows {
		if r.Harness == "pal" && r.SessionID == "" {
			outside++
			if r.Ext["bucket"] != palledger.OutsideAOLabel || r.Ext["client"] != "codex" || r.Ext["attribution"] != "outside-ao" {
				t.Fatalf("outside row %+v", r)
			}
		}
	}
	if outside != 1 {
		t.Fatalf("outside rows %d:\n%s", outside, out)
	}
}

// Period rows gain one harness "pal" row per period and requested model;
// the ledger off (default) or missing adds none.
func TestForkUsageReportPALPeriodRowsAndOff(t *testing.T) {
	dir := forkPALLedger(t, map[string]any{"cost_usd": 0.1}, map[string]any{"model": "@preset/pal-strong", "served_model": "x/y", "cost_usd": 0.2})
	out, _, err := runForkReportCLI(t, forkPALState(t, dir), "ok", nil, "usage", "report")
	if err != nil {
		t.Fatal(err)
	}
	if n := forkTopLevelPALRows(t, out); n != 2 {
		t.Fatalf("%d pal rows:\n%s", n, out)
	}
	for name, state := range map[string]*forkReportState{
		"off": func() *forkReportState {
			s := forkReportFixture()
			s.pal = &palledger.Reader{Enabled: func() bool { return false }}
			return s
		}(),
		"missing": forkPALState(t, filepath.Join(t.TempDir(), "absent")),
	} {
		out, _, err := runForkReportCLI(t, state, "ok", nil, "usage", "report")
		if err != nil {
			t.Fatal(err)
		}
		if forkTopLevelPALRows(t, out) != 0 {
			t.Fatalf("%s: pal rows:\n%s", name, out)
		}
		want := map[string]string{"off": `"status": "disabled"`, "missing": `"status": "no-ledger"`}[name]
		if !strings.Contains(out, want) {
			t.Fatalf("%s: want %s in\n%s", name, want, out)
		}
	}
}

func forkTopLevelPALRows(t *testing.T, out string) int {
	t.Helper()
	var doc struct {
		Rows []forkPALMergedRow `json:"rows"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, r := range doc.Rows {
		if r.Harness == "pal" {
			n++
		}
	}
	return n
}

// Reconciliation uses the held key reading: covered and uncovered spend
// for the reading's key; the PAL rows are not changed by it.
func TestForkUsageReportPALReconciliation(t *testing.T) {
	dir := forkPALLedger(t, map[string]any{"cost_usd": 0.4}, map[string]any{"key_id": "bbbbbbbbbbbb", "cost_usd": 9})
	state := forkPALState(t, dir)
	daily := json.Number("1")
	state.palReadings = []palledger.KeyReading{{KeyID: "aaaaaaaaaaaa", FetchedAt: forkFixtureTime().Add(time.Hour), UsageDaily: &daily}}
	out, _, err := runForkReportCLI(t, state, "ok", nil, "usage", "report")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Ext struct {
			PAL palledger.Report `json:"pal"`
		} `json:"ext"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	keys := doc.Ext.PAL.Reconciliation.Keys
	if len(keys) != 2 || keys[0].KeyID != "aaaaaaaaaaaa" || keys[1].Status != palledger.KeyNoReading {
		t.Fatalf("keys %+v", keys)
	}
	day := keys[0].Periods[0]
	if day.Period != "day" || *day.CoveredNanos != 400_000_000 || *day.UncoveredNanos != 600_000_000 {
		t.Fatalf("day %+v", day)
	}
	if doc.Ext.PAL.Totals.CostNanos != 9_400_000_000 {
		t.Fatalf("totals %+v", doc.Ext.PAL.Totals)
	}
}

// The fleet merge counts a call two hosts' ledgers both have once (on the
// first host) and reconciles a key read on two hosts once.
func TestForkPALDedupeFleet(t *testing.T) {
	at := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	cost := func(n int64) *int64 { return &n }
	call := func(gen, session string, c int64) palledger.Call {
		return palledger.Call{KeyID: "aaaaaaaaaaaa", GenerationID: gen, EndedAt: at, Model: "m", Client: "claude", SessionID: session, CostNanos: cost(c), Status: "ok"}
	}
	daily := json.Number("5")
	fetched := at.Add(time.Hour)
	host := func(fetchedAt time.Time, calls ...palledger.Call) *forkExtRead {
		rep := palledger.Empty(palledger.StatusOK, "")
		rep.Calls = calls
		rep.Reconciliation = palledger.Reconcile(calls, []palledger.KeyReading{{KeyID: "aaaaaaaaaaaa", FetchedAt: fetchedAt, UsageDaily: &daily}})
		raw, _ := json.Marshal(map[string]any{"schema": 1, "pal": rep})
		return &forkExtRead{extRaw: raw, ext: forkReportExt{Since: at.Add(-time.Hour), Until: at.Add(time.Hour), TimeZone: "UTC", Resolution: "day", PAL: &rep}}
	}
	mac := host(fetched, call("g1", "ao-1", 1e9), call("g2", "", 2e9))
	studio := host(fetched.Add(time.Minute), call("g1", "ao-1", 1e9), call("g3", "ao-2", 1e9))
	mac.host, studio.host = "mac", "studio"
	fleet := forkPALDedupeFleet([]*forkExtRead{mac, nil, studio}, "")
	if fleet == nil || fleet.Duplicates != 1 || strings.Join(fleet.Hosts, ",") != "mac,studio" || fleet.Totals.CostNanos != 4e9 {
		t.Fatalf("fleet %+v", fleet)
	}
	if mac.ext.PAL.Totals.CostNanos != 3e9 || studio.ext.PAL.Totals.CostNanos != 1e9 || studio.palFleetDuplicates != 1 {
		t.Fatalf("hosts: mac %d studio %d", mac.ext.PAL.Totals.CostNanos, studio.ext.PAL.Totals.CostNanos)
	}
	keys := fleet.Reconciliation.Keys
	if len(keys) != 1 || !keys[0].FetchedAt.Equal(fetched.Add(time.Minute)) || strings.Join(keys[0].ReadOn, ",") != "mac,studio" ||
		strings.Join(keys[0].LedgerHosts, ",") != "mac,studio" {
		t.Fatalf("keys %+v", keys)
	}
	if day := keys[0].Periods[0]; day.LedgerCostNanos != 4e9 || *day.UncoveredNanos != 1e9 {
		t.Fatalf("day %+v", day)
	}
	forkPALRewriteExt(studio)
	if strings.Contains(string(studio.extRaw), `"calls"`) || !strings.Contains(string(studio.extRaw), `"fleetDuplicates":1`) {
		t.Fatalf("rewritten ext %s", studio.extRaw)
	}
	if forkPALDedupeFleet([]*forkExtRead{nil}, "") != nil {
		t.Fatal("fleet block without PAL data")
	}
}

// A host without a ledger directory can hold the only key reading; the
// fleet still reconciles the other hosts' calls against it.
func TestForkPALDedupeFleetUsesReadingFromHostWithoutLedger(t *testing.T) {
	at := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	cost := int64(2e9)
	daily := json.Number("3")
	reader := palledger.Empty(palledger.StatusNoLedger, "no PAL usage ledger")
	reader.Reconciliation = palledger.Reconcile(nil, []palledger.KeyReading{{KeyID: "aaaaaaaaaaaa", FetchedAt: at.Add(time.Hour), UsageDaily: &daily}})
	ledger := palledger.Empty(palledger.StatusOK, "")
	ledger.Calls = []palledger.Call{{KeyID: "aaaaaaaaaaaa", GenerationID: "g", EndedAt: at, Model: "m", Client: "codex", CostNanos: &cost, Status: "ok"}}
	ext := forkReportExt{Since: at.Add(-time.Hour), Until: at.Add(time.Hour), TimeZone: "UTC", Resolution: "day"}
	a, b := &forkExtRead{host: "mac", ext: ext}, &forkExtRead{host: "studio", ext: ext}
	a.ext.PAL, b.ext.PAL = &reader, &ledger
	fleet := forkPALDedupeFleet([]*forkExtRead{a, b}, "")
	if fleet == nil || len(fleet.Reconciliation.Keys) != 1 {
		t.Fatalf("fleet %+v", fleet)
	}
	k := fleet.Reconciliation.Keys[0]
	if k.Status != palledger.KeyReconciled || strings.Join(k.ReadOn, ",") != "mac" || *k.Periods[0].CoveredNanos != 2e9 || *k.Periods[0].UncoveredNanos != 1e9 {
		t.Fatalf("key %+v periods %+v", k, k.Periods)
	}
}

// Regression (review): a historical fleet window with the key reading on one
// host and the calls on another reconciles the calls after the window.
func TestForkPALDedupeFleetHistoricalWindow(t *testing.T) {
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	month := filepath.Join(dir, "2026-11")
	if err := os.MkdirAll(month, 0o700); err != nil {
		t.Fatal(err)
	}
	line := `{"v":1,"ts_end":"2026-11-26T09:00:00Z","generation_id":"g","key_id":"aaaaaaaaaaaa","model":"m","client":"codex","cost_usd":2}` + "\n"
	if err := os.WriteFile(filepath.Join(month, "h.jsonl"), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	w := palledger.Window{Since: time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC), Until: time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC), TimeZone: "UTC", Resolution: "day"}
	clock := func() time.Time { return now }
	ledgerHost := &palledger.Reader{Enabled: func() bool { return true }, Dir: func() (string, error) { return dir, nil }, Now: clock}
	readerHost := &palledger.Reader{Enabled: func() bool { return true }, Dir: func() (string, error) { return filepath.Join(dir, "absent"), nil }, Now: clock}
	weekly := json.Number("3")
	b, err := ledgerHost.Report(w, "", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	a, err := readerHost.Report(w, "", []palledger.KeyReading{{KeyID: "aaaaaaaaaaaa", FetchedAt: now, UsageWeekly: &weekly}}, true)
	if err != nil {
		t.Fatal(err)
	}
	ext := forkReportExt{Since: w.Since, Until: w.Until, TimeZone: "UTC", Resolution: "day"}
	ra, rb := &forkExtRead{host: "mac", ext: ext}, &forkExtRead{host: "studio", ext: ext}
	ra.ext.PAL, rb.ext.PAL = &a, &b
	fleet := forkPALDedupeFleet([]*forkExtRead{ra, rb}, "")
	if fleet == nil || len(fleet.Reconciliation.Keys) != 1 {
		t.Fatalf("fleet %+v", fleet)
	}
	week := fleet.Reconciliation.Keys[0].Periods[1]
	if week.Period != "week" || *week.CoveredNanos != 2e9 || *week.UncoveredNanos != 1e9 || week.LedgerPartial {
		t.Fatalf("week %+v", week)
	}
	if rb.ext.PAL.Totals.Events != 0 {
		t.Fatalf("post-window call in rows: %+v", rb.ext.PAL.Totals)
	}
}
