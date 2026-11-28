package providers

import (
	"github.com/aoagents/agent-orchestrator/backend/internal/forkusage/palledger"
)

// PAL is the switch of the local PAL usage ledger reader (package
// palledger): opt-in like the polled providers, but it reads local files
// only and sends nothing.
const PAL = "pal"

// Switchable lists every opt-in switch: the polled providers and PAL.
var Switchable = []string{DeepSeek, OpenRouter, PAL}

// IsEnabled reports one opt-in switch from the provider-usage config
// (default off).
func IsEnabled(dataDir, name string) bool {
	on, _ := readConfig(dataDir)
	return on[name]
}

// ledgerRow is the pal row: the ledger reader's switch and this month's
// local scan. No key, no request.
func ledgerRow(st palledger.Status) Row {
	r := Row{Provider: PAL, Status: StatusOK, Ledger: &st}
	switch {
	case !st.Enabled:
		r.Status, r.Reason, r.Ledger = StatusDisabled, palledger.DisabledReason, nil
	case st.State != palledger.ScanOK:
		r.Status, r.Reason = StatusUnavailable, st.Reason
	}
	return r
}

// KeyReadings returns the OpenRouter key reading this service already
// holds (nil when polling is off or nothing was read yet). It never sends a
// request: a reading of any age is valid as of its fetchedAt.
func (s *Service) KeyReadings() []palledger.KeyReading {
	if !s.Enabled()[OpenRouter] {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.state[OpenRouter]
	if st.key == nil || st.fetchedAt == nil || st.keyID == "" {
		return nil
	}
	return []palledger.KeyReading{{
		KeyID: st.keyID, FetchedAt: st.fetchedAt.UTC(),
		UsageDaily: st.key.UsageDailyUSD, UsageWeekly: st.key.UsageWeeklyUSD, UsageMonthly: st.key.UsageMonthlyUSD,
	}}
}
