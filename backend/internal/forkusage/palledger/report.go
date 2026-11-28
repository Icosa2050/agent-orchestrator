package palledger

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Schema is the version of the report's "pal" JSON block.
const Schema = 1

// Fixed labels of PAL rows.
const (
	Harness   = "pal"
	Provider  = "openrouter"
	Source    = "pal-ledger"
	CostBasis = "provider-reported"
	// OutsideAOLabel names the bucket of calls without an AO session.
	OutsideAOLabel = "PAL / outside AO"
)

// Attributions of a session row.
const (
	AttributionSession   = "ao-session"
	AttributionOutsideAO = "outside-ao"
)

// Report states.
const (
	StatusOK       = "ok"
	StatusDisabled = "disabled"
	StatusNoLedger = ScanNoLedger
	StatusError    = ScanError
)

// PresetPrefix marks an OpenRouter preset model ("@preset/<slug>").
const PresetPrefix = "@preset/"

// Usage sums a set of calls.
type Usage struct {
	Events int64 `json:"events"`
	// PricedEvents carry a provider-reported cost.
	PricedEvents     int64 `json:"pricedEvents"`
	PromptTokens     int64 `json:"promptTokens"`
	CachedTokens     int64 `json:"cachedTokens"`
	CompletionTokens int64 `json:"completionTokens"`
	ReasoningTokens  int64 `json:"reasoningTokens"`
	// CostNanos sums usage.cost of the priced events (nano-USD).
	CostNanos int64 `json:"costNanos"`
	// CostMissingEvents have no cost in the ledger ("cost-missing").
	CostMissingEvents int64 `json:"costMissingEvents"`
	ErrorEvents       int64 `json:"errorEvents"`
	BYOKEvents        int64 `json:"byokEvents"`
}

func (u *Usage) addCall(c Call) {
	u.Events++
	u.PromptTokens += c.PromptTokens
	u.CachedTokens += c.CachedTokens
	u.CompletionTokens += c.CompletionTokens
	u.ReasoningTokens += c.ReasoningTokens
	if c.CostNanos != nil {
		u.PricedEvents++
		u.CostNanos += *c.CostNanos
	} else {
		u.CostMissingEvents++
	}
	if c.Status == "error" {
		u.ErrorEvents++
	}
	if c.IsBYOK != nil && *c.IsBYOK {
		u.BYOKEvents++
	}
}

// BillingStatus is "provider-reported" when every event has a cost,
// "cost-missing" when none has, "partial" otherwise.
func (u Usage) BillingStatus() string {
	switch {
	case u.CostMissingEvents == 0:
		return CostBasis
	case u.PricedEvents == 0:
		return "cost-missing"
	default:
		return "partial"
	}
}

// PeriodRow is one period's PAL calls for one requested model.
type PeriodRow struct {
	Period        string   `json:"period"`
	Harness       string   `json:"harness"`
	Model         string   `json:"model"`
	ServedModels  []string `json:"servedModels"`
	BillingStatus string   `json:"billingStatus"`
	Usage
	// OutsideAO is the part of the row without an AO session.
	OutsideAO Usage `json:"outsideAo"`
}

// SessionRow is one AO session's PAL calls for one model over the window,
// or (attribution outside-ao, sessionId "") the calls of one MCP client
// kind without an AO session.
type SessionRow struct {
	SessionID     string   `json:"sessionId"`
	ProjectID     string   `json:"projectId,omitempty"`
	Attribution   string   `json:"attribution"`
	Client        string   `json:"client,omitempty"`
	Harness       string   `json:"harness"`
	Model         string   `json:"model"`
	ServedModels  []string `json:"servedModels"`
	BillingStatus string   `json:"billingStatus"`
	Usage
}

// ServedModel is the calls of a requested model that a concrete model served.
type ServedModel struct {
	Model string `json:"model"`
	Usage
}

// ModelTotal is every PAL call for one requested model (slug or preset).
type ModelTotal struct {
	Model string `json:"model"`
	// Preset is the preset slug when Model is "@preset/<slug>".
	Preset string `json:"preset,omitempty"`
	// Served splits the calls by the model OpenRouter answered with; the
	// requested model itself when OpenRouter reported no other.
	Served []ServedModel `json:"served"`
	Usage
	InAO      Usage `json:"inAo"`
	OutsideAO Usage `json:"outsideAo"`
}

