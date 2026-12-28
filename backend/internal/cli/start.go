package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
)

// appBundleName is the macOS bundle directory name produced by electron-forge
// (spaced, per frontend/forge.config.ts).
const appBundleName = "Icosa Orchestrator.app"

// appStateFileName is the marker the desktop app writes under ~/.ao on every
// launch (spec §5). `ao start` is a read-only consumer of it.
const appStateFileName = "icosa-app-state.json"

// appState mirrors the app-written ~/.ao/app-state.json marker (spec §5). Only
// the desktop app writes it; `ao start` reads it as a fast-path hint and never
// trusts appPath without stat-ing it (invariant 2).
type appState struct {
	SchemaVersion    int    `json:"schemaVersion"`
	AppPath          string `json:"appPath"`
	Version          string `json:"version"`
	InstalledAt      string `json:"installedAt"`
	LastReconciledAt string `json:"lastReconciledAt"`
	InstallSource    string `json:"installSource"`
}

type startOptions struct {
	json   bool
	noWait bool
}

// startDaemonWait bounds how long `ao start` waits, after opening the app, for
// the app's daemon to answer /readyz. The app starts the daemon itself, so the
// wait only tells the caller whether the next `ao` command will work.
const startDaemonWait = 30 * time.Second

// startDaemonPoll is the gap between readiness checks during that wait.
const startDaemonPoll = 500 * time.Millisecond

// startResult is the JSON shape emitted with --json: what `ao start` resolved,
// whether it fetched, whether it opened, and the resulting bundle path.
type startResult struct {
	Resolved bool   `json:"resolved"`
	Fetched  bool   `json:"fetched"`
	Opened   bool   `json:"opened"`
	AppPath  string `json:"appPath"`
	// Daemon is the daemon state after the app was opened (ready, stopped,
	// not_ready, ...), omitted with --no-wait or when the app did not open.
	Daemon string `json:"daemon,omitempty"`
	// DaemonError is the last readiness error when the daemon is not ready.
	DaemonError string `json:"daemonError,omitempty"`
}

func newStartCommand(ctx *commandContext) *cobra.Command {
	opts := startOptions{}
	cmd := &cobra.Command{
		Use:   "start",
		Short: "Open the installed Icosa Orchestrator desktop app",
		Long:  "Open the installed Icosa Orchestrator desktop app. Automatic acquisition is disabled for this local build.",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if ctx.daemonHosted() {
				return cloudRefusal("ao start opens the desktop app; it is not available in Orchestrator Cloud")
			}
			return ctx.runStart(cmd.Context(), cmd, opts)
		},
	}
	ctx.bindJSON(cmd, &opts.json)
	cmd.Flags().BoolVar(&opts.noWait, "no-wait", false, "Exit right after opening the app instead of waiting for its daemon to be ready")
	return cmd
}

// runStart opens an existing local install. Missing installs fail without
// acquiring a release. It never blocks or supervises the launched app.
func (c *commandContext) runStart(ctx context.Context, cmd *cobra.Command, opts startOptions) error {
	out := cmd.OutOrStdout()
	res := startResult{}

	appPath := c.resolveApp()
	res.Resolved = appPath != ""

	if appPath == "" {
		return fmt.Errorf("local Icosa Orchestrator app is not installed; automatic acquisition is disabled for this local build")
	}
	res.AppPath = appPath

	if runtime.GOOS == "linux" {
		c.registerLinuxLinkHandler(ctx, cmd.ErrOrStderr(), appPath)
	}

	// npm-bootstrap means `ao start` itself downloaded the app. An app that was
	// already installed (Homebrew cask, dmg, installer) detects its own source;
	// passing npm-bootstrap for it recorded every cask install as npm.
	installedVia := ""
	if res.Fetched || downloadedByStart(appPath) {
		installedVia = "npm-bootstrap"
	}
	opened, err := c.openApp(ctx, appPath, installedVia)
	if err != nil {
		return err
	}
	res.Opened = opened

	var daemon daemonStatus
	var waitedFor time.Duration
	waited := opened && !opts.noWait
	if waited {
		began := c.deps.Now()
		daemon = c.waitForDaemonReady(ctx, startDaemonWait)
		waitedFor = c.deps.Now().Sub(began).Round(time.Second)
		// A cancelled wait says nothing about the daemon, in JSON as in text.
		if ctx.Err() == nil {
			res.Daemon = string(daemon.State)
			res.DaemonError = daemon.Error
		}
	}

	if opts.json {
		return writeJSON(out, res)
	}

	// "Opened the app" is only true after a launch; the npm notice applies
	// either way.
	if kind := c.cliInstallKind(); opened || kind == "npm" {
		c.printDeprecationNotice(out, kind)
	}
	if !opened {
		c.printManualOpen(out, appPath)
	}
	// A cancelled wait (the caller gave up) says nothing about the daemon.
	if waited && ctx.Err() == nil {
		printStartDaemonStatus(out, daemon, waitedFor)
	}
	return nil
}

