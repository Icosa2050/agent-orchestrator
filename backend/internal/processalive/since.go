package processalive

import "time"

// Windows stamps process and file times from a tick of up to about 16 ms.
const startTimeSlack = time.Second

// AliveSince reports whether pid is alive and started by recordedAt (unknown: alive).
func AliveSince(pid int, recordedAt time.Time) bool {
	if !Alive(pid) {
		return false
	}
	started, ok := startTime(pid)
	return !ok || recordedAt.IsZero() || !started.After(recordedAt.Add(startTimeSlack))
}

// StartTime is pid's kernel start time, which clock steps don't move.
func StartTime(pid int) (time.Time, bool) {
	if pid <= 0 {
		return time.Time{}, false
	}
	return startTime(pid)
}

// AliveAs reports whether pid is alive and still started at started (unknown: alive).
func AliveAs(pid int, started time.Time) bool {
	if !Alive(pid) {
		return false
	}
	now, ok := startTime(pid)
	return !ok || started.IsZero() || now.Equal(started)
}
