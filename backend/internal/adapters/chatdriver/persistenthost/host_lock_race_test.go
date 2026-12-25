package persistenthost

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Concurrent hosts recovering one session from a stale launch lock must admit
// exactly one owner: each one that wins starts a provider on the same
// conversation. These tests race real processes (copies of the test binary)
// on temporary data dirs; no real AO data or provider is involved.

const (
	lockRaceDirEnv     = "AO_HOST_LOCK_RACE_DIR"
	lockRaceStartsEnv  = "AO_HOST_LOCK_RACE_STARTS"
	lockRaceReleaseEnv = "AO_HOST_LOCK_RACE_RELEASE"
	lockRaceSession    = "race"
	nonexistentPID     = 2147483647
)

// TestHostLockContender is a subprocess: on "go" it takes the launch lock,
// reports the outcome, and holds a won lock until its stdin closes.
func TestHostLockContender(t *testing.T) {
	dir := os.Getenv(lockRaceDirEnv)
	if dir == "" {
		t.Skip("subprocess only")
	}
	in := bufio.NewReader(os.Stdin)
	fmt.Println("ready")
	if _, err := in.ReadString('\n'); err != nil {
		return
	}
	release, err := acquireHostLock(dir, lockRaceSession)
	switch {
	case err == nil:
		defer release()
		fmt.Println("acquired")
	case errors.Is(err, ErrHostExists):
		fmt.Println("held")
	default:
		fmt.Println("error", err)
	}
	_, _ = io.Copy(io.Discard, in)
}

// TestHostRunContender is a subprocess: on "go" it runs a chat host whose
// provider is TestHostLockRaceProvider, and reports how Run ended.
func TestHostRunContender(t *testing.T) {
	dir := os.Getenv(lockRaceDirEnv)
	if dir == "" || os.Getenv(lockRaceStartsEnv) == "" {
		t.Skip("subprocess only")
	}
	in := bufio.NewReader(os.Stdin)
	fmt.Println("ready")
	if _, err := in.ReadString('\n'); err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	err := Run(ctx, Config{
		SessionID: lockRaceSession, DataDir: dir, Workdir: dir, Env: os.Environ(),
		Argv: []string{os.Args[0], "-test.run=^TestHostLockRaceProvider$"},
	})
	switch {
	case errors.Is(err, ErrHostExists):
		fmt.Println("held")
	case err != nil:
		fmt.Println("error", err)
	default:
		fmt.Println("done")
	}
}

// TestHostLockRaceProvider is the stub provider: it logs its start ("+pid"),
// stays up until the parent test creates the release file, and logs its exit
// ("-pid"). Staying up until every contender has reported keeps a contender
// that was still waiting for the guard from legitimately starting a second
// host after the first one finished, which a short-lived stub would count as
// a second start.
func TestHostLockRaceProvider(t *testing.T) {
	starts := os.Getenv(lockRaceStartsEnv)
	release := os.Getenv(lockRaceReleaseEnv)
	if starts == "" || release == "" || os.Getenv(lockRaceDirEnv) == "" {
		t.Skip("subprocess only")
	}
	logEvent := func(event string) {
		f, err := os.OpenFile(starts, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600) //nolint:gosec // test temp file.
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fmt.Fprintf(f, "%s%d\n", event, os.Getpid())
		_ = f.Close()
	}
	logEvent("+")
	defer logEvent("-")
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(release); err == nil {
			return
		}
	}
}

type lockContender struct {
	cmd    *exec.Cmd
	input  io.WriteCloser
	output *bufio.Reader
}

// startContenders starts n copies of the test binary running test, each ready
// to act on "go". Closing their stdin ends them.
func startContenders(t *testing.T, n int, test string, env ...string) []lockContender {
	t.Helper()
	var contenders []lockContender
	for range n {
		cmd := exec.Command(os.Args[0], "-test.run=^"+test+"$") //nolint:gosec // the test binary itself.
		cmd.Env = append(os.Environ(), env...)
		cmd.Stderr = os.Stderr
		input, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		output, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_ = input.Close()
			_ = cmd.Wait()
		})
		contenders = append(contenders, lockContender{cmd, input, bufio.NewReader(output)})
	}
	for _, c := range contenders {
		if line, err := c.output.ReadString('\n'); err != nil || line != "ready\n" {
			t.Fatalf("contender setup: %q %v", line, err)
		}
	}
	for _, c := range contenders {
		if _, err := fmt.Fprintln(c.input, "go"); err != nil {
			t.Fatal(err)
		}
	}
	return contenders
}

