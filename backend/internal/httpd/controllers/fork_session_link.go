package controllers

import "net/url"

// Fork: fleet seam (FORK.md, sync 2026-12-07 pass 2, M6). Upstream links a
// session through a hosted Orchestrator web page that hands off to the app. The fork has no hosted service, so the link
// opens the desktop app directly through its own OS scheme
// (icosa-orchestrator://sessions/{project}/{id}?host={daemon host id}). Ids
// collide across machines, so the shell resolves a ?host= link on that
// machine only (this one or a saved remote) and reports it unavailable rather
// than opening another machine's session (frontend fork-session-link-host.ts).
const forkSessionLinkBase = "icosa-orchestrator://sessions/"

func forkSessionLinkURL(hostID, project, id string) string {
	link := forkSessionLinkBase + url.PathEscape(project) + "/" + url.PathEscape(id)
	if hostID != "" {
		link += "?host=" + url.QueryEscape(hostID)
	}
	return link
}
