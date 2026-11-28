package cli

// Fork (Icosa2050, FORK.md "Usage seams"): PAL/OpenRouter rows in
// `ao usage report`. The daemon's report-ext carries a "pal" block (package
// palledger: the opt-in local PAL usage ledger reader); the merge adds its
// rows to the upstream rows (period mode) or session rows (--by session) as
// harness "pal" before ranking and --top, so PAL cost counts towards a
// session's rank. Calls without an AO session are rows with sessionId ""
// and ext.attribution "outside-ao" (the "PAL / outside AO" bucket, by MCP
// client). The fleet merge de-duplicates calls across hosts by
// (keyId, generationId) and reconciles each OpenRouter key once.

import (
	"encoding/json"
	"sort"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/forkusage/palledger"
)

// forkPALSpeed is the speed tier of PAL rows: OpenRouter reports none.
const forkPALSpeed = "unknown"

// forkPALRowExt is what a PAL row carries under "ext".
type forkPALRowExt struct {
	Source        string   `json:"source"`
	CostBasis     string   `json:"costBasis"`
	BillingStatus string   `json:"billingStatus"`
	Attribution   string   `json:"attribution,omitempty"`
	Bucket        string   `json:"bucket,omitempty"`
	Client        string   `json:"client,omitempty"`
	ServedModels  []string `json:"servedModels"`
	// CostComponents: OpenRouter reports one total per call, so the
	// row's input/cache/output cost fields are 0 and costNanos is the total.
	CostComponents    string           `json:"costComponents"`
	ReasoningTokens   int64            `json:"reasoningTokens"`
	CostMissingEvents int64            `json:"costMissingEvents"`
	ErrorEvents       int64            `json:"errorEvents"`
	BYOKEvents        int64            `json:"byokEvents"`
	OutsideAO         *palledger.Usage `json:"outsideAo,omitempty"`
	// EffectiveCostNanos is the rank, like DeepSeek rows: costNanos.
	EffectiveCostNanos int64 `json:"effectiveCostNanos"`
}

// forkPALUpstreamRow shapes PAL usage like an upstream report row.
func forkPALUpstreamRow(head map[string]any, u palledger.Usage, x forkPALRowExt) map[string]json.RawMessage {
	row := map[string]json.RawMessage{}
	for k, v := range head {
		row[k] = mustJSON(v)
	}
	input := max(u.PromptTokens-u.CachedTokens, 0)
	for k, v := range map[string]int64{
		"events": u.Events, "pricedEvents": u.PricedEvents, "inputTokens": input, "cacheReadTokens": u.CachedTokens,
		"cacheWriteTokens": 0, "outputTokens": u.CompletionTokens, "inputCostNanos": 0, "cacheReadCostNanos": 0,
		"cacheWriteCostNanos": 0, "outputCostNanos": 0, "costNanos": u.CostNanos, "premiumNanos": 0, "cacheSavingsNanos": 0,
	} {
		row[k] = mustJSON(v)
	}
	x.Source, x.CostBasis, x.CostComponents = palledger.Source, palledger.CostBasis, "total-only"
	x.ReasoningTokens, x.CostMissingEvents, x.ErrorEvents, x.BYOKEvents = u.ReasoningTokens, u.CostMissingEvents, u.ErrorEvents, u.BYOKEvents
	x.EffectiveCostNanos = u.CostNanos
	if x.ServedModels == nil {
		x.ServedModels = []string{}
	}
	row["ext"] = mustJSON(x)
	return row
}

// forkPALRows are the PAL rows to add for a grouping ("session" or period).
func forkPALRows(pal *palledger.Report, by string) []map[string]json.RawMessage {
	if pal == nil {
		return nil
	}
	var out []map[string]json.RawMessage
	if by == "session" {
		for _, r := range pal.SessionRows {
			head := map[string]any{"sessionId": r.SessionID, "harness": palledger.Harness, "model": r.Model, "speed": forkPALSpeed}
			if r.ProjectID != "" {
				head["projectId"] = r.ProjectID
			}
			x := forkPALRowExt{BillingStatus: r.BillingStatus, Attribution: r.Attribution, Client: r.Client, ServedModels: r.ServedModels}
			if r.Attribution == palledger.AttributionOutsideAO {
				x.Bucket = palledger.OutsideAOLabel
			}
			out = append(out, forkPALUpstreamRow(head, r.Usage, x))
		}
		return out
	}
	for _, r := range pal.Rows {
		head := map[string]any{"period": r.Period, "harness": palledger.Harness, "model": r.Model, "speed": forkPALSpeed}
		x := forkPALRowExt{BillingStatus: r.BillingStatus, ServedModels: r.ServedModels}
		if r.OutsideAO.Events > 0 {
			o := r.OutsideAO
			x.OutsideAO = &o
		}
		out = append(out, forkPALUpstreamRow(head, r.Usage, x))
	}
	return out
}

func forkPALHasRows(pal *palledger.Report) bool {
	return pal != nil && (len(pal.Rows) > 0 || len(pal.SessionRows) > 0)
}

// forkPALReadings recovers the key readings a host reconciled against.
func forkPALReadings(rec palledger.Reconciliation, host string) []palledger.KeyReading {
	var out []palledger.KeyReading
	for _, k := range rec.Keys {
		if k.Status != palledger.KeyReconciled || k.FetchedAt == nil {
			continue
		}
		r := palledger.KeyReading{KeyID: k.KeyID, FetchedAt: *k.FetchedAt, Host: host}
		for _, p := range k.Periods {
			switch p.Period {
			case palledger.PeriodDay:
				r.UsageDaily = p.KeyUsageUSD
			case palledger.PeriodWeek:
				r.UsageWeekly = p.KeyUsageUSD
			case palledger.PeriodMonth:
				r.UsageMonthly = p.KeyUsageUSD
			}
		}
		out = append(out, r)
	}
	return out
}

