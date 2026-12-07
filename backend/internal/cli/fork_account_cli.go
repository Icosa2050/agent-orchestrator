package cli

import (
	"errors"

	"github.com/spf13/cobra"
)

// Fork (FORK.md, sync 2026-12-07 pass 2): the CLI host model stays local.
// Upstream #9384 moved `ao remote-host` to `ao remote`, made `ao remote on`
// sign in to Orchestrator Cloud and link the machine, and added `ao login` and
// `ao hosts` for its account-machine --host. The fork keeps --host / $AO_HOST
// on its own saved remotes (fork_remote.go, fleet.go), so:
//
//   - `ao remote on` opens the LAN listener and never signs in or links an
//     account; `--lan` adds the managed tunnel explicitly;
//   - `ao remote-host link`, `ao login` and `ao hosts` refuse before any request;
//   - `ao logout` stays: it only deletes a sign-in an older build saved;
//   - `ao cloud advise|suggest` (upstream #9666) refuse: the fork's agent
//     prompts carry no Orchestrator Cloud section (M8).

var errForkNoAccountLink = exitError{code: exitRefused, err: errors.New(
	"linking this machine to an Orchestrator account is not available in this local build; " +
		"pair your own devices with `ao remote pair` and read other hosts with `ao remote add` and --host <name>")}

// forkRefuseAccountCommand hides an account command and makes it refuse
// before it reads a sign-in or sends a request.
func forkRefuseAccountCommand(cmd *cobra.Command) *cobra.Command {
	cmd.Hidden = true
	cmd.Run = nil
	cmd.RunE = func(*cobra.Command, []string) error {
		return exitError{code: exitRefused, err: errors.New(
			"Orchestrator Cloud sign-in is not available in this local build; " +
				"use `ao remote add` and --host <name> for your own hosts")}
	}
	return cmd
}

// forkRemoteOnOptions turns upstream's `ao remote on` options into the fork's:
// never link an account, and the LAN listener alone unless --lan asks for the
// managed tunnel as well (or the remote-host alias asks for --tunnel-only).
func forkRemoteOnOptions(opts remoteOnOptions) (remoteOnOptions, error) {
	if opts.label != "" {
		return opts, usageError{errors.New("--label names this machine on an Orchestrator account; this local build does not link accounts")}
	}
	opts.noLink = true
	if !opts.lan && !opts.tunnelOnly {
		opts.lanOnly = true
	}
	return opts, nil
}

// forkRemoteHelp rewrites the help of upstream's `ao remote` and `ao remote on`
// for the fork's behaviour and hides the account-only flags.
func forkRemoteHelp(root, on *cobra.Command) {
	root.Short = "Let your other devices reach this machine, and manage the remotes --host reads"
	root.Long = "Show how your other devices reach this machine.\n\n" +
		"`ao remote on` opens this machine's authenticated LAN listener (port 3011); it needs no account and starts no tunnel. " +
		"`ao remote on --lan` also starts Orchestrator's managed Cloudflare tunnel. `ao remote off` turns remote access off. " +
		"`ao remote pair` prints a one-time code that pairs another device.\n\n" +
		"`ao remote add <name> <url>` pairs this CLI with another host over Tailscale and keeps its own device token; " +
		"`ao remote ls` lists the saved hosts and `ao remote rm` forgets one. Read a saved host with --host <name> or $AO_HOST."
	on.Short = "Turn on this machine's authenticated LAN listener (no account)"
	if flag := on.Flags().Lookup("lan"); flag != nil {
		flag.Usage = "Also start Orchestrator's managed Cloudflare tunnel for access beyond the LAN"
	}
	if flag := on.Flags().Lookup("lan-only"); flag != nil {
		flag.Usage = "Open this machine on the local network only (the default)"
	}
	for _, name := range []string{"label", "no-qr"} {
		if flag := on.Flags().Lookup(name); flag != nil {
			flag.Hidden = true
		}
	}
}

// forkRefuseCloudTree hides `ao cloud` and makes it and every subcommand
// refuse before any request (upstream #9666 Cloud adoption; FORK.md M8).
func forkRefuseCloudTree(cmd *cobra.Command) *cobra.Command {
	var walk func(*cobra.Command)
	walk = func(c *cobra.Command) {
		c.Run = nil
		c.RunE = func(*cobra.Command, []string) error {
			return exitError{code: exitRefused, err: errors.New("Orchestrator Cloud is unavailable in this local build; keep the work on this computer")}
		}
		for _, child := range c.Commands() {
			walk(child)
		}
	}
	walk(cmd)
	cmd.Hidden = true
	return cmd
}

// forkRefuseTokenHost keeps `ao token` on this machine. Upstream gives it its
// own --host (shadowing the root flag) so `--host cloud` manages Orchestrator
// Cloud API keys; the fork refuses any --host there before a request (M5) and
// hides the Cloud-only flags. A token for another host is made on that host.
func forkRefuseTokenHost(ctx *commandContext, cmd *cobra.Command) *cobra.Command {
	upstream := cmd.PersistentPreRunE
	cmd.PersistentPreRunE = func(c *cobra.Command, args []string) error {
		if ctx.host != "" {
			return exitError{code: exitRefused, err: errors.New(
				"ao token makes tokens for this machine only; Orchestrator Cloud is unavailable in this local build, " +
					"and a token for another host is made on that host")}
		}
		if upstream != nil {
			return upstream(c, args)
		}
		return nil
	}
	for _, name := range []string{"host", "org"} {
		if flag := cmd.PersistentFlags().Lookup(name); flag != nil {
			flag.Hidden = true
		}
	}
	return cmd
}
