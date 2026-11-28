// Package palledger is the fork-owned (Icosa2050, see FORK.md "Usage seams")
// read-only reader of the PAL MCP server's OpenRouter usage ledger (PAL fork
// Icosa2050/pal-mcp-server, utils/usage_ledger.py). PAL appends one JSON
// line per billed OpenRouter response to its own per-process file
//
//	<dir>/YYYY-MM/<host>-<pid>-<process-start>[-r<N>].jsonl
//
// (month of the reply instant ts_end, UTC; dir ~/.pal/usage or
// PAL_USAGE_LEDGER_DIR). AO never writes there and keeps no copy and no
// offset: every read scans the month directories covering the requested
// window, so a crash, a rewrite or a truncation only changes what the next
// read sees. Lines are de-duplicated by (key_id, generation_id).
//
// The reader is opt-in (`ao usage providers enable pal`, default off) and
// sends nothing anywhere. Costs are OpenRouter's own usage.cost as PAL
// logged it ("provider-reported"). Reconciliation against the OpenRouter
// key's daily/weekly/monthly usage uses the reading the provider polling
// (package providers) already holds; this package makes no request.
package palledger

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Limits of one read.
const (
	// MaxLineBytes bounds one ledger line; longer lines are skipped.
	MaxLineBytes = 16 << 10
	// MaxFileBytes bounds one ledger file; larger files are skipped.
	MaxFileBytes = 64 << 20
	// LedgerVersion is the ledger line version ("v") this reader knows.
	LedgerVersion = 1
	// maxFiles bounds the files of one month directory.
	maxFiles = 10_000
	// MaxScanBytes bounds the bytes one read opens over all files; files
	// past it are skipped and counted (budgetSkippedFiles).
	MaxScanBytes = 512 << 20
)

// EnvDir is PAL's own override of the ledger directory; AO honours it when
// the daemon's environment sets it.
const EnvDir = "PAL_USAGE_LEDGER_DIR"

// DefaultDir is PAL's default ledger directory, relative to the home dir.
const DefaultDir = "~/.pal/usage"

var monthDirRE = regexp.MustCompile(`^\d{4}-\d{2}$`)

// Dir resolves the ledger directory like PAL does: PAL_USAGE_LEDGER_DIR
// (with ~ expanded), else ~/.pal/usage.
func Dir() (string, error) {
	raw := strings.TrimSpace(os.Getenv(EnvDir))
	if raw == "" {
		raw = DefaultDir
	}
	if raw == "~" || strings.HasPrefix(raw, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		raw = filepath.Join(home, strings.TrimPrefix(raw, "~"))
	}
	return filepath.Clean(raw), nil
}

// DisplayDir shortens dir for output, so outputs never carry an absolute
// path (and with it the user's name): ~/... under the home directory, else
// ".../<last element>".
func DisplayDir(dir string) string {
	home, err := os.UserHomeDir()
	if err == nil && home != "" {
		if dir == home {
			return "~"
		}
		if rel, err := filepath.Rel(home, dir); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel) {
			return "~/" + filepath.ToSlash(rel)
		}
	}
	return ".../" + filepath.Base(dir)
}

// Call is one billed OpenRouter call from the ledger.
type Call struct {
	KeyID        string    `json:"keyId"`
	GenerationID string    `json:"generationId"`
	StartedAt    time.Time `json:"startedAt"`
	EndedAt      time.Time `json:"endedAt"`
	// Model is the model PAL asked for: an OpenRouter slug or a preset
	// ("@preset/<slug>"). ServedModel is the model OpenRouter answered
	// with when it differs (a preset resolved to a concrete model).
	Model            string `json:"model"`
	ServedModel      string `json:"servedModel,omitempty"`
	Tool             string `json:"tool,omitempty"`
	Client           string `json:"client"`
	SessionID        string `json:"sessionId,omitempty"`
	ProjectID        string `json:"projectId,omitempty"`
	PromptTokens     int64  `json:"promptTokens"`
	CachedTokens     int64  `json:"cachedTokens"`
	CompletionTokens int64  `json:"completionTokens"`
	ReasoningTokens  int64  `json:"reasoningTokens"`
	// CostNanos is usage.cost in nano-USD; nil when PAL logged no cost.
	CostNanos *int64 `json:"costNanos"`
	IsBYOK    *bool  `json:"isByok,omitempty"`
	Status    string `json:"status"`
	// Host is set by the fleet merge: the host whose ledger had the call.
	Host string `json:"host,omitempty"`
}

