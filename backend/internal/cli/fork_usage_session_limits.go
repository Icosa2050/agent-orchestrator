package cli

import "time"

// forkLimitRead is the READ cell of a limit window. A window a session's reply
// reported has its own time, which can be days old: past today it has a date.
func forkLimitRead(w usageLimitWindow, fetchedAt, now time.Time) string {
	if w.ReadAt == nil {
		return fetchedAt.Local().Format("15:04")
	}
	at, today := w.ReadAt.Local(), now.Local()
	if at.Format(time.DateOnly) != today.Format(time.DateOnly) {
		return at.Format("Mon 02 Jan 15:04")
	}
	return at.Format("15:04")
}
