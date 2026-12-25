package processalive

import "time"

// startTimeSlack absorbs coarse timestamps: Windows stamps process creation
// and file writes from a system tick of up to about 16 ms.
const startTimeSlack = time.Second

// AliveSince reports whether pid is alive and its process already existed at
// recordedAt, when the owner wrote a record naming pid. The OS hands an exited
// process's pid to new processes, so a live pid whose process started after
// the record belongs to someone else, and the recorded owner is gone.
// Where the start time can't be read, this is Alive.
func AliveSince(pid int, recordedAt time.Time) bool {
	if !Alive(pid) {
		return false
	}
	started, ok := startTime(pid)
	return !ok || recordedAt.IsZero() || !started.After(recordedAt.Add(startTimeSlack))
}

// StartTime is the kernel's creation time for pid, where it can be read. It
// does not move with later wall-clock steps, so a record that stores it can
// be checked against the same value later.
func StartTime(pid int) (time.Time, bool) {
	if pid <= 0 {
		return time.Time{}, false
	}
	return startTime(pid)
}

// AliveAs reports whether pid is alive and is still the process whose
// StartTime was started. A different start time means the pid was reused.
// Where the start time can't be read now, this is Alive.
func AliveAs(pid int, started time.Time) bool {
	if !Alive(pid) {
		return false
	}
	now, ok := startTime(pid)
	return !ok || started.IsZero() || now.Equal(started)
}
