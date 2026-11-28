package palledger

import "time"

// DisabledReason is shown while the reader is off (the default).
const DisabledReason = "PAL ledger reading is off; enable with `ao usage providers enable pal`"

// Reader answers the daemon's PAL ledger reads. It holds no state: every
// call scans the ledger again.
type Reader struct {
	// Enabled reports the opt-in switch (default off).
	Enabled func() bool
	// Dir resolves the ledger directory; nil uses Dir().
	Dir func() (string, error)
	// Now is the clock; nil uses time.Now.
	Now func() time.Time
}

// dir resolves the ledger directory; ok is false when it cannot.
func (r *Reader) dir() (dir string, ok bool) {
	resolve := Dir
	if r.Dir != nil {
		resolve = r.Dir
	}
	d, err := resolve()
	return d, err == nil && d != ""
}

func (r *Reader) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r *Reader) enabled() bool { return r != nil && r.Enabled != nil && r.Enabled() }

// Report reads the calls of the window and of the readings' reconciliation
// periods and builds the "pal" block. withCalls adds every scanned call.
func (r *Reader) Report(w Window, projectID string, readings []KeyReading, withCalls bool) (Report, error) {
	if !r.enabled() {
		return Empty(StatusDisabled, DisabledReason), nil
	}
	dir, ok := r.dir()
	if !ok {
		return Empty(StatusError, "cannot resolve the PAL usage ledger directory"), nil
	}
	from, until := w.Since, w.Until
	if withCalls {
		// The fleet merge reconciles every host's calls against any host's
		// reading of the key: send this week's and month's calls even when
		// this host holds no reading.
		// The scan runs through now as well, whatever the window: a
		// historical window must not cut off the calls another host's
		// current reading covers. Rows still use the window only.
		now := r.now()
		if f := ReconcileFrom(KeyReading{FetchedAt: now}); f.Before(from) {
			from = f
		}
		if end := now.Add(time.Nanosecond); end.After(until) {
			until = end
		}
	}
	for _, k := range readings {
		if f := ReconcileFrom(k); f.Before(from) {
			from = f
		}
		if end := k.FetchedAt.Add(time.Nanosecond); end.After(until) {
			until = end
		}
	}
	return Build(ReadDir(dir, from, until), w, projectID, readings, withCalls)
}

// Status is the PAL row of `ao usage providers status`: the switch, the
// ledger directory and this month's scan. It reads only local files.
type Status struct {
	Enabled bool `json:"enabled"`
	// State is ok, no-ledger, error or disabled.
	State      string     `json:"state"`
	Reason     string     `json:"reason,omitempty"`
	Dir        string     `json:"dir,omitempty"`
	Month      string     `json:"month,omitempty"`
	Files      int        `json:"files"`
	Calls      int64      `json:"calls"`
	Skipped    int64      `json:"skipped"`
	LastCallAt *time.Time `json:"lastCallAt,omitempty"`
}

// Status scans the current UTC month.
func (r *Reader) Status() Status {
	if !r.enabled() {
		return Status{State: StatusDisabled, Reason: DisabledReason}
	}
	dir, ok := r.dir()
	if !ok {
		return Status{Enabled: true, State: StatusError, Reason: "cannot resolve the PAL usage ledger directory"}
	}
	now := r.now().UTC()
	month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	s := ReadDir(dir, month, now.Add(time.Nanosecond))
	return Status{Enabled: true, State: s.Status, Reason: s.Reason, Dir: s.Dir, Month: month.Format("2006-01"),
		Files: s.Stats.Files, Calls: s.Stats.Calls, Skipped: s.Stats.Skipped(), LastCallAt: s.LastCallAt}
}
