package cli

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Fork: update seam (FORK.md, "ao update refuses"). Replaces upstream's
// TestUpdateRunsTheInstallerForAHostInstall: for every install shape upstream
// would update (host release, nightly, retained release, self-hosted with
// --upgrade, app-bundled), the fork's `ao update` refuses without reading a
// version or running anything, so no upstream installer URL is ever fetched.
func TestForkUpdateRefusesWithoutRunningAnything(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	release := filepath.Join(home, ".ao", "host", "releases", "20261211000000-1")
	daemonDir := filepath.Join(release, "resources", "daemon")
	if err := os.MkdirAll(daemonDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(daemonDir, "ao"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	current := filepath.Join(home, ".ao", "host", "current")
	if runtime.GOOS != "windows" {
		if err := os.Symlink(release, current); err != nil {
			t.Fatal(err)
		}
	}
	hostAO := filepath.Join(current, "resources", "daemon", "ao")
	service := filepath.Join(home, ".config", "systemd", "user", "ao-self-hosted.service")
	if runtime.GOOS == "darwin" {
		service = filepath.Join(home, "Library", "LaunchAgents", "dev.aoagents.self-hosted.plist")
	}

	for _, tc := range []struct {
		name, exe, version string
		selfHosted         bool
	}{
		{"stable host", hostAO, "0.15.3-icosa.0", false},
		{"nightly host", hostAO, "0.15.20-nightly.202612110641", false},
		{"self-hosted", hostAO, "0.15.3-icosa.0", true},
		{"self-hosted nightly", hostAO, "0.15.20-nightly.202612110641", true},
		{"app", filepath.Join(home, "app-ao"), "0.15.3-icosa.0", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.selfHosted {
				if err := os.MkdirAll(filepath.Dir(service), 0o750); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(service, nil, 0o600); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.Remove(service) })
			}
			var ran []string
			err := executeWithDeps(Deps{
				Out:        io.Discard,
				Err:        io.Discard,
				Executable: func() (string, error) { return tc.exe, nil },
				CommandOutput: func(_ context.Context, name string, args ...string) ([]byte, error) {
					ran = append(ran, name+" "+strings.Join(args, " "))
					return []byte(tc.version), nil
				},
				RunInteractiveCommand: func(_ context.Context, name, _ string, args []string, _ io.Reader, _, _ io.Writer) error {
					ran = append(ran, name+" "+strings.Join(args, " "))
					return nil
				},
			}, []string{"update"})
			var exit exitError
			if !errors.As(err, &exit) || exit.code != exitRefused || !strings.Contains(err.Error(), "Icosa") {
				t.Fatalf("err = %v, want the fork refusal (exit %d)", err, exitRefused)
			}
			if len(ran) != 0 {
				t.Fatalf("ao update ran %q; it must refuse before running anything", ran)
			}
			for _, cmd := range ran {
				if strings.Contains(cmd, "OrchestratorInc") || strings.Contains(cmd, "--upgrade") {
					t.Fatalf("ao update reached an upstream installer: %q", cmd)
				}
			}
		})
	}
}

// The refusal sits before every upstream step in update.go, so a sync that
// reorders the command or drops the seam fails here.
func TestForkUpdateSeamRunsFirst(t *testing.T) {
	src, err := os.ReadFile("update.go")
	if err != nil {
		t.Fatal(err)
	}
	body := string(src)
	seam := strings.Index(body, "if err := forkRefuseUpdate(); err != nil {")
	if seam < 0 {
		t.Fatal("update.go no longer calls forkRefuseUpdate")
	}
	for _, step := range []string{"ctx.installedByScript()", "ctx.deps.CommandOutput(", "ctx.deps.RunInteractiveCommand(", "installScriptURL, \"sh\"", "\"--upgrade\""} {
		if i := strings.Index(body, step); i >= 0 && i < seam {
			t.Errorf("%s runs before the fork refusal", step)
		}
	}
}
