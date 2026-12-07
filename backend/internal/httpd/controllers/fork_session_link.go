package controllers

import "net/url"

// Fork: fleet seam (FORK.md, sync 2026-12-07 pass 2, M6). Upstream links a
// session through a hosted Orchestrator web page that hands off to the app. The fork has no hosted service, so the link
// opens the desktop app directly through its own OS scheme
// (icosa-orchestrator://sessions/{project}/{id}); the shell drops the query
// and resolves the session across this machine and its saved remotes. ?host=
// stays so tools can tell which machine a link came from.
const forkSessionLinkBase = "icosa-orchestrator://sessions/"

func forkSessionLinkURL(hostID, project, id string) string {
	link := forkSessionLinkBase + url.PathEscape(project) + "/" + url.PathEscape(id)
	if hostID != "" {
		link += "?host=" + url.QueryEscape(hostID)
	}
	return link
}