// waitForDaemonReady polls the daemon the app starts until it is ready, the
// budget runs out, or ctx ends, and returns the last observed status. An
// inspection error is reported as a stopped daemon with that error.
func (c *commandContext) waitForDaemonReady(ctx context.Context, budget time.Duration) daemonStatus {
	deadline := c.deps.Now().Add(budget)
	for {
		st, err := c.inspectDaemon(ctx)
		if err != nil {
			st = daemonStatus{State: stateStopped, Error: err.Error()}
		}
		if st.State == stateReady || ctx.Err() != nil || !c.deps.Now().Before(deadline) {
			return st
		}
		c.deps.Sleep(startDaemonPoll)
	}
}

// printStartDaemonStatus tells the caller whether the daemon behind the app is
// ready, and when it is not, what state it is in and what to run next, so an
// `ao start` that opened the app but left the daemon stopped is not silent.
func printStartDaemonStatus(w io.Writer, st daemonStatus, waited time.Duration) {
	if st.State == stateReady {
		_, _ = fmt.Fprintf(w, "Orchestrator is running; its daemon is ready on port %d.\n", st.Port)
		return
	}
	reason := string(st.State)
	if st.Error != "" {
		reason += ": " + st.Error
	}
	_, _ = fmt.Fprintf(w, "The app is open, but its daemon is not ready after %s (%s).\n"+
		"If the app window is asking for something, answer it there. Then run `ao status` to check the daemon, or `ao doctor` to see why it stays down.\n",
		waited, reason)
}