// line is one ledger line as PAL writes it. Unknown fields are ignored so a
// newer PAL with extra fields still reads.
type line struct {
	V                *int     `json:"v"`
	TSStart          *string  `json:"ts_start"`
	TSEnd            *string  `json:"ts_end"`
	GenerationID     *string  `json:"generation_id"`
	KeyID            *string  `json:"key_id"`
	Model            *string  `json:"model"`
	ServedModel      *string  `json:"served_model"`
	Tool             *string  `json:"tool"`
	Client           *string  `json:"client"`
	AOSessionID      *string  `json:"ao_session_id"`
	AOProjectID      *string  `json:"ao_project_id"`
	PromptTokens     *int64   `json:"prompt_tokens"`
	CachedTokens     *int64   `json:"cached_tokens"`
	CompletionTokens *int64   `json:"completion_tokens"`
	ReasoningTokens  *int64   `json:"reasoning_tokens"`
	CostUSD          *float64 `json:"cost_usd"`
	IsBYOK           *bool    `json:"is_byok"`
	Status           *string  `json:"status"`
}

// ScanStats counts what one read saw and skipped.
type ScanStats struct {
	MonthDirs int   `json:"monthDirs"`
	Files     int   `json:"files"`
	Lines     int64 `json:"lines"`
	// Calls are the de-duplicated calls in the scanned range.
	Calls int64 `json:"calls"`
	// Duplicates repeat an earlier (keyId, generationId).
	Duplicates int64 `json:"duplicates"`
	// PartialLines are trailing lines without a newline (a write in flight
	// or a torn write); they are read again next time.
	PartialLines   int64 `json:"partialLines"`
	MalformedLines int64 `json:"malformedLines"`
	OversizedLines int64 `json:"oversizedLines"`
	// UnsupportedLines carry a ledger version this reader does not know.
	UnsupportedLines int64 `json:"unsupportedLines"`
	OversizedFiles   int   `json:"oversizedFiles"`
	UnreadableFiles  int   `json:"unreadableFiles"`
	// BudgetSkippedFiles were not read because the read had already opened
	// MaxScanBytes.
	BudgetSkippedFiles int `json:"budgetSkippedFiles"`
	bytes              int64
	// NoGenerationID calls cannot be de-duplicated; they are counted once
	// each.
	NoGenerationID int64 `json:"noGenerationId"`
	// NoKeyID calls cannot be reconciled with a key.
	NoKeyID int64 `json:"noKeyId"`
}

// Skipped is the number of lines and files the read could not use.
func (s ScanStats) Skipped() int64 {
	return s.PartialLines + s.MalformedLines + s.OversizedLines + s.UnsupportedLines + int64(s.OversizedFiles+s.UnreadableFiles+s.BudgetSkippedFiles)
}

// Scan states.
const (
	// ScanOK: the ledger directory exists and was read.
	ScanOK = "ok"
	// ScanNoLedger: the directory does not exist (PAL never wrote a line,
	// or its ledger is off). No rows, not an error.
	ScanNoLedger = "no-ledger"
	// ScanError: the directory exists but cannot be listed.
	ScanError = "error"
)

// Scan is the result of one read.
type Scan struct {
	Status string    `json:"status"`
	Reason string    `json:"reason,omitempty"`
	Dir    string    `json:"dir"`
	From   time.Time `json:"from"`
	Until  time.Time `json:"until"`
	// LastCallAt is the newest call's endedAt.
	LastCallAt *time.Time `json:"lastCallAt,omitempty"`
	Stats      ScanStats  `json:"stats"`
	Calls      []Call     `json:"-"`
}

