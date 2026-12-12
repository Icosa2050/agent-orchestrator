package cli

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// The nebrivo dispatch wrappers split a row on spaces: harness, account, plan,
// "Weekly", used%, then four words of reset. A token login must keep that
// shape, so its name (which can hold spaces) stays out of the table.
func TestTokenLoginRowKeepsTheDispatchWrapperShape(t *testing.T) {
	var accounts usageLimitAccountsResponse
	if err := json.Unmarshal([]byte(`{"accounts":[{"id":"device-claude","provider":"claude","name":"markus (Studio token)","signedIn":true,"limits":{"fetchedAt":"2026-12-01T10:00:00Z","windows":[{"id":"seven_day","label":"Weekly","usedPercent":58,"resetsAt":"2026-12-13T10:00:00Z","readAt":"2026-12-01T10:00:00Z"}]}}]}`), &accounts); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := writeUsageLimits(&out, accounts.Accounts); err != nil {
		t.Fatal(err)
	}
	f := strings.Fields(strings.Split(out.String(), "\n")[1])
	if len(f) != 13 || strings.Join(f[:5], " ") != "claude device-claude - Weekly 58%" {
		t.Fatalf("row = %q", f)
	}
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.Local)
	w := usageLimitWindow{ReadAt: &at}
	if got := forkLimitRead(w, at, at.Add(time.Minute)); got != "10:00" {
		t.Fatalf("today = %q", got)
	}
	if got := forkLimitRead(usageLimitWindow{}, at, at.AddDate(0, 0, 3)); got != "10:00" {
		t.Fatalf("normal reading = %q", got)
	}
}
