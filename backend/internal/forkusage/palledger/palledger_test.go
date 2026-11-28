package palledger

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	keyA = "aaaaaaaaaaaa"
	keyB = "bbbbbbbbbbbb"
)

type rec map[string]any

func ledgerLine(t *testing.T, r rec) string {
	t.Helper()
	base := rec{"v": 1, "ts_start": "2026-11-24T10:00:00.000Z", "ts_end": "2026-11-24T10:00:02.000Z", "generation_id": "gen-1",
		"key_id": keyA, "model": "deepseek/deepseek-v4.1-flash", "served_model": nil, "tool": "chat", "client": "claude",
		"ao_session_id": nil, "ao_project_id": nil, "prompt_tokens": 1000, "cached_tokens": 200, "completion_tokens": 300,
		"reasoning_tokens": 50, "cost_usd": 0.0012, "is_byok": false, "status": "ok"}
	for k, v := range r {
		base[k] = v
	}
	b, err := json.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func writeLedger(t *testing.T, dir, month, name, content string) {
	t.Helper()
	p := filepath.Join(dir, month)
	if err := os.MkdirAll(p, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func window(since, until string) Window {
	s, _ := time.Parse(time.RFC3339, since)
	u, _ := time.Parse(time.RFC3339, until)
	return Window{Since: s, Until: u, TimeZone: "UTC", Resolution: "day"}
}

var nov = window("2026-11-01T00:00:00Z", "2026-12-01T00:00:00Z")

func TestReadDirMissingDirIsNoLedger(t *testing.T) {
	s := ReadDir(filepath.Join(t.TempDir(), "absent"), nov.Since, nov.Until)
	if s.Status != ScanNoLedger || len(s.Calls) != 0 {
		t.Fatalf("status %q calls %d", s.Status, len(s.Calls))
	}
	rep, err := Build(s, nov, "", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Status != StatusNoLedger || len(rep.Rows) != 0 || len(rep.SessionRows) != 0 {
		t.Fatalf("report %+v", rep)
	}
}

func TestReadDirToleratesCorruptAndPartialLines(t *testing.T) {
	dir := t.TempDir()
	content := strings.Join([]string{
		ledgerLine(t, rec{"generation_id": "g1"}),
		"{not json",
		`{"v":2,"ts_end":"2026-11-24T10:00:00Z"}`,
		`{"v":1,"ts_end":"nonsense"}`,
		ledgerLine(t, rec{"generation_id": "g2", "prompt_tokens": -5}),
		ledgerLine(t, rec{"generation_id": "g3", "key_id": "sk-or-v1-secret"}),
		`{"v":1,` + strings.Repeat(" ", MaxLineBytes) + `}`,
		"",
		ledgerLine(t, rec{"generation_id": "g4"}),
	}, "\n") + "\n" + ledgerLine(t, rec{"generation_id": "g5"}) // trailing, no newline
	writeLedger(t, dir, "2026-11", "host-1-20261124T000000Z.jsonl", content)

	s := ReadDir(dir, nov.Since, nov.Until)
	if s.Status != ScanOK {
		t.Fatalf("status %q", s.Status)
	}
	got := []string{}
	for _, c := range s.Calls {
		got = append(got, c.GenerationID)
	}
	if strings.Join(got, ",") != "g1,g4" {
		t.Fatalf("calls %v", got)
	}
	st := s.Stats
	if st.MalformedLines != 4 || st.UnsupportedLines != 1 || st.OversizedLines != 1 || st.PartialLines != 1 {
		t.Fatalf("stats %+v", st)
	}
	for _, c := range s.Calls {
		if strings.Contains(c.KeyID, "secret") {
			t.Fatal("a non key-id value was kept")
		}
	}
}

func TestReadDirDeduplicatesByKeyAndGeneration(t *testing.T) {
	dir := t.TempDir()
	// Two process files; the same generation id under one key is one call,
	// under another key it is another call.
	writeLedger(t, dir, "2026-11", "host-1-a.jsonl", ledgerLine(t, rec{"generation_id": "g1"})+"\n"+ledgerLine(t, rec{"generation_id": "g2"})+"\n")
	writeLedger(t, dir, "2026-11", "host-2-b.jsonl", ledgerLine(t, rec{"generation_id": "g1"})+"\n"+ledgerLine(t, rec{"generation_id": "g1", "key_id": keyB})+"\n")
	writeLedger(t, dir, "2026-11", "host-2-b-r1.jsonl", ledgerLine(t, rec{"generation_id": nil})+"\n"+ledgerLine(t, rec{"generation_id": nil})+"\n")
	writeLedger(t, dir, "2026-11", "notes.txt", ledgerLine(t, rec{"generation_id": "g9"})+"\n")
	s := ReadDir(dir, nov.Since, nov.Until)
	if s.Stats.Files != 3 || s.Stats.Duplicates != 1 || s.Stats.NoGenerationID != 2 || len(s.Calls) != 5 {
		t.Fatalf("stats %+v calls %d", s.Stats, len(s.Calls))
	}
}

func TestReadDirMonthRolloverAndWindow(t *testing.T) {
	dir := t.TempDir()
	writeLedger(t, dir, "2026-10", "h-1.jsonl", ledgerLine(t, rec{"generation_id": "oct", "ts_end": "2026-10-31T23:59:59.000Z"})+"\n")
	writeLedger(t, dir, "2026-11", "h-1.jsonl", ledgerLine(t, rec{"generation_id": "nov", "ts_end": "2026-11-01T00:00:01.000Z"})+"\n")
	writeLedger(t, dir, "2026-12", "h-1.jsonl", ledgerLine(t, rec{"generation_id": "dec", "ts_end": "2026-12-01T00:00:00.000Z"})+"\n")
	writeLedger(t, dir, "2025-01", "h-1.jsonl", ledgerLine(t, rec{"generation_id": "old", "ts_end": "2025-01-05T00:00:00.000Z"})+"\n")
	w := window("2026-10-31T12:00:00Z", "2026-12-01T00:00:00Z")
	s := ReadDir(dir, w.Since, w.Until)
	if s.Stats.MonthDirs != 2 || len(s.Calls) != 2 || s.Calls[0].GenerationID != "oct" || s.Calls[1].GenerationID != "nov" {
		t.Fatalf("monthDirs %d calls %+v", s.Stats.MonthDirs, s.Calls)
	}
	agg, err := Aggregate(s.Calls, w, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(agg.Rows) != 2 || agg.Rows[0].Period != "2026-10-31" || agg.Rows[1].Period != "2026-11-01" {
		t.Fatalf("rows %+v", agg.Rows)
	}
}

func TestReadDirSkipsOversizedFile(t *testing.T) {
	dir := t.TempDir()
	writeLedger(t, dir, "2026-11", "big.jsonl", "")
	if err := os.Truncate(filepath.Join(dir, "2026-11", "big.jsonl"), MaxFileBytes+1); err != nil {
		t.Fatal(err)
	}
	s := ReadDir(dir, nov.Since, nov.Until)
	if s.Stats.OversizedFiles != 1 || s.Stats.Files != 0 {
		t.Fatalf("stats %+v", s.Stats)
	}
}

func TestAggregateAttributionPresetsAndCostMissing(t *testing.T) {
	dir := t.TempDir()
	lines := []string{
		ledgerLine(t, rec{"generation_id": "s1", "ao_session_id": "ao-7", "ao_project_id": "proj", "cost_usd": 0.5}),
		ledgerLine(t, rec{"generation_id": "s2", "ao_session_id": "ao-7", "ao_project_id": "proj", "model": "@preset/pal-cheap", "served_model": "deepseek/deepseek-v4.1-flash", "cost_usd": 0.25}),
		ledgerLine(t, rec{"generation_id": "s3", "ao_session_id": "ao-7", "ao_project_id": "proj", "model": "@preset/pal-cheap", "served_model": "qwen/qwen3", "cost_usd": nil}),
		ledgerLine(t, rec{"generation_id": "o1", "client": "codex", "cost_usd": 1.0}),
		ledgerLine(t, rec{"generation_id": "o2", "client": "weird-client", "cost_usd": 2.0, "status": "error"}),
	}
	writeLedger(t, dir, "2026-11", "h.jsonl", strings.Join(lines, "\n")+"\n")
	s := ReadDir(dir, nov.Since, nov.Until)
	agg, err := Aggregate(s.Calls, nov, "")
	if err != nil {
		t.Fatal(err)
	}
	tot := agg.Totals
	if tot.Events != 5 || tot.CostNanos != 3_750_000_000 || tot.InAO.CostNanos != 750_000_000 || tot.OutsideAO.CostNanos != 3_000_000_000 {
		t.Fatalf("totals %+v", tot)
	}
	if tot.OutsideAOByClient[ClientCodex].CostNanos != 1e9 || tot.OutsideAOByClient[ClientUnknown].CostNanos != 2e9 || tot.ErrorEvents != 1 {
		t.Fatalf("by client %+v", tot.OutsideAOByClient)
	}
	if u := agg.SessionCosts["ao-7"]; u.Events != 3 || u.CostNanos != 750_000_000 || u.CostMissingEvents != 1 {
		t.Fatalf("session cost %+v", u)
	}
	var preset *ModelTotal
	for i := range agg.Models {
		if agg.Models[i].Model == "@preset/pal-cheap" {
			preset = &agg.Models[i]
		}
	}
	if preset == nil || preset.Preset != "pal-cheap" || len(preset.Served) != 2 || preset.Served[0].Model != "deepseek/deepseek-v4.1-flash" {
		t.Fatalf("preset %+v", preset)
	}
	var sessionRows, outside int
	for _, r := range agg.SessionRows {
		switch r.Attribution {
		case AttributionSession:
			sessionRows++
			if r.SessionID != "ao-7" || r.ProjectID != "proj" || r.Client != "" {
				t.Fatalf("session row %+v", r)
			}
			if r.Model == "@preset/pal-cheap" && (r.BillingStatus != "partial" || strings.Join(r.ServedModels, ",") != "deepseek/deepseek-v4.1-flash,qwen/qwen3") {
				t.Fatalf("preset row %+v", r)
			}
		case AttributionOutsideAO:
			outside++
			if r.SessionID != "" || r.Client == "" {
				t.Fatalf("outside row %+v", r)
			}
		}
	}
	if sessionRows != 2 || outside != 2 {
		t.Fatalf("rows: %d session, %d outside", sessionRows, outside)
	}
	// Project filter: calls outside AO have no project.
	agg, _ = Aggregate(s.Calls, nov, "proj")
	if agg.Totals.Events != 3 || agg.Totals.OutsideAO.Events != 0 {
		t.Fatalf("project totals %+v", agg.Totals)
	}
}

func num(s string) *json.Number { n := json.Number(s); return &n }

func TestReconcilePerKeyID(t *testing.T) {
	fetched := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC) // a Wednesday
	calls := []Call{}
	add := func(key, at string, cost int64) {
		ts, _ := time.Parse(time.RFC3339, at)
		calls = append(calls, Call{KeyID: key, GenerationID: fmt.Sprint(len(calls)), EndedAt: ts, CostNanos: &cost})
	}
	add(keyA, "2026-11-25T08:00:00Z", 300_000_000)   // today
	add(keyA, "2026-11-24T08:00:00Z", 1_000_000_000) // this week
	add(keyA, "2026-11-02T08:00:00Z", 2_000_000_000) // this month, last week
	add(keyA, "2026-11-25T12:30:00Z", 5_000_000_000) // after the reading: not counted
	add(keyB, "2026-11-25T09:00:00Z", 7_000_000_000) // rotated key: no reading
	rec := Reconcile(calls, []KeyReading{{KeyID: keyA, FetchedAt: fetched, UsageDaily: num("0.5"), UsageWeekly: num("1.2"), UsageMonthly: num("3")}})
	if len(rec.Keys) != 2 || rec.Keys[0].KeyID != keyA || rec.Keys[0].Status != KeyReconciled || rec.Keys[1].Status != KeyNoReading {
		t.Fatalf("keys %+v", rec.Keys)
	}
	want := map[string][3]int64{ // ledger, covered, uncovered
		PeriodDay:   {300_000_000, 300_000_000, 200_000_000},
		PeriodWeek:  {1_300_000_000, 1_200_000_000, 0},
		PeriodMonth: {3_300_000_000, 3_000_000_000, 0},
	}
	for _, p := range rec.Keys[0].Periods {
		w := want[p.Period]
		if p.LedgerCostNanos != w[0] || *p.CoveredNanos != w[1] || *p.UncoveredNanos != w[2] {
			t.Fatalf("%s: %+v", p.Period, p)
		}
		if p.LedgerExceedsKeyNanos != p.LedgerCostNanos-*p.CoveredNanos {
			t.Fatalf("%s excess %+v", p.Period, p)
		}
	}
	if p := rec.Keys[0].Periods[1]; !p.From.Equal(time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("week from %v", p.From)
	}
	if len(rec.Keys[1].Periods) != 0 {
		t.Fatal("a key without a reading has periods")
	}
	// The newest reading of a key read on two hosts wins.
	rec = Reconcile(nil, []KeyReading{
		{KeyID: keyA, FetchedAt: fetched, UsageDaily: num("9"), Host: "mac"},
		{KeyID: keyA, FetchedAt: fetched.Add(time.Minute), UsageDaily: num("1"), Host: "studio"},
	})
	if len(rec.Keys) != 1 || *rec.Keys[0].Periods[0].KeyUsageNanos != 1e9 || strings.Join(rec.Keys[0].ReadOn, ",") != "mac,studio" {
		t.Fatalf("fleet keys %+v", rec.Keys)
	}
}

func TestReaderOffAndScanRange(t *testing.T) {
	r := &Reader{Enabled: func() bool { return false }}
	rep, err := r.Report(nov, "", nil, false)
	if err != nil || rep.Status != StatusDisabled || rep.Scan != nil || len(rep.Rows) != 0 {
		t.Fatalf("off: %+v %v", rep, err)
	}
	if st := r.Status(); st.Enabled || st.State != StatusDisabled {
		t.Fatalf("off status %+v", st)
	}
	dir := t.TempDir()
	// A call in the previous month counts towards this week's reconciliation
	// even though the report window starts later.
	writeLedger(t, dir, "2026-11", "h.jsonl", ledgerLine(t, rec{"generation_id": "x", "ts_end": "2026-11-30T23:00:00.000Z"})+"\n")
	writeLedger(t, dir, "2026-12", "h.jsonl", ledgerLine(t, rec{"generation_id": "y", "ts_end": "2026-12-02T09:00:00.000Z", "cost_usd": 0.1})+"\n")
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	r = &Reader{Enabled: func() bool { return true }, Dir: func() (string, error) { return dir, nil }, Now: func() time.Time { return now }}
	w := window("2026-12-02T00:00:00Z", "2026-12-03T00:00:00Z")
	rep, err = r.Report(w, "", []KeyReading{{KeyID: keyA, FetchedAt: now, UsageWeekly: num("1")}}, true)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Totals.Events != 1 || len(rep.Calls) != 2 {
		t.Fatalf("window events %d calls %d", rep.Totals.Events, len(rep.Calls))
	}
	week := rep.Reconciliation.Keys[0].Periods[1]
	if week.LedgerCalls != 2 || week.LedgerCostNanos != 101_200_000 {
		t.Fatalf("week %+v", week)
	}
	if st := r.Status(); !st.Enabled || st.State != ScanOK || st.Calls != 1 || st.Month != "2026-12" {
		t.Fatalf("status %+v", st)
	}
}

func TestReportJSONHasNoKeyMaterial(t *testing.T) {
	dir := t.TempDir()
	writeLedger(t, dir, "2026-11", "h.jsonl", ledgerLine(t, rec{"generation_id": "z"})+"\n")
	r := &Reader{Enabled: func() bool { return true }, Dir: func() (string, error) { return dir, nil }}
	rep, err := r.Report(nov, "", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(rep)
	for _, field := range []string{`"rows"`, `"sessionRows"`, `"models"`, `"sessionCosts"`, `"totals"`, `"reconciliation"`, `"scan"`, `"calls"`} {
		if !strings.Contains(string(b), field) {
			t.Fatalf("missing %s in %s", field, b)
		}
	}
	if strings.Contains(string(b), "sk-or") {
		t.Fatal("key material in output")
	}
}

// With calls requested (fleet), the scan reaches back to this week's and
// month's start even without a key reading on this host, so another host's
// reading of the same key can be reconciled against these calls.
func TestReaderWithCallsScansReconcileRange(t *testing.T) {
	dir := t.TempDir()
	writeLedger(t, dir, "2026-12", "h.jsonl", ledgerLine(t, rec{"generation_id": "early", "ts_end": "2026-12-01T09:00:00.000Z"})+"\n")
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	r := &Reader{Enabled: func() bool { return true }, Dir: func() (string, error) { return dir, nil }, Now: func() time.Time { return now }}
	w := window("2026-12-09T00:00:00Z", "2026-12-10T00:00:00Z")
	rep, err := r.Report(w, "", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Calls) != 1 || rep.Totals.Events != 0 || !rep.Scan.From.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("calls %d events %d from %v", len(rep.Calls), rep.Totals.Events, rep.Scan.From)
	}
	if rep, _ = r.Report(w, "", nil, false); rep.Scan.Stats.Calls != 0 {
		t.Fatalf("single-host scan widened without a reading: %+v", rep.Scan)
	}
}

func TestReconcileWithinMarksPartialPeriods(t *testing.T) {
	fetched := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	rec := ReconcileWithin(nil, []KeyReading{{KeyID: keyA, FetchedAt: fetched, UsageMonthly: num("1")}}, time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC), time.Time{})
	got := map[string]bool{}
	for _, p := range rec.Keys[0].Periods {
		got[p.Period] = p.LedgerPartial
	}
	if got[PeriodDay] || got[PeriodWeek] || !got[PeriodMonth] {
		t.Fatalf("partial %+v", got)
	}
}

func TestDisplayDirNeverAbsolute(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home dir")
	}
	for in, want := range map[string]string{
		filepath.Join(home, ".pal", "usage"):                             "~/.pal/usage",
		filepath.Join(string(filepath.Separator), "Volumes", "x", "pal"): ".../pal",
		filepath.Join(home, "..", "other", "pal"):                        ".../pal",
	} {
		if got := DisplayDir(filepath.Clean(in)); got != want {
			t.Errorf("DisplayDir(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormalizeClientMirrorsPAL(t *testing.T) {
	for in, want := range map[string]string{"claude": ClientClaude, "Claude Code": ClientClaude, "anthropic-desktop": ClientClaude,
		"codex": ClientCodex, "codex-cli": ClientCodex, "": ClientUnknown, "cursor": ClientUnknown} {
		if got := normalizeClient(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// A historical fleet window (offset) still scans through now: calls after
// the window reach the fleet reconciliation, rows keep the window. A scan
// that ended before a reading marks its periods partial.
func TestReaderWithCallsScansThroughNow(t *testing.T) {
	dir := t.TempDir()
	writeLedger(t, dir, "2026-11", "h.jsonl", strings.Join([]string{
		ledgerLine(t, rec{"generation_id": "in-window", "ts_end": "2026-11-20T09:00:00.000Z"}),
		ledgerLine(t, rec{"generation_id": "after-window", "ts_end": "2026-11-27T09:00:00.000Z", "cost_usd": 0.5}),
	}, "\n")+"\n")
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	r := &Reader{Enabled: func() bool { return true }, Dir: func() (string, error) { return dir, nil }, Now: func() time.Time { return now }}
	w := window("2026-11-15T00:00:00Z", "2026-11-22T00:00:00Z") // --days 7 --offset 1
	rep, err := r.Report(w, "", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Calls) != 2 || rep.Totals.Events != 1 || rep.Scan.Until.Before(now) {
		t.Fatalf("calls %d window events %d until %v", len(rep.Calls), rep.Totals.Events, rep.Scan.Until)
	}
	// Reconciled on another host's reading (fleet): the post-window call counts.
	recon := ReconcileWithin(rep.Calls, []KeyReading{{KeyID: keyA, FetchedAt: now, UsageWeekly: num("0.5")}}, rep.Scan.From, rep.Scan.Until)
	week := recon.Keys[0].Periods[1]
	if week.LedgerCostNanos != 500_000_000 || *week.UncoveredNanos != 0 || week.LedgerPartial {
		t.Fatalf("week %+v", week)
	}
	// A host whose scan ended before the reading makes the periods partial.
	recon = ReconcileWithin(nil, []KeyReading{{KeyID: keyA, FetchedAt: now, UsageWeekly: num("0.5")}}, time.Time{}, w.Until)
	for _, p := range recon.Keys[0].Periods {
		if !p.LedgerPartial {
			t.Fatalf("%s not partial", p.Period)
		}
	}
}