// ReadDir scans the ledger at dir for calls that ended in [from, until).
// Only month directories that can hold such calls are opened. It never
// fails: problems are reported in Status/Reason and the stats.
func ReadDir(dir string, from, until time.Time) Scan {
	from, until = from.UTC(), until.UTC()
	s := Scan{Status: ScanOK, Dir: DisplayDir(dir), From: from, Until: until}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			s.Status = ScanNoLedger
			s.Reason = "no PAL usage ledger at " + s.Dir
			return s
		}
		s.Status, s.Reason = ScanError, "cannot read the PAL usage ledger directory"
		return s
	}
	firstMonth := time.Date(from.Year(), from.Month(), 1, 0, 0, 0, 0, time.UTC)
	seen := map[[2]string]bool{}
	for _, e := range entries {
		name := e.Name()
		if !monthDirRE.MatchString(name) || e.Type()&fs.ModeSymlink != 0 || !e.IsDir() {
			continue
		}
		month, err := time.Parse("2006-01", name)
		if err != nil || month.Before(firstMonth) || !month.Before(until) {
			continue
		}
		s.Stats.MonthDirs++
		s.readMonth(filepath.Join(dir, name), seen)
	}
	sort.Slice(s.Calls, func(i, j int) bool {
		a, b := s.Calls[i], s.Calls[j]
		if !a.EndedAt.Equal(b.EndedAt) {
			return a.EndedAt.Before(b.EndedAt)
		}
		if a.KeyID != b.KeyID {
			return a.KeyID < b.KeyID
		}
		return a.GenerationID < b.GenerationID
	})
	s.Stats.Calls = int64(len(s.Calls))
	if n := len(s.Calls); n > 0 {
		t := s.Calls[n-1].EndedAt
		s.LastCallAt = &t
	}
	return s
}

func (s *Scan) readMonth(path string, seen map[[2]string]bool) {
	entries, err := os.ReadDir(path)
	if err != nil {
		s.Stats.UnreadableFiles++
		return
	}
	n := 0
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".jsonl") || !e.Type().IsRegular() {
			continue
		}
		n++
		if n > maxFiles {
			s.Stats.UnreadableFiles++
			continue
		}
		s.readFile(filepath.Join(path, e.Name()), seen)
	}
}

func (s *Scan) readFile(path string, seen map[[2]string]bool) {
	f, err := os.Open(path) //nolint:gosec // a ledger file under the PAL ledger dir, read only
	if err != nil {
		s.Stats.UnreadableFiles++
		return
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		s.Stats.UnreadableFiles++
		return
	}
	if info.Size() > MaxFileBytes {
		s.Stats.OversizedFiles++
		return
	}
	if s.Stats.bytes+info.Size() > MaxScanBytes {
		s.Stats.BudgetSkippedFiles++
		return
	}
	s.Stats.bytes += info.Size()
	s.Stats.Files++
	r := bufio.NewReaderSize(io.LimitReader(f, MaxFileBytes), 64<<10)
	for {
		raw, tooLong, complete, err := readLine(r)
		if len(raw) > 0 || tooLong {
			s.Stats.Lines++
			switch {
			case tooLong:
				s.Stats.OversizedLines++
			case !complete:
				s.Stats.PartialLines++
			default:
				s.add(raw, seen)
			}
		}
		if err != nil {
			return
		}
	}
}

// readLine reads one line of at most MaxLineBytes (newline excluded).
// Longer lines are drained and reported tooLong; complete is false for a
// trailing line without a newline.
func readLine(r *bufio.Reader) (raw []byte, tooLong, complete bool, err error) {
	for {
		chunk, rerr := r.ReadSlice('\n')
		if !tooLong {
			if len(raw)+len(chunk) > MaxLineBytes+1 {
				tooLong, raw = true, nil
			} else {
				raw = append(raw, chunk...)
			}
		}
		switch {
		case rerr == nil:
			return bytes.TrimSuffix(raw, []byte("\n")), tooLong, true, nil
		case errors.Is(rerr, bufio.ErrBufferFull):
			continue
		default:
			return raw, tooLong, false, rerr
		}
	}
}