// Totals sum the PAL calls in the window.
type Totals struct {
	Usage
	InAO      Usage `json:"inAo"`
	OutsideAO Usage `json:"outsideAo"`
	// OutsideAOByClient splits outsideAo by MCP client kind.
	OutsideAOByClient map[string]Usage `json:"outsideAoByClient"`
}

// Window is the report window (the upstream report's).
type Window struct {
	Since      time.Time
	Until      time.Time
	TimeZone   string
	Resolution string // "day" or "hour"
}

// Aggregates are the window's PAL rows.
type Aggregates struct {
	Rows        []PeriodRow  `json:"rows"`
	SessionRows []SessionRow `json:"sessionRows"`
	Models      []ModelTotal `json:"models"`
	// SessionCosts is the PAL usage per AO session id (all models).
	SessionCosts map[string]Usage `json:"sessionCosts"`
	Totals       Totals           `json:"totals"`
}

// InWindow reports whether c ended in w.
func (w Window) InWindow(c Call) bool {
	return !c.EndedAt.Before(w.Since) && c.EndedAt.Before(w.Until)
}

// Aggregate builds the window's rows from calls (calls outside the window
// are ignored). Periods use the reply instant (endedAt) in the window's time
// zone, like the upstream report. With projectID set only calls tagged with
// that AO project count; calls outside AO have no project.
func Aggregate(calls []Call, w Window, projectID string) (Aggregates, error) {
	loc, err := time.LoadLocation(w.TimeZone)
	if err != nil {
		return Aggregates{}, fmt.Errorf("report time zone %q: %w", w.TimeZone, err)
	}
	layout := "2006-01-02"
	if w.Resolution == "hour" {
		layout = "2006-01-02T15:00"
	}
	out := Aggregates{Rows: []PeriodRow{}, SessionRows: []SessionRow{}, Models: []ModelTotal{}, SessionCosts: map[string]Usage{},
		Totals: Totals{OutsideAOByClient: map[string]Usage{}}}
	type rowKey struct{ period, model string }
	type sessionKey struct{ session, client, model string }
	rows := map[rowKey]*PeriodRow{}
	rowServed := map[rowKey]map[string]bool{}
	sessions := map[sessionKey]*SessionRow{}
	sessionServed := map[sessionKey]map[string]bool{}
	models := map[string]*ModelTotal{}
	served := map[string]map[string]*ServedModel{}
	for _, c := range calls {
		if !w.InWindow(c) || (projectID != "" && c.ProjectID != projectID) {
			continue
		}
		inAO := c.SessionID != ""
		servedAs := c.ServedModel
		if servedAs == "" {
			servedAs = c.Model
		}

		rk := rowKey{c.EndedAt.In(loc).Format(layout), c.Model}
		r := rows[rk]
		if r == nil {
			r = &PeriodRow{Period: rk.period, Harness: Harness, Model: c.Model}
			rows[rk], rowServed[rk] = r, map[string]bool{}
		}
		r.addCall(c)
		rowServed[rk][servedAs] = true
		if !inAO {
			r.OutsideAO.addCall(c)
		}

		sk := sessionKey{session: c.SessionID, model: c.Model}
		if !inAO {
			sk.client = c.Client
		}
		s := sessions[sk]
		if s == nil {
			s = &SessionRow{SessionID: c.SessionID, ProjectID: c.ProjectID, Attribution: AttributionSession, Harness: Harness, Model: c.Model}
			if !inAO {
				s.Attribution, s.Client = AttributionOutsideAO, c.Client
			}
			sessions[sk], sessionServed[sk] = s, map[string]bool{}
		}
		if s.ProjectID == "" {
			s.ProjectID = c.ProjectID
		}
		s.addCall(c)
		sessionServed[sk][servedAs] = true

		m := models[c.Model]
		if m == nil {
			m = &ModelTotal{Model: c.Model}
			if strings.HasPrefix(c.Model, PresetPrefix) {
				m.Preset = strings.TrimPrefix(c.Model, PresetPrefix)
			}
			models[c.Model], served[c.Model] = m, map[string]*ServedModel{}
		}
		m.addCall(c)
		sm := served[c.Model][servedAs]
		if sm == nil {
			sm = &ServedModel{Model: servedAs}
			served[c.Model][servedAs] = sm
		}
		sm.addCall(c)

		t := &out.Totals
		t.addCall(c)
		if inAO {
			m.InAO.addCall(c)
			t.InAO.addCall(c)
			u := out.SessionCosts[c.SessionID]
			u.addCall(c)
			out.SessionCosts[c.SessionID] = u
		} else {
			m.OutsideAO.addCall(c)
			t.OutsideAO.addCall(c)
			u := t.OutsideAOByClient[c.Client]
			u.addCall(c)
			t.OutsideAOByClient[c.Client] = u
		}
	}
	for k, r := range rows {
		r.ServedModels, r.BillingStatus = sortedKeys(rowServed[k]), r.Usage.BillingStatus()
		out.Rows = append(out.Rows, *r)
	}
	sort.Slice(out.Rows, func(i, j int) bool {
		a, b := out.Rows[i], out.Rows[j]
		if a.Period != b.Period {
			return a.Period < b.Period
		}
		return a.Model < b.Model
	})
	for k, s := range sessions {
		s.ServedModels, s.BillingStatus = sortedKeys(sessionServed[k]), s.Usage.BillingStatus()
		out.SessionRows = append(out.SessionRows, *s)
	}
	sort.Slice(out.SessionRows, func(i, j int) bool {
		a, b := out.SessionRows[i], out.SessionRows[j]
		if a.CostNanos != b.CostNanos {
			return a.CostNanos > b.CostNanos
		}
		for _, p := range [][2]string{{a.SessionID, b.SessionID}, {a.Client, b.Client}, {a.Model, b.Model}} {
			if p[0] != p[1] {
				return p[0] < p[1]
			}
		}
		return false
	})
	for name, m := range models {
		m.Served = []ServedModel{}
		for _, sm := range served[name] {
			m.Served = append(m.Served, *sm)
		}
		sort.Slice(m.Served, func(i, j int) bool {
			if m.Served[i].CostNanos != m.Served[j].CostNanos {
				return m.Served[i].CostNanos > m.Served[j].CostNanos
			}
			return m.Served[i].Model < m.Served[j].Model
		})
		out.Models = append(out.Models, *m)
	}
	sort.Slice(out.Models, func(i, j int) bool {
		if out.Models[i].CostNanos != out.Models[j].CostNanos {
			return out.Models[i].CostNanos > out.Models[j].CostNanos
		}
		return out.Models[i].Model < out.Models[j].Model
	})
	return out, nil
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// KeyReading is an OpenRouter /api/v1/key reading the provider polling
// already holds: the key id and the key's UTC-period usage at FetchedAt.
type KeyReading struct {
	KeyID        string
	FetchedAt    time.Time
	UsageDaily   *json.Number
	UsageWeekly  *json.Number
	UsageMonthly *json.Number
	// Host is the host that read it (fleet merge).
	Host string
}

// Reconciliation periods.
const (
	PeriodDay   = "day"
	PeriodWeek  = "week"
	PeriodMonth = "month"
)

// ReconcileRule explains the reconciliation.
const ReconcileRule = "per OpenRouter key id: the key's usage for the UTC day, week (from Monday) and month at the reading's " +
	"fetchedAt, against the provider-reported cost of the ledger calls with the same key id that ended in that period up to " +
	"fetchedAt. coveredNanos is in both; uncoveredNanos is key spend the ledgers read here do not explain (other hosts, " +
	"other tools, calls PAL could not log); ledgerExceedsKeyNanos is ledger cost the key reading does not show yet. " +
	"Covered and uncovered are two views of the same key spend: never add them to the PAL rows."

// ReconPeriod reconciles one UTC period of one key.
type ReconPeriod struct {
	Period string    `json:"period"`
	From   time.Time `json:"from"`
	Until  time.Time `json:"until"`
	// KeyUsageUSD is OpenRouter's number as reported; KeyUsageNanos the
	// same in nano-USD. Nil when the reading has no such field.
	KeyUsageUSD   *json.Number `json:"keyUsageUsd"`
	KeyUsageNanos *int64       `json:"keyUsageNanos"`
	LedgerCalls   int64        `json:"ledgerCalls"`
	// LedgerCostNanos sums the calls' provider-reported cost.
	LedgerCostNanos       int64  `json:"ledgerCostNanos"`
	LedgerCostMissing     int64  `json:"ledgerCostMissingCalls"`
	CoveredNanos          *int64 `json:"coveredNanos"`
	UncoveredNanos        *int64 `json:"uncoveredNanos"`
	LedgerExceedsKeyNanos int64  `json:"ledgerExceedsKeyNanos"`
	// LedgerPartial: some ledger read here was not scanned over the whole
	// period up to the reading (fleet: a host's scan began later or ended
	// earlier), so ledgerCostNanos may be low and uncoveredNanos high.
	LedgerPartial bool `json:"ledgerPartial,omitempty"`
}

// KeyReconStatus values.
const (
	KeyReconciled = "reconciled"
	KeyNoReading  = "no-key-reading"
)

// KeyRecon is one key id seen in the ledger or the key readings.
type KeyRecon struct {
	KeyID  string `json:"keyId"`
	Status string `json:"status"`
	// FetchedAt is the reading's time; ReadOn the hosts that read the key.
	FetchedAt *time.Time `json:"fetchedAt,omitempty"`
	ReadOn    []string   `json:"readOn,omitempty"`
	// LedgerHosts are the hosts whose ledgers had calls with this key
	// (fleet merge only).
	LedgerHosts []string      `json:"ledgerHosts,omitempty"`
	Periods     []ReconPeriod `json:"periods"`
}

// Reconciliation is the ledger against the OpenRouter key readings.
type Reconciliation struct {
	Rule string     `json:"rule"`
	Keys []KeyRecon `json:"keys"`
}

// ReconcileFrom is the earliest call instant reconciling against r needs:
// the start of the UTC week or month of FetchedAt, whichever is earlier.
func ReconcileFrom(r KeyReading) time.Time {
	ps := periods(r.FetchedAt)
	if ps[2].From.Before(ps[1].From) {
		return ps[2].From
	}
	return ps[1].From
}

type span struct {
	Name     string
	From, To time.Time
}

// periods are the UTC day, week (Monday) and month containing t.
func periods(t time.Time) [3]span {
	t = t.UTC()
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	week := day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7))
	month := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
	return [3]span{{PeriodDay, day, t}, {PeriodWeek, week, t}, {PeriodMonth, month, t}}
}