// forkPALFleet is the top-level "pal" of `ao usage report --fleet`: one
// reconciliation per OpenRouter key over every host's de-duplicated calls.
type forkPALFleet struct {
	Schema int `json:"schema"`
	// Hosts lists the hosts whose report carried PAL ledger data.
	Hosts []string `json:"hosts"`
	// Duplicates are calls another host's ledger already had (a shared
	// ledger directory); they count once, on the first host listed.
	Duplicates     int64                    `json:"duplicates"`
	Totals         palledger.Totals         `json:"totals"`
	Reconciliation palledger.Reconciliation `json:"reconciliation"`
}

// forkPALDedupeFleet de-duplicates the hosts' PAL calls in host order and
// rebuilds each host's PAL rows from the calls it keeps. It returns the
// fleet block, or nil when no host had PAL calls to merge.
func forkPALDedupeFleet(reads []*forkExtRead, projectID string) *forkPALFleet {
	fleet := &forkPALFleet{Schema: palledger.Schema, Hosts: []string{}}
	seen := map[[2]string]bool{}
	var all []palledger.Call
	var readings []palledger.KeyReading
	var ledgerFrom, ledgerUntil time.Time
	for _, rd := range reads {
		if rd == nil || rd.ext.PAL == nil {
			continue
		}
		pal := rd.ext.PAL
		// A host without a ledger can still hold the only key reading.
		hostReadings := forkPALReadings(pal.Reconciliation, rd.host)
		readings = append(readings, hostReadings...)
		if pal.Status != palledger.StatusOK {
			continue
		}
		if pal.Scan != nil {
			if pal.Scan.From.After(ledgerFrom) {
				ledgerFrom = pal.Scan.From
			}
			if ledgerUntil.IsZero() || pal.Scan.Until.Before(ledgerUntil) {
				ledgerUntil = pal.Scan.Until
			}
		}
		var kept []palledger.Call
		var dups int64
		for _, c := range pal.Calls {
			if c.GenerationID != "" {
				k := [2]string{c.KeyID, c.GenerationID}
				if seen[k] {
					dups++
					continue
				}
				seen[k] = true
			}
			c.Host = rd.host
			kept = append(kept, c)
		}
		w := palledger.Window{Since: rd.ext.Since, Until: rd.ext.Until, TimeZone: rd.ext.TimeZone, Resolution: rd.ext.Resolution}
		if w.TimeZone == "" {
			w.TimeZone = "UTC"
		}
		agg, err := palledger.Aggregate(kept, w, projectID)
		if err != nil {
			continue
		}
		pal.Aggregates = agg
		pal.Reconciliation = palledger.Reconcile(kept, hostReadings)
		pal.Calls = nil
		rd.palFleetDuplicates = dups
		rd.palRewritten = true
		fleet.Hosts = append(fleet.Hosts, rd.host)
		fleet.Duplicates += dups
		all = append(all, kept...)
	}
	if len(fleet.Hosts) == 0 {
		return nil
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].EndedAt.Before(all[j].EndedAt) })
	// Fleet totals over the window: every host reads the same window.
	var w palledger.Window
	for _, rd := range reads {
		if rd != nil && rd.palRewritten {
			w = palledger.Window{Since: rd.ext.Since, Until: rd.ext.Until, TimeZone: rd.ext.TimeZone, Resolution: rd.ext.Resolution}
			if w.TimeZone == "" {
				w.TimeZone = "UTC"
			}
			break
		}
	}
	if agg, err := palledger.Aggregate(all, w, projectID); err == nil {
		fleet.Totals = agg.Totals
	}
	// A period some host's ledger was not scanned over (it started before
	// that host's scan, or its reading is not before the scan's end) is
	// ledgerPartial.
	fleet.Reconciliation = palledger.ReconcileWithin(all, readings, ledgerFrom, ledgerUntil)
	return fleet
}

// forkPALRewriteExt replaces the "pal" block of a host's raw report-ext
// with the de-duplicated one (no calls).
func forkPALRewriteExt(rd *forkExtRead) {
	if rd == nil || !rd.palRewritten {
		return
	}
	var doc map[string]json.RawMessage
	if json.Unmarshal(rd.extRaw, &doc) != nil {
		return
	}
	pal := map[string]json.RawMessage{}
	_ = json.Unmarshal(mustJSON(rd.ext.PAL), &pal)
	pal["fleetDuplicates"] = mustJSON(rd.palFleetDuplicates)
	doc["pal"] = mustJSON(pal)
	rd.extRaw = mustJSON(doc)
}

// forkStripPALCalls drops the calls from a host's raw report-ext when the
// fleet merge did not use them.
func forkStripPALCalls(raw json.RawMessage) json.RawMessage {
	var doc map[string]json.RawMessage
	if json.Unmarshal(raw, &doc) != nil {
		return raw
	}
	var pal map[string]json.RawMessage
	if json.Unmarshal(doc["pal"], &pal) != nil || pal == nil {
		return raw
	}
	delete(pal, "calls")
	doc["pal"] = mustJSON(pal)
	return mustJSON(doc)
}
