package sessionmanager

import "strings"

// Fork: fleet seam (FORK.md, sync 2026-12-07 pass 2, G7). Upstream's
// first-run onboarding guide (#9724) sells the hosted service: Cloud
// sandboxes, a paid plan, a pricing link, a Sign in highlight, account-only
// phone pairing, and analytics that "can be turned off" (the fork's are off by
// default). The embedded upstream Markdown stays untouched so syncs stay
// cheap; these rules rewrite it line by line. Each rule names the start of one
// upstream line; TestForkOnboardingPromptIsLocal fails when a rule no longer
// matches, so a reworded upstream line is reviewed instead of slipping through.
type forkOnboardingRule struct {
	prefix  string
	replace string // "" drops the line
}

var forkOnboardingRules = []forkOnboardingRule{
	{prefix: "- If you are not sure, say so and point at the docs", replace: "- If you are not sure, say so rather than guess."},
	{prefix: "- Mobile app: ", replace: "- Mobile app: the Orchestrator phone app pairs with this computer over the local network or Tailscale to watch agents, answer them and merge. Pairing needs no account; it is in Settings, under Mobile."},
	{prefix: "- Orchestrator Cloud sandboxes:"},
	{prefix: "- Cost: ", replace: "- Cost: this local build is free and has no paid plan. Agents use the person's own Claude or Codex plan."},
	{prefix: "- Usage analytics: ", replace: "- Usage analytics: this local build sends no usage analytics unless the person turns them on in Settings, and they never include code or chat text; that does not change what the agent sends its provider."},
	{prefix: "No pricing figures or promises", replace: "No pricing, no roadmap or release dates, no comparisons with named competitors."},
	{prefix: "- `cloud-sign-in`:"},
}

// forkLocalOnboardingGuide applies forkOnboardingRules and reports which rules
// matched no line.
func forkLocalOnboardingGuide(guide string) (string, []string) {
	matched := make([]bool, len(forkOnboardingRules))
	lines := strings.Split(guide, "\n")
	out := lines[:0:0]
	for _, line := range lines {
		keep := true
		for i, rule := range forkOnboardingRules {
			if !strings.HasPrefix(line, rule.prefix) {
				continue
			}
			matched[i] = true
			if rule.replace == "" {
				keep = false
			} else {
				line = rule.replace
			}
			break
		}
		if keep {
			out = append(out, line)
		}
	}
	var missing []string
	for i, ok := range matched {
		if !ok {
			missing = append(missing, forkOnboardingRules[i].prefix)
		}
	}
	return strings.Join(out, "\n"), missing
}
