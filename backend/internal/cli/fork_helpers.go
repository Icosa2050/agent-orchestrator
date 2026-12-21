package cli

import "strings"

// orDash prints "-" for an empty value. Upstream removed it with bots (#10732);
// fork tables still use it.
func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}