// writeStaleLock leaves the launch lock a dead or older host would: pid-only
// content, as every AO version writes it, dated recordedAt.
func writeStaleLock(t *testing.T, dataDir string, pid int, recordedAt time.Time) {
	t.Helper()
	dir, err := hostDir(dataDir, lockRaceSession)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path, _ := lockPath(dataDir, lockRaceSession)
	if err := os.WriteFile(path, []byte(strconv.Itoa(pid)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, recordedAt, recordedAt); err != nil {
		t.Fatal(err)
	}
}

type staleLockCase struct {
	name       string
	pid        int
	recordedAt time.Time
	owners     int // contenders that may win
	startTimes bool
}

func staleLockCases() []staleLockCase {
	return []staleLockCase{
		// The test process is alive but started after this lock was written, so
		// it reused the pid of the dead host that wrote it.
		{"reused", os.Getpid(), time.Now().Add(-time.Hour), 1, true},
		{"nonexistent", nonexistentPID, time.Now(), 1, false},
		// A live owner (the test process, which started before the lock) keeps it.
		{"live", os.Getpid(), time.Now(), 0, false},
	}
}

func skipWithoutStartTimes(t *testing.T, need bool) {
	t.Helper()
	if need && runtime.GOOS != "windows" && runtime.GOOS != "darwin" {
		t.Skip("process start times are only read on Windows and macOS")
	}
}

func TestConcurrentHostLockReclaimAdmitsOneOwner(t *testing.T) {
	for _, tc := range staleLockCases() {
		for _, n := range []int{2, 8} {
			t.Run(fmt.Sprintf("%s-%d", tc.name, n), func(t *testing.T) {
				skipWithoutStartTimes(t, tc.startTimes)
				dataDir := t.TempDir()
				writeStaleLock(t, dataDir, tc.pid, tc.recordedAt)
				contenders := startContenders(t, n, "TestHostLockContender", lockRaceDirEnv+"="+dataDir)
				// Every winner holds its lock until all have reported, so two
				// winners can't hide behind a release.
				var owners []int
				for _, c := range contenders {
					line, err := c.output.ReadString('\n')
					if err != nil {
						t.Fatal(err)
					}
					switch strings.TrimSpace(line) {
					case "acquired":
						owners = append(owners, c.cmd.Process.Pid)
					case "held":
					default:
						t.Fatalf("contender: %q", line)
					}
				}
				if len(owners) != tc.owners {
					t.Fatalf("%d owners %v, want %d", len(owners), owners, tc.owners)
				}
			})
		}
	}
}

func TestConcurrentHostRecoveryStartsOneProvider(t *testing.T) {
	for _, tc := range staleLockCases() {
		for _, n := range []int{2, 8} {
			t.Run(fmt.Sprintf("%s-%d", tc.name, n), func(t *testing.T) {
				skipWithoutStartTimes(t, tc.startTimes)
				dataDir := t.TempDir()
				writeStaleLock(t, dataDir, tc.pid, tc.recordedAt)
				starts := filepath.Join(dataDir, "starts")
				release := filepath.Join(dataDir, "release")
				contenders := startContenders(t, n, "TestHostRunContender",
					lockRaceDirEnv+"="+dataDir, lockRaceStartsEnv+"="+starts, lockRaceReleaseEnv+"="+release)
				results := make(chan string, n)
				for _, c := range contenders {
					go func() {
						line, _ := c.output.ReadString('\n')
						results <- strings.TrimSpace(line)
					}()
				}
				// Losers report at once; a winner's Run lasts until its provider
				// exits. Wait for every loser, then end the providers.
				var held, done int
				var outcomes []string
				collect := func(line string) {
					outcomes = append(outcomes, line)
					switch line {
					case "held":
						held++
					case "done":
						done++
					}
				}
				wait := time.After(15 * time.Second)
			losers:
				for held+done < n-tc.owners {
					select {
					case line := <-results:
						collect(line)
					case <-wait:
						t.Logf("only %d of %d contenders finished before release", held+done, n)
						break losers
					}
				}
				if err := os.WriteFile(release, nil, 0o600); err != nil {
					t.Fatal(err)
				}
				for len(outcomes) < n {
					select {
					case line := <-results:
						collect(line)
					case <-time.After(30 * time.Second):
						t.Fatalf("contenders did not finish: %v", outcomes)
					}
				}
				data, err := os.ReadFile(starts)
				if err != nil && !errors.Is(err, os.ErrNotExist) {
					t.Fatal(err)
				}
				events := strings.Fields(string(data))
				got, alive, maxAlive := 0, 0, 0
				for _, event := range events {
					if strings.HasPrefix(event, "+") {
						got++
						alive++
						maxAlive = max(maxAlive, alive)
					} else {
						alive--
					}
				}
				if maxAlive > 1 {
					t.Fatalf("%d providers alive at once; events %v", maxAlive, events)
				}
				if got != tc.owners || held+done != n {
					t.Fatalf("%d provider starts, want %d; outcomes %v", got, tc.owners, outcomes)
				}
			})
		}
	}
}

// Hosts in one process (a pool takes a lock per session) contend too.
func TestConcurrentHostLockReclaimInOneProcess(t *testing.T) {
	dataDir := t.TempDir()
	writeStaleLock(t, dataDir, nonexistentPID, time.Now())
	const n = 8
	start, hold := make(chan struct{}), make(chan struct{})
	var wg sync.WaitGroup
	// Winners hold their lock until every result is counted, so two winners
	// can't hide behind a release.
	errs := make(chan error, n)
	for range n {
		wg.Go(func() {
			<-start
			release, err := acquireHostLock(dataDir, lockRaceSession)
			errs <- err
			if err == nil {
				<-hold
				release()
			}
		})
	}
	close(start)
	owners := 0
	for range n {
		switch err := <-errs; {
		case err == nil:
			owners++
		case !errors.Is(err, ErrHostExists):
			close(hold)
			t.Fatal(err)
		}
	}
	close(hold)
	wg.Wait()
	if owners != 1 {
		t.Fatalf("%d owners in one process, want 1", owners)
	}
}

// Release removes only the lock its caller still owns.
func TestHostLockReleaseKeepsAnotherOwnersLock(t *testing.T) {
	dataDir := t.TempDir()
	release, err := acquireHostLock(dataDir, lockRaceSession)
	if err != nil {
		t.Fatal(err)
	}
	path, _ := lockPath(dataDir, lockRaceSession)
	other := strconv.Itoa(nonexistentPID-1) + "\n"
	if err := os.WriteFile(path, []byte(other), 0o600); err != nil {
		t.Fatal(err)
	}
	release()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("release removed another owner's lock: %v", err)
	}
	if string(got) != other {
		t.Fatalf("lock = %q, want %q", got, other)
	}
}

