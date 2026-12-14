package cli

// Fork: fork commands that never print JSON, added to upstream's jsonRefused
// (output.go) without editing it. TestEveryCommandPrintsJSONOrRefusesIt.
func init() {
	for path, reason := range map[string]string{
		"ao cloud": "Orchestrator Cloud is unavailable in this local build; it only refuses",
	} {
		jsonRefused[path] = reason
	}
}
