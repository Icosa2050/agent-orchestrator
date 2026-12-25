//go:build !windows && !darwin

package processalive

import "time"

// Linux start times are boot ticks; their wall-clock value moves with clock steps.
func startTime(int) (time.Time, bool) { return time.Time{}, false }