// TestHostGuardHolder is a subprocess: it holds the session's launch guard
// until its stdin closes.
func TestHostGuardHolder(t *testing.T) {
	dir := os.Getenv(lockRaceDirEnv)
	if dir == "" || os.Getenv("AO_HOST_GUARD_HOLDER") != "1" {
		t.Skip("subprocess only")
	}
	guard, err := lockHostGuard(dir, lockRaceSession, hostGuardWait)
	if err != nil {
		fmt.Println("error", err)
		return
	}
	defer func() { _ = guard.Release() }()
	fmt.Println("held")
	_, _ = io.Copy(io.Discard, os.Stdin)
}

// Another process holding the guard past its wait must neither stall release
// (callers release under a pool's mutex) nor make it give up: a lock left
// naming a live pool or daemon would block the session until that exits.
func TestHostLockReleaseOutlastsGuardContention(t *testing.T) {
	dataDir := t.TempDir()
	release, err := acquireHostLock(dataDir, lockRaceSession)
	if err != nil {
		t.Fatal(err)
	}
	holder := exec.Command(os.Args[0], "-test.run=^TestHostGuardHolder$") //nolint:gosec // the test binary itself.
	holder.Env = append(os.Environ(), lockRaceDirEnv+"="+dataDir, "AO_HOST_GUARD_HOLDER=1")
	holder.Stderr = os.Stderr
	input, err := holder.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := holder.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := holder.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = input.Close()
		_ = holder.Wait()
	})
	if line, err := bufio.NewReader(output).ReadString('\n'); err != nil || line != "held\n" {
		t.Fatalf("guard holder: %q %v", line, err)
	}
	started := time.Now()
	release()
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("release waited %v for a held guard", elapsed)
	}
	path, _ := lockPath(dataDir, lockRaceSession)
	time.Sleep(hostGuardWait + 500*time.Millisecond)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("lock removed without the guard: %v", err)
	}
	_ = input.Close()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("lock still held after the guard freed")
		}
	}
	again, err := acquireHostLock(dataDir, lockRaceSession)
	if err != nil {
		t.Fatalf("reacquire after release: %v", err)
	}
	again()
}

// Every lock this process writes holds its pid. A release that runs after the
// lock was removed (session cleanup) and taken again here must keep the newer
// lock.
func TestHostLockLateReleaseKeepsSamePIDReacquire(t *testing.T) {
	dataDir := t.TempDir()
	first, err := acquireHostLock(dataDir, lockRaceSession)
	if err != nil {
		t.Fatal(err)
	}
	path, _ := lockPath(dataDir, lockRaceSession)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	second, err := acquireHostLock(dataDir, lockRaceSession)
	if err != nil {
		t.Fatal(err)
	}
	first()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("late release removed the newer lock: %v", err)
	}
	second()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("release kept its own lock: %v", err)
	}
}