func usdNanos(n *json.Number) *int64 {
	if n == nil {
		return nil
	}
	f, err := strconv.ParseFloat(string(*n), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || math.Abs(f) > 1e9 {
		return nil
	}
	v := int64(math.Round(f * 1e9))
	return &v
}

// Reconcile compares calls with the key readings, per key id. The newest
// reading of each key wins (fleet: the same key read on several hosts is
// one key). Keys that only the ledger knows are listed with status
// no-key-reading and no periods.
func Reconcile(calls []Call, readings []KeyReading) Reconciliation {
	return ReconcileWithin(calls, readings, time.Time{}, time.Time{})
}

// ReconcileWithin is Reconcile for ledgers scanned only over
// [ledgerFrom, ledgerUntil): periods starting before ledgerFrom, or whose
// reading is not before ledgerUntil, are marked ledgerPartial. Zero values
// mean no bound.
func ReconcileWithin(calls []Call, readings []KeyReading, ledgerFrom, ledgerUntil time.Time) Reconciliation {
	rec := Reconciliation{Rule: ReconcileRule, Keys: []KeyRecon{}}
	type agg struct {
		reading *KeyReading
		readOn  map[string]bool
		hosts   map[string]bool
	}
	keys := map[string]*agg{}
	get := func(id string) *agg {
		a := keys[id]
		if a == nil {
			a = &agg{readOn: map[string]bool{}, hosts: map[string]bool{}}
			keys[id] = a
		}
		return a
	}
	for i := range readings {
		r := readings[i]
		if r.KeyID == "" {
			continue
		}
		a := get(r.KeyID)
		if r.Host != "" {
			a.readOn[r.Host] = true
		}
		if a.reading == nil || r.FetchedAt.After(a.reading.FetchedAt) {
			a.reading = &r
		}
	}
	for _, c := range calls {
		if c.KeyID == "" {
			continue
		}
		a := get(c.KeyID)
		if c.Host != "" {
			a.hosts[c.Host] = true
		}
	}
	for id, a := range keys {
		k := KeyRecon{KeyID: id, Status: KeyNoReading, Periods: []ReconPeriod{}, ReadOn: sortedKeys(a.readOn), LedgerHosts: sortedKeys(a.hosts)}
		if len(k.ReadOn) == 0 {
			k.ReadOn = nil
		}
		if len(k.LedgerHosts) == 0 {
			k.LedgerHosts = nil
		}
		if r := a.reading; r != nil {
			at := r.FetchedAt.UTC()
			k.Status, k.FetchedAt = KeyReconciled, &at
			for i, p := range periods(at) {
				usd := [3]*json.Number{r.UsageDaily, r.UsageWeekly, r.UsageMonthly}[i]
				rp := ReconPeriod{Period: p.Name, From: p.From, Until: p.To, KeyUsageUSD: usd, KeyUsageNanos: usdNanos(usd),
					LedgerPartial: p.From.Before(ledgerFrom) || (!ledgerUntil.IsZero() && !p.To.Before(ledgerUntil))}
				for _, c := range calls {
					if c.KeyID != id || c.EndedAt.Before(p.From) || c.EndedAt.After(p.To) {
						continue
					}
					rp.LedgerCalls++
					if c.CostNanos != nil {
						rp.LedgerCostNanos += *c.CostNanos
					} else {
						rp.LedgerCostMissing++
					}
				}
				if key := rp.KeyUsageNanos; key != nil {
					covered := min(rp.LedgerCostNanos, max(*key, 0))
					uncovered := max(*key-covered, 0)
					rp.CoveredNanos, rp.UncoveredNanos = &covered, &uncovered
					rp.LedgerExceedsKeyNanos = rp.LedgerCostNanos - covered
				}
				k.Periods = append(k.Periods, rp)
			}
		}
		rec.Keys = append(rec.Keys, k)
	}
	sort.Slice(rec.Keys, func(i, j int) bool {
		a, b := rec.Keys[i], rec.Keys[j]
		if (a.Status == KeyReconciled) != (b.Status == KeyReconciled) {
			return a.Status == KeyReconciled
		}
		return a.KeyID < b.KeyID
	})
	return rec
}

// Report is the "pal" block of the report extension.
type Report struct {
	Schema    int    `json:"schema"`
	Status    string `json:"status"`
	Reason    string `json:"reason,omitempty"`
	Provider  string `json:"provider"`
	Harness   string `json:"harness"`
	Source    string `json:"source"`
	CostBasis string `json:"costBasis"`
	Currency  string `json:"currency"`
	// Scan is what the ledger read saw; nil when the reader is off.
	Scan *Scan `json:"scan,omitempty"`
	Aggregates
	Reconciliation Reconciliation `json:"reconciliation"`
	// Calls are every scanned call (window and reconciliation range); only
	// when asked for (the fleet merge de-duplicates across hosts with them).
	Calls []Call `json:"calls,omitempty"`
}

// Empty is a report with no rows.
func Empty(status, reason string) Report {
	return Report{Schema: Schema, Status: status, Reason: reason, Provider: Provider, Harness: Harness, Source: Source,
		CostBasis: CostBasis, Currency: "USD",
		Aggregates: Aggregates{Rows: []PeriodRow{}, SessionRows: []SessionRow{}, Models: []ModelTotal{},
			SessionCosts: map[string]Usage{}, Totals: Totals{OutsideAOByClient: map[string]Usage{}}},
		Reconciliation: Reconciliation{Rule: ReconcileRule, Keys: []KeyRecon{}}}
}

// Build assembles the report from one scan.
func Build(scan Scan, w Window, projectID string, readings []KeyReading, withCalls bool) (Report, error) {
	rep := Empty(StatusOK, "")
	rep.Scan = &scan
	switch scan.Status {
	case ScanNoLedger:
		rep.Status, rep.Reason = StatusNoLedger, scan.Reason
	case ScanError:
		rep.Status, rep.Reason = StatusError, scan.Reason
	}
	agg, err := Aggregate(scan.Calls, w, projectID)
	if err != nil {
		return Report{}, err
	}
	rep.Aggregates = agg
	rep.Reconciliation = Reconcile(scan.Calls, readings)
	if withCalls {
		rep.Calls = append([]Call{}, scan.Calls...)
	}
	return rep, nil
}