// cliInstallKind reports where the running `ao` came from: "npm" for the
// frozen @aoagents/ao package, "app" for the copy bundled inside the desktop
// app (which the Homebrew cask and Settings' "Link" put on PATH as a symlink),
// or "" when the path tells neither.
func (c *commandContext) cliInstallKind() string {
	exe, err := c.deps.Executable()
	if err != nil || exe == "" {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return cliInstallKindForPath(exe)
}

func cliInstallKindForPath(exe string) string {
	p := strings.ReplaceAll(exe, `\`, "/")
	switch {
	case strings.Contains(p, "/node_modules/"):
		return "npm"
	case strings.Contains(p, ".app/Contents/Resources/daemon/"),
		strings.Contains(strings.ToLower(p), "/resources/daemon/"):
		return "app"
	default:
		return ""
	}
}

// downloadedByStart reports whether appPath is where an earlier `ao start`
// put the app it downloaded (macOS staging bundle, Linux AppImage), both under
// the Orchestrator state dir. A first launch can fail after the download; the
// next run then finds that copy already there and must still say npm-bootstrap.
// Windows installs to the same per-user path as the installer, so it cannot
// tell and relies on res.Fetched alone.
func downloadedByStart(appPath string) bool {
	if appPath == "" || runtime.GOOS == "windows" {
		return false
	}
	stateDir, err := aoStateDir()
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(filepath.Clean(stateDir), filepath.Clean(appPath))
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// resolveApp returns the path to a usable desktop bundle, or "" when none is
// found (spec §6.2). Resolution order is marker path -> stat -> known location
// scan, with one exception: on macOS a real bundle in /Applications outranks
// the marker. It still never compares versions (invariant 5).
//
// The exception exists because the marker is not authoritative about which copy
// the user wants. The app rewrites it on every launch, so a stale copy (the
// original download, one on a dmg) that got launched leaves the marker pointing
// at itself, and `ao start` would then keep reopening that copy instead of the
// install. /Applications is the one location the updater maintains, so prefer
// it and let the marker cover the rest (~/Applications, unusual layouts).
func (c *commandContext) resolveApp() string {
	if p := preferredAppPath(); p != "" && isUsableBundle(p) {
		return p
	}
	if p := c.markerAppPath(); p != "" && isUsableBundle(p) {
		return p
	}
	for _, p := range appScanLocations() {
		if isUsableBundle(p) {
			return p
		}
	}
	return ""
}

// preferredAppPath is the location that outranks the marker, or "" when the
// platform has none. A package var for the same reason as appScanLocations:
// tests point it at a temp bundle instead of the real system path.
var preferredAppPath = darwinApplicationsBundle

// darwinApplicationsBundle is /Applications/<bundle> on macOS, "" elsewhere.
// That is where Squirrel installs updates, so it is the copy actually kept
// current. Windows and Linux have no equivalent single maintained location, so
// they keep the original marker-first order.
func darwinApplicationsBundle() string {
	if runtime.GOOS != "darwin" {
		return ""
	}
	// Concatenated, not filepath.Join'd, to match knownAppLocations (and to keep
	// gocritic's filepathJoin check happy about the leading separator).
	return "/Applications/" + appBundleName
}

// appScanLocations is the known-location scan source. It is a package var so
// tests can point the scan at a temp bundle instead of real system paths.
var appScanLocations = knownAppLocations

// markerAppPath reads ~/.ao/app-state.json and returns its recorded appPath, or
// "" if the marker is missing/unreadable. It does not stat the path; callers do.
func (c *commandContext) markerAppPath() string {
	return c.markerAppPathForOS(runtime.GOOS)
}

func (c *commandContext) markerAppPathForOS(platform string) string {
	dir, err := aoStateDir()
	if err != nil {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(dir, appStateFileName))
	if err != nil {
		return ""
	}
	var st appState
	if err := json.Unmarshal(data, &st); err != nil {
		return ""
	}
	if name := forkAppFilename(platform); name == "" || filepath.Base(st.AppPath) != name {
		return ""
	}
	return st.AppPath
}

// aoStateDir resolves the canonical ~/.ao home, honoring AO_DATA_DIR exactly as
// the daemon's config does (the marker lives beside running.json under ~/.ao).
func aoStateDir() (string, error) {
	cfg, err := config.Load()
	if err != nil {
		return "", err
	}
	// running.json lives directly under ~/.ao; the marker sits beside it.
	return filepath.Dir(cfg.RunFilePath), nil
}

// knownAppLocations lists the platform's standard install paths to scan when the
// marker misses (covers website installs and stale markers, spec §6.2).
func knownAppLocations() []string {
	return knownAppLocationsForOS(runtime.GOOS)
}

func knownAppLocationsForOS(platform string) []string {
	switch platform {
	case "darwin":
		paths := []string{"/Applications/" + appBundleName}
		if home, err := os.UserHomeDir(); err == nil {
			paths = append(paths, filepath.Join(home, "Applications", appBundleName))
		}
		return paths
	case "windows":
		var paths []string
		// Default electron-builder NSIS per-user install (perMachine:false).
		if local := os.Getenv("LOCALAPPDATA"); local != "" {
			paths = append(paths, windowsInstalledExe(local))
		}
		// Per-machine fallback (if a user chose an all-users install).
		if pf := os.Getenv("ProgramFiles"); pf != "" {
			paths = append(paths, filepath.Join(pf, "Icosa Orchestrator", forkAppFilename("windows")))
		}
		return paths
	case "linux":
		paths := []string{linuxAppImagePath()}
		if home, err := os.UserHomeDir(); err == nil {
			paths = append(paths, filepath.Join(home, "Applications", forkAppFilename("linux")))
		}
		return paths
	default:
		return nil
	}
}

// windowsInstalledExe is the default per-user electron-builder NSIS install
// target for the app exe under %LOCALAPPDATA%.
func windowsInstalledExe(localAppData string) string {
	return filepath.Join(localAppData, "Programs", "Icosa Orchestrator", forkAppFilename("windows"))
}

// forkAppFilename is the identity shared by marker validation and install scans.
func forkAppFilename(platform string) string {
	switch platform {
	case "darwin":
		return appBundleName
	case "windows":
		return "icosa-orchestrator.exe"
	case "linux":
		return "icosa-orchestrator.AppImage"
	default:
		return ""
	}
}

// linuxAppImagePath is the local-distribution AppImage location beside running.json.
func linuxAppImagePath() string {
	dir, err := aoStateDir()
	if err != nil {
		return forkAppFilename("linux")
	}
	return filepath.Join(dir, forkAppFilename("linux"))
}

const linuxDesktopEntryName = "icosa-orchestrator.desktop"

// The same entry the AppImage writes on every start (frontend/src/main/linux-url-handler.ts).
// Fork: scheme seam (FORK.md). Only the fork scheme is registered (M7), never
// upstream's ao-app or ao.
var linuxURLSchemes = []string{"icosa-orchestrator"}

// registerLinuxLinkHandler makes an AppImage the handler for its links; a deb/rpm install
// keeps its package's registration. Best effort: the app repairs the handler when it starts.
func (c *commandContext) registerLinuxLinkHandler(ctx context.Context, stderr io.Writer, appPath string) {
	handlerPath := stableLinuxAppPath(ctx, appPath)
	if handlerPath == "" {
		_, _ = fmt.Fprintln(stderr, "Skipped the ao-app:// link handler: Orchestrator is running from a temporary AppImage mount. It registers the handler itself when it starts.")
		return
	}
	if !isAppImageFile(handlerPath) {
		return
	}
	// GLib checks the program exists before it un-escapes %%, so it ignores an entry whose path has a %.
	if strings.ContainsAny(handlerPath, "%\n\r") {
		_, _ = fmt.Fprintln(stderr, "Skipped the ao-app:// link handler: the AppImage's path holds a character a desktop entry cannot launch (% or a line break). Move or rename the AppImage to register it.")
		return
	}
	if err := c.registerLinuxProtocolHandler(ctx, handlerPath); err != nil {
		_, _ = fmt.Fprintf(stderr, "Could not register the ao-app:// link handler (Orchestrator retries when it starts): %v\n", err)
	}
}

// isAppImageFile reports whether p carries the AppImage magic (ELF with "AI" and the type at offset 8).
func isAppImageFile(p string) bool {
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	header := make([]byte, 11)
	if _, err := io.ReadFull(f, header); err != nil {
		return false
	}
	return string(header[:4]) == "\x7fELF" && header[8] == 'A' && header[9] == 'I' && (header[10] == 1 || header[10] == 2)
}

func isAppImageMountPath(p string) bool {
	dir := filepath.Dir(filepath.Clean(p))
	for _, part := range strings.Split(dir, string(filepath.Separator)) {
		if strings.HasPrefix(part, ".mount_") {
			return true
		}
	}
	return false
}

// stableLinuxAppPath maps a temporary AppImage mount path to the .AppImage file (APPIMAGE); "" when only the mount is known.
func stableLinuxAppPath(ctx context.Context, appPath string) string {
	if ctx.Err() != nil {
		return ""
	}
	if !isAppImageMountPath(appPath) {
		return appPath
	}
	appImage := os.Getenv("APPIMAGE")
	if appImage == "" || !filepath.IsAbs(appImage) || isAppImageMountPath(appImage) {
		return ""
	}
	if info, err := os.Stat(appImage); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return appImage
}

func linuxApplicationsDir() (string, error) {
	// A URL-scheme handler is OS integration metadata, not AO runtime state.
	// freedesktop.org requires desktop entries under XDG_DATA_HOME; keeping the
	// executable and all mutable AO data under ~/.ao is unchanged.
	if dataHome := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(dataHome) {
		return filepath.Join(dataHome, "applications"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home for Linux protocol registration: %w", err)
	}
	return filepath.Join(home, ".local", "share", "applications"), nil
}

// desktopExecPath quotes per the Desktop Entry spec's two layers: the quoting rule escapes
// " ` $ \ inside the quotes, then the string rule escapes every backslash again.
// Quotes only a path that needs them: xdg-open on Hyprland reads them as part of the file name.
func desktopExecPath(appPath string) string {
	if !strings.ContainsAny(appPath, " \t\n\"'`\\$<>~|&;*?#()%") {
		return appPath
	}
	quoted := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", "$", `\$`).Replace(appPath)
	return `"` + strings.ReplaceAll(strings.ReplaceAll(quoted, `\`, `\\`), "%", "%%") + `"`
}

func (c *commandContext) registerLinuxProtocolHandler(
	ctx context.Context,
	appPath string,
) error {
	applicationsDir, err := linuxApplicationsDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(applicationsDir, 0o750); err != nil {
		return fmt.Errorf("create Linux applications directory: %w", err)
	}
	entry := fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=Orchestrator
Exec=%s %%u
Terminal=false
NoDisplay=true
MimeType=%s
`, desktopExecPath(appPath), linuxMimeTypes())
	target := filepath.Join(applicationsDir, linuxDesktopEntryName)
	temporary := target + ".tmp"
	if err := os.WriteFile(temporary, []byte(entry), 0o600); err != nil {
		return fmt.Errorf("write Linux desktop entry: %w", err)
	}
	if err := os.Chmod(temporary, 0o644); err != nil { //nolint:gosec // G302: desktop entries must be world-readable
		_ = os.Remove(temporary)
		return fmt.Errorf("chmod Linux desktop entry: %w", err)
	}
	if err := os.Rename(temporary, target); err != nil {
		_ = os.Remove(temporary)
		return fmt.Errorf("install Linux desktop entry: %w", err)
	}
	for _, scheme := range linuxURLSchemes {
		if out, err := c.deps.CommandOutput(
			ctx,
			"xdg-mime",
			"default",
			linuxDesktopEntryName,
			"x-scheme-handler/"+scheme,
		); err != nil {
			return fmt.Errorf(
				"register %s URL handler with xdg-mime (install xdg-utils or use the .deb/.rpm package): %w: %s",
				scheme,
				err,
				out,
			)
		}
	}
	for _, scheme := range linuxURLSchemes {
		out, err := c.deps.CommandOutput(
			ctx,
			"xdg-mime",
			"query",
			"default",
			"x-scheme-handler/"+scheme,
		)
		if err != nil {
			return fmt.Errorf("verify %s URL handler: %w: %s", scheme, err, out)
		}
		if strings.TrimSpace(string(out)) != linuxDesktopEntryName {
			return fmt.Errorf(
				"verify %s URL handler: xdg-mime selected %q instead of %q",
				scheme,
				strings.TrimSpace(string(out)),
				linuxDesktopEntryName,
			)
		}
	}
	return nil
}

func linuxMimeTypes() string {
	var b strings.Builder
	for _, scheme := range linuxURLSchemes {
		b.WriteString("x-scheme-handler/" + scheme + ";")
	}
	return b.String()
}

// isUsableBundle reports whether p stats as a usable app bundle. On macOS a
// bundle is a directory; on Windows/Linux it is a regular file (the installed
// exe / the AppImage). The filesystem is the source of truth (invariant 2).
func isUsableBundle(p string) bool {
	if p == "" {
		return false
	}
	info, err := os.Stat(p)
	if err != nil {
		return false
	}
	if runtime.GOOS == "darwin" {
		return info.IsDir()
	}
	// Windows exe / Linux AppImage: must be a regular file, not a directory.
	return info.Mode().IsRegular()
}

// openApp launches the resolved bundle detached and reports whether it launched
// (spec §6.5). A non-empty installedVia is passed as --installed-via=<value> so
// the app can record the install source in its marker on first creation. It
// never waits on the app. A launch failure returns (false, nil) so the caller
// falls back to manual-open instructions.
func (c *commandContext) openApp(ctx context.Context, appPath, installedVia string) (bool, error) {
	var appArgs []string
	if installedVia != "" {
		appArgs = []string{"--installed-via=" + installedVia}
	}
	switch runtime.GOOS {
	case "darwin":
		// `open` returns immediately; --args forwards the rest to the app.
		openArgs := []string{appPath}
		if len(appArgs) > 0 {
			openArgs = append(openArgs, append([]string{"--args"}, appArgs...)...)
		}
		if out, err := c.deps.CommandOutput(ctx, "open", openArgs...); err != nil {
			return false, fmt.Errorf("open %s: %w: %s", appPath, err, out)
		}
		return true, nil
	case "windows", "linux":
		// No `open`-style launcher on these platforms; exec the bundle directly,
		// detached, so `ao start` does not block on the app. StartProcess uses
		// cmd.Start() + a detached SysProcAttr (see process.go).
		//
		// ponytail: on some Linux hosts the AppImage may need --no-sandbox; not
		// added here without evidence the bundled Electron requires it. If sandbox
		// launch failures appear, append "--no-sandbox" as the follow-up.
		err := c.deps.StartProcess(processStartConfig{
			Path: appPath,
			Args: appArgs,
		})
		if err != nil {
			// Treat a launch failure as "not opened" so the caller prints the
			// manual-open path rather than aborting the whole command.
			return false, nil //nolint:nilerr // launch failure is reported via the bool, not as an error
		}
		return true, nil
	default:
		return false, nil
	}
}

// printDeprecationNotice describes the local-distribution launch policy. The
// fork build has one policy whatever installed this ao, so kind is unused.
func (c *commandContext) printDeprecationNotice(w io.Writer, _ string) {
	_, _ = fmt.Fprint(w, "`ao start` opens an existing local Icosa Orchestrator install only.\n"+
		"Updates are managed locally. Automatic acquisition and updates are disabled.\n")
}

// printManualOpen tells the user how to open the bundle when `ao start` could
// not launch it for them (non-darwin, or a failed launch handled upstream).
func (c *commandContext) printManualOpen(w io.Writer, appPath string) {
	_, _ = fmt.Fprintf(w, "Could not open the app automatically. Open it manually: %s\n", appPath)
}