func (s *Scan) add(raw []byte, seen map[[2]string]bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return
	}
	var l line
	if err := json.Unmarshal(raw, &l); err != nil {
		s.Stats.MalformedLines++
		return
	}
	if l.V == nil || *l.V != LedgerVersion {
		if l.V != nil && *l.V > LedgerVersion {
			s.Stats.UnsupportedLines++
		} else {
			s.Stats.MalformedLines++
		}
		return
	}
	c, ok := toCall(l)
	if !ok {
		s.Stats.MalformedLines++
		return
	}
	if c.EndedAt.Before(s.From) || !c.EndedAt.Before(s.Until) {
		return
	}
	if c.KeyID == "" {
		s.Stats.NoKeyID++
	}
	if c.GenerationID == "" {
		s.Stats.NoGenerationID++
	} else {
		k := [2]string{c.KeyID, c.GenerationID}
		if seen[k] {
			s.Stats.Duplicates++
			return
		}
		seen[k] = true
	}
	s.Calls = append(s.Calls, c)
}

const maxField = 200

func str(p *string) string {
	if p == nil {
		return ""
	}
	v := strings.TrimSpace(*p)
	if len(v) > maxField {
		v = v[:maxField]
	}
	return v
}

func count(p *int64) (int64, bool) {
	if p == nil {
		return 0, true
	}
	return *p, *p >= 0
}

var keyIDRE = regexp.MustCompile(`^[0-9a-f]{12}$`)

func toCall(l line) (Call, bool) {
	end, err := time.Parse(time.RFC3339Nano, str(l.TSEnd))
	if err != nil {
		return Call{}, false
	}
	start := end
	if raw := str(l.TSStart); raw != "" {
		if t, err := time.Parse(time.RFC3339Nano, raw); err == nil && !t.After(end) {
			start = t
		}
	}
	c := Call{
		KeyID: str(l.KeyID), GenerationID: str(l.GenerationID), StartedAt: start.UTC(), EndedAt: end.UTC(),
		Model: str(l.Model), ServedModel: str(l.ServedModel), Tool: str(l.Tool), Client: normalizeClient(str(l.Client)),
		SessionID: str(l.AOSessionID), ProjectID: str(l.AOProjectID), IsBYOK: l.IsBYOK, Status: "ok",
	}
	if c.KeyID != "" && !keyIDRE.MatchString(c.KeyID) {
		// Not PAL's 12-hex key id: never echo it (it could be a key).
		return Call{}, false
	}
	if str(l.Status) == "error" {
		c.Status = "error"
	}
	if c.ServedModel == c.Model {
		c.ServedModel = ""
	}
	var ok bool
	for _, f := range []struct {
		dst *int64
		src *int64
	}{{&c.PromptTokens, l.PromptTokens}, {&c.CachedTokens, l.CachedTokens}, {&c.CompletionTokens, l.CompletionTokens}, {&c.ReasoningTokens, l.ReasoningTokens}} {
		if *f.dst, ok = count(f.src); !ok {
			return Call{}, false
		}
	}
	if c.CachedTokens > c.PromptTokens {
		c.CachedTokens = c.PromptTokens
	}
	if l.CostUSD != nil {
		v := *l.CostUSD
		// 1e9 USD keeps nano-USD sums inside int64.
		if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) || v > 1e9 {
			return Call{}, false
		}
		n := int64(math.Round(v * 1e9))
		c.CostNanos = &n
	}
	return c, true
}

// Clients PAL classifies its MCP client as.
const (
	ClientClaude  = "claude"
	ClientCodex   = "codex"
	ClientUnknown = "unknown"
)

// normalizeClient mirrors PAL's classify_client (PAL stores its result;
// the same rule keeps a raw client name from becoming "unknown").
func normalizeClient(c string) string {
	l := strings.ToLower(c)
	switch {
	case strings.Contains(l, "codex"):
		return ClientCodex
	case strings.Contains(l, "claude"), strings.Contains(l, "anthropic"):
		return ClientClaude
	}
	return ClientUnknown
}
