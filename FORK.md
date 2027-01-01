# Icosa2050 fork of Agent Orchestrator

This file exists only in the fork `Icosa2050/agent-orchestrator`. Upstream is
`OrchestratorInc/agent-orchestrator` (remote `upstream`); the fork is `origin`.

## Why the fork exists

Upstream is moving functionality into AO Cloud, a paid, closed service: cloud
sync is limited to two computers, the cloud control plane moved to a private
repository (upstream #7352), and upstream CI now checks the cloud contract
(upstream #7356). This fork keeps AO fully usable **locally, forever**: without
an AO Cloud account, without signing in, and with credentials that never leave
the machine.

**Owner rule:** no upstream sync may remove, gate or weaken local operation.
Every sync is reviewed with the guard below. A conflicting upstream change is
resolved in a sync PR that keeps the local capability. The owner decides; there
are no blind syncs.

## Protected capabilities

| Capability | Code paths | Tests that must pass |
|---|---|---|
| Manual remote-host pairing and connection **without an AO Cloud account** (fork #14). The `remotes:list/add/update/remove/connect/disconnect` IPC handlers must not call `requireAccount` or need an account id. Only `remotes:syncAccountHosts` and `remotes:linkAccountHost` require one. Manual pairing codes exchange directly with the host for an encrypted per-device token, which survives desktop restart. | `frontend/src/main/remotes-main.ts`, `remotes-ipc.ts`, `remotes-store.ts`, `frontend/src/renderer/components/settings/RemoteHostsSettings.tsx`, `components/RemoteHostsSection.tsx`, `hooks/useRemoteHosts.ts`, `lib/account-remote-hosts.ts`, `routes/_shell.tsx`, `docs/self-hosted-remote.md` | `remotes-main.test.ts`, `remotes-ipc.test.ts`, `remotes-store.test.ts`, `RemoteHostsSettings.test.tsx`, `RemoteHostsSection.test.tsx`, `useRemoteHosts.test.tsx`, `useRemoteHosts.self.test.tsx` |
| Local credentials stay local. `~/.ao/remotes.json` entries without `accountUserId` are manual pairings: they are never uploaded, never issued account tokens and never pruned by cloud import. | `frontend/src/main/remotes-main.ts`, `remotes-store.ts` | as above |
| Desktop remote proxy, including the HTTP/2 destroyed-session fix (fork #17). | `frontend/src/main/remote-proxy.ts` | `remote-proxy.test.ts` |
| LAN listener: `ao remote on/off/status` (alias `ao remote-host enable/disable/status`), port 3011, LAN-only mode without a public tunnel or account. | `backend/internal/httpd/lan_listener.go`, `backend/internal/httpd/controllers/mobile*.go`, `backend/internal/cli/remote.go` (upstream, with fleet seams), `backend/internal/cli/fork_remote.go`, `backend/internal/cli/fork_account_cli.go`, `backend/internal/daemon/remote_host_directory.go`, `backend/internal/mobilebridge/` (`DefaultPort = 3011`) | `go test` on `./internal/httpd` (`TestLAN*`, `TestMobileLAN*`; in `lan_*_test.go`, `auth_test.go`, `mobile_connect_telemetry_test.go`), `./internal/httpd/controllers` (`TestLANOnly*`, `TestTunnelOnly*`, `TestMobileStatus*`), `./internal/cli` (`TestRemoteHost*`, `TestFork(Remote|Login|Host|DryRun)*`), `./internal/daemon` (`TestPublishRemoteHost*`), `./internal/mobilebridge` |
| Sign-in-free use, plus ssh and CLI control of a host: the daemon and `ao` CLI work with no account. | whole app; watch new `requireAccount`/`requireSignIn` gates | guard: gating sections |
| Telemetry defaults OFF on fresh and upgraded installs. Usage analytics requires the explicit `telemetry_opt_in` marker; error reporting requires a version-3 policy written by a user choice. Missing, unsafe or unreadable consent fails closed. The `telemetry_opt_out` marker always wins. Tests include fresh packaged startup with no PostHog import, no renderer fetch and no Electron error transport, and daemon zero-request regressions. | `frontend/src/shared/telemetry-consent.ts`, `telemetry-policy.ts`, `frontend/src/main/telemetry-policy-file.ts`, `backend/internal/adapters/telemetry/consent.go`, `policyauthority/reader.go` | `fork-telemetry-defaults.test.ts`, policy/controller tests, `TestFork*`, policy-authority tests |
| Telemetry opt-out: the `telemetry_opt_out` marker file next to the install id must keep stopping export: daemon and renderer PostHog, usage/session telemetry, and daemon and Electron Sentry, whatever `telemetry_policy.json` says. | `backend/internal/adapters/telemetry/optout.go`, `identity.go`, `backend/internal/daemon/fork_sentry_optout.go`, `frontend/src/main/telemetry-identity.ts`, `frontend/src/main/sentry-main.ts` | `TestOptOut*` in `./internal/adapters/telemetry` and `./internal/daemon`, `telemetry-identity.test.ts`, `sentry-main.test.ts` |
| Sessions and worktrees are kept by default. Upstream #7440 added a daemon pass that deletes archived sessions after `session_retention_days`; the default must stay 0 (keep), and the cleanup reconcile must never remove a worktree the user did not accept for cleanup. | `backend/internal/storage/sqlite/migrations/20261030182857237_session_retention.sql`, `backend/internal/service/session/service.go` (`DeleteExpired`), `backend/internal/session_manager/workspace_cleanup.go` | `TestForkSessionRetentionDefaultsToKeep` in `./internal/storage/sqlite/store`, `TestDeleteExpired*` in `./internal/service/session` |
| Sentry DSNs stay empty in dev builds. Production defaults may only be used when `isDev` is false, and `AO_SENTRY_DSN=""` / `AO_ELECTRON_SENTRY_DSN=""` must keep disabling them. | `frontend/src/shared/sentry-config.ts`, `frontend/src/main/sentry-main.ts`, `frontend/src/main.ts`, `backend/internal/config/config.go`, `backend/internal/observe/sentryobs/` | `sentry-config.test.ts`, `sentry-main.test.ts` |
| Moving sessions and projects between computers is **off** (upstream #11233 and project move; see "Move disabled"). Every entry point refuses with `MOVE_DISABLED_IN_FORK` before any transfer row, archive or worktree change: the daemon routes that prepare, send, receive, commit or start a move, `ao session move` / `ao project move`, and the desktop `remotes:startMove` IPC; the desktop offers no host or project move targets. | `backend/internal/forkmove/`, `backend/internal/httpd/fork_move_disabled.go`, `router.go`, `backend/internal/session_manager/fork_move_disabled.go`, `manager.go`, `backend/internal/cli/fork_move_disabled.go`, `session_move.go`, `project_move.go`, `frontend/src/shared/fork-move.ts`, `frontend/src/main/remotes-main.ts`, `frontend/src/renderer/hooks/useMoveSession.ts` | `TestForkMoveDisabled*` in `./internal/httpd`, `./internal/cli` and `./internal/session_manager`, `fork-move-disabled.test.ts`, `fork-move-disabled-targets.test.tsx` |

The upstream desktop minimum-version check must not run on fork startup. Its
remote policy can otherwise force a local app to quit. `fork-version-floor.test.ts`
protects the omission and the independent updater startup; the latter still reads
the fork release feed from `app-update.yml`.

The Usage page (Spend and Limits, raw token counts by default) and the Cmd+K
palette are normal features of the local-distribution build, not Developer Mode
or nightly ones. Developer Mode keeps its default of off; upstream removed the
experimental Windows tab (#9395, sync 2026-12-07) and the fork follows; Teams
stays off. Watch `routes/_shell.usage.tsx`,
the Usage rows in `Sidebar.tsx` and `lib/command-palette.ts`, and
`lib/build-channel.ts` (upstream dropped its palette gate in the
2026-12-13 sync, so the palette is on for every build);
`fork-local-usage.test.tsx` protects them.

Artifact Publish is also protected: desktop `cloudShare:publish` and Cloud requests must refuse signed-out calls before uploading or contacting the control plane. Manual credentials cannot be linked through the desktop Cloud API; link a machine explicitly from its own CLI if desired.

Fork guard and Public boundary are unconditional reusable jobs of CI on every PR and push to main. `ci-ok` requires both to succeed, even when other lanes are skipped.

All of these run through `scripts/fork/protected-tests.sh`, which holds the
file list and a minimum test count per file or `go test` selection.

The guard also flags, for review: new outbound `https://`/`wss://` endpoints,
telemetry/Sentry/PostHog defaults (DSNs, API keys), new account or cloud
gating, new SQLite migrations, and package manifest or lockfile changes.

## Fork-only changes to preserve

Check that each of these survives every sync. The guard lists the files when
upstream touches them.

| Fork PR | Change | Files |
|---|---|---|
| #7 | Setup finishes before synchronous spawn times out. **Superseded** by upstream; no longer needs preserving. | n/a |
| #5, #8 | Repeated chat Stop keeps cancellation | `backend/internal/adapters/chatdriver/acp/conversation.go`, `backend/internal/service/chat/controller.go` |
| #2 | Kimi ACP permission-mode mapping | `backend/internal/adapters/chatdriver/kimiacp/driver.go`, `backend/internal/session_manager/chat_spawn.go` |
| #3, #4 | Kimi instructions path for Kimi Code 2.x | `backend/internal/adapters/agent/kimi/` |
| #14 | Manual remote hosts without AO Cloud sign-in | see Protected capabilities |
| #15, #16 | sqlc output regenerated; fork automation queries select explicit columns | `backend/internal/storage/sqlite/queries/automations.sql`, `backend/internal/storage/sqlite/gen/automations.sql.go` |
| #17 | Ignore connect on an upstream HTTP/2 session already destroyed | `frontend/src/main/remote-proxy.ts` |
| #18 | React 19.3.1 (dev `performance.measure` leak), Electron 44.10.0, DOMPurify 3.4.17 | `frontend/package.json`, `packages/product-ui/package.json` and lockfiles. Never take a lower version. |
| #1 | Reload the shell when its renderer process dies | `frontend/src/main/shell-crash-recovery.ts` |
| #6 | Recurring automations unblock after completed Chat tasks | `backend/internal/service/automation/scheduler.go`, `store/automation_store.go` |
| #10 | ACP install isolated from inherited npm script policy | `frontend/scripts/build-acp-runtime*.mjs` |
| #11 | DeepSeek ACP honors bypass permissions | `backend/internal/adapters/chatdriver/deepseekharnessacp/driver.go` |
| sync 2026-11-01 | The `telemetry_opt_out` marker also stops daemon and Electron Sentry (upstream #7437 turned Electron Sentry on for consented users) | `backend/internal/daemon/fork_sentry_optout.go`, `daemon.go` (`SetPolicyCheck`), `frontend/src/main/sentry-main.ts` |
| sync 2026-11-06 | The marker also stops upstream #7682 daemon background reports (`CaptureBackground`) and Electron handled main errors (`captureMain`); manual remote-host IPC stays ungated after upstream switched its errors to `ExpectedIpcError` | `frontend/src/main/sentry-main.ts`, `frontend/src/main/remotes-main.ts`, `backend/internal/daemon/fork_sentry_optout_test.go` |

## Build versions (Icosa builds)

**Do not bump versions by PR; build-icosa stamps them.** `frontend/package.json`
holds only the base convention `<base>-icosa.<floor>` (currently
`0.14.8-icosa.2`, the floor of builds made before stamping). Every
`frontend/scripts/build-icosa-local.sh` run (via `ao-build` / `build-icosa`)
stamps `<base>-icosa.<N>`:

- `ICOSA_VERSION=<base>-icosa.<N>` pins a version; it must match the base in
  `package.json` and N must be above the floor (pre-stamping builds such as
  `0.14.8-icosa.1`/`.2` may live only on aofiles, which the build agent cannot
  read).
- Otherwise N is 1 + the highest N already built for that base in the publish
  dir, the legacy `/Volumes/aofiles/ao-builds/icosa-orchestrator` (read-only,
  only when readable) and `frontend/out/local`, and never at or below the floor.
  Auto-numbering refuses to run if the publish dir cannot be listed.
- Builds publish to `ICOSA_PUBLISH_DIR`, default
  `~/ao-builds/icosa-orchestrator/<version>/` on the Studio's internal disk (the
  launchd build agent has no TCC access to the external aofiles disk). The
  fleet updater fetches from there. A version present in either place is never
  overwritten.
- An upstream sync that changes the base (e.g. to `0.14.9`) starts again at
  `0.14.9-icosa.1`; the sync PR resolves the `package.json` conflict to the new
  upstream version (with or without an `-icosa.0` suffix).

The stamp goes into `package.json`/`package-lock.json` for the build only
(restored on exit, never committed), so `CFBundleShortVersionString`,
`app.getVersion()`, `ao version` (ldflags), artifact names and `manifest.json`
all carry it. `CFBundleVersion` is numeric and monotonic:
`<major>.<minor>.<patch*1000+N>` (N <= 999). Existing versions are never
overwritten. The designated requirement must not contain the version and must
match the previous build's (TCC retention); `verification.log` records the
check and the build fails on a change unless `ICOSA_ALLOW_DR_CHANGE=1`.
`verify-mac-artifact.sh` ships next to the artifacts, with `verifierSha256` in
`manifest.json`. `frontend/scripts/icosa-version.mjs` holds the version logic;
`build-icosa-local.node-test.mjs` tests it.

## Fleet seams (fleet messaging and control, PR-0)

Fleet messaging and control lives in fork-owned code. It attaches to
upstream-owned files only through these small seams, each marked with a
`Fork: fleet seam (FORK.md)` comment. Each is inert while unset, so with the
default wiring (`backend/internal/daemon/fork_fleet_wiring.go`, all no-ops in
PR-0) the daemon behaves exactly as upstream.

| Seam | Upstream file | What plugs in | Default |
|---|---|---|---|
| `APIDeps.Extensions []func(chi.Router)`, mounted after `api.Register` | `backend/internal/httpd/api.go`, `router.go` | fork `/api/v1/fleet/v1/*` routes | nil: nothing mounted |
| `BridgeService.OnDevicePaired(code, device) error`, called after the device is stored and before its token is returned; an error revokes the device and fails pairing, so no token leaves | `backend/internal/httpd/controllers/mobile.go` | binds a fleet grant to the paired device | nil: pairing unchanged |
| LAN handler wrap: `NewMobileLAN(fleet.lanHandler(srv.Handler()), ...)`; the wrap runs inside the LAN control block and `authMiddleware`, so it only narrows access | `backend/internal/daemon/daemon.go` | fleet scope gate | identity |
| `CoordinatorDeps.Router` (`report.Router`); a handled batch is acknowledged with no Submit, Interrupt or local wake, and never piggybacked | `backend/internal/service/report/coordinator.go` (+ `coordinator_router.go`) | master-only report hand-off (Q4) | nil: local delivery unchanged |
| `markRemoteFleetWrite(cmd)` on `spawn`, `send`, `session kill` | `backend/internal/cli/spawn.go`, `send.go`, `session.go` | fleet write client (`--host`) | still refused like any remote write |

Tests: `TestForkFleet*`, `TestForkOnDevicePaired*`, `TestForkDeviceToken*`
(`./internal/httpd`, including the issuance-path invariant that only
`BridgeService.PairDevice` mints device tokens), `TestForkReportRouter*` with
all `TestCoordinator*` (`./internal/service/report`), `TestForkFleetWiring*`
(`./internal/daemon`) and `TestForkFleetWrite*` (`./internal/cli`), all in
`protected-tests.sh`. The guard flags any `Fork: fleet seam` marker lost
between the merge base and HEAD; `scripts/fork/upstream-guard.test.sh`
checks that it does.

## Usage seams (API-billed usage, PR A: DeepSeek price book; PR B: report extension)

The DeepSeek price book lives in fork-owned code:
`backend/internal/forkusage/pricebook` (embedded price versions with evidence,
the 2026 and 2027 Chinese public holiday calendars from the State Council
notices, the peak/off-peak window engine, the read-time pricer and the
automatic price-page check), `backend/internal/daemon/fork_usage_wiring.go`
and `backend/internal/cli/fork_usage_prices.go` (`ao usage prices`,
`ao usage prices --check`, `--accept`, `ao usage prices auto on|off`,
`ao usage window`). It attaches to upstream-owned files only through these
seams, each marked with a `Fork: usage seam (FORK.md)` comment; the guard
counts them together with the fleet seam markers.

| Seam | Upstream file | What plugs in |
|---|---|---|
| `startForkUsage` / `defer forkUsage.stop()` next to `newForkFleet()` (given the store), and `forkUsage.routes()` appended to `APIDeps.Extensions` | `backend/internal/daemon/daemon.go` | the price book, its daily check loop and the `/api/v1/usage/fork/*` routes, including `report-ext` |
| `requestStartedAt` capture: the last `request/context` frame before each reply, written into the event's `provider_usage_json` | `backend/internal/observe/usage/parser_deepseek.go` | the request start the report extension uses for requests spanning a peak/off-peak boundary (no schema change) |
| `--by hour`, `--json`, the help text, and one merge call each after the single-host and fleet report reads | `backend/internal/cli/usage.go` | `backend/internal/cli/fork_usage_report.go`: the `ext` merge, `--top` re-ranking by price-book cost, the hour histogram |
| `ListUsageReportEvents` delegates to `listUsageReportEvents(q)` | `backend/internal/storage/sqlite/store/usage_store.go` | the fork report snapshot runs the upstream report query inside its read transaction |
| the report test server answers `/api/v1/usage/fork/*` with 404 and the exact-output test drops `ext` | `backend/internal/cli/usage_test.go` | keeps the upstream report tests meaningful with the extra report-ext request |
| `prices` and `window` added to the `ao usage` tree | `backend/internal/cli/usage.go` | fork CLI commands; `prices` writes and stays local, `window` is remote read-only |
| `ExitCode` honours a fork error's own `ForkExitCode() int` (not `exec.ExitError`) | `backend/internal/cli/root.go` | `ao usage prices --check` exit codes 3 (changed) and 4 (cannot verify) |
| `ao usage prices`, `prices auto`, `window` listed as user commands | `backend/internal/telemetrymeta/cli.go` | CLI command classification (no telemetry is sent unless consented) |
| `providers` added to the `ao usage` tree | `backend/internal/cli/usage.go` | `providers status` is remote read-only; `providers enable\|disable` write and stay local |
| one call each into `writeForkUsageLimits` / `writeForkFleetUsageLimits` for the current `ao usage limits` mode | `backend/internal/cli/usage.go` | provider rows, DeepSeek hint, `--json` keys `providersSchema`/`providers` |
| `ao usage providers`, `providers status`, `enable`, `disable` listed as user commands | `backend/internal/telemetrymeta/cli.go` | CLI command classification |
| `claudelimits.Host.Launched(...)` after the launch environment is built | `backend/internal/adapters/chatdriver/claudeacp/driver.go` | token-login limits: whether this session runs on the daemon's own `CLAUDE_CODE_OAUTH_TOKEN` |
| `observeHostLimits(...)` after `trackClaudeRateLimit` | `backend/internal/adapters/chatdriver/acp/client.go` | token-login limits: the windows of each Claude rate-limit event, by kind |
| `withSessionLimits(ctx, view)` as `List` adds a view | `backend/internal/service/agentaccounts/service.go` | token-login limits: fills the "This computer" Claude row that reports no email and no windows |
| `ReadAt` on a limit window (API `readAt`) and the READ cell | `backend/internal/domain/agent_account.go`, `backend/internal/cli/usage.go` | when the reply that carried the window arrived |

The routes sit under `/api/v1/usage/fork/` (not `/api/v1/fork/usage/` as the
design sketched) so the LAN listener's device-credential gate for
`/api/v1/usage` covers them. Prices are computed at read time; nothing is
stored in SQLite and no upstream pricing, DTO, OpenAPI or migration changes.

**Token-login limits** (`backend/internal/claudelimits`, plus
`fork_session_limits.go` in `adapters/agentaccount`, `adapters/chatdriver/acp`
and `service/agentaccounts`): a `CLAUDE_CODE_OAUTH_TOKEN` login cannot read its
limits, so its row shows what the host's chat sessions on that token last
reported. In memory only, so a daemon restart clears it: after one the token may
differ, and telling would mean storing it. Chat agents that outlived the restart
add nothing until relaunched. The text `ao usage limits` row stays
`claude device-claude - Weekly NN%`: the dispatch wrappers split it on spaces,
so the account's name is in `--json` only.

PR B adds `backend/internal/forkusage/reportext` (read-time DeepSeek report
extension: per-event window basis, pricing by price version, route and
billing status, `boundaryTokens`, per-session models, the UTC hour-of-day
histogram; route `GET /api/v1/usage/fork/report-ext`) and the fork-owned
read-only query `backend/internal/storage/sqlite/store/fork_usage_deepseek_events.go`
(the upstream report joins plus `requestStartedAt`;
`TestForkUsageDeepSeekEvents*` fails if upstream renames a column it reads).
The merge contract, the window rule and the `--by hour` JSON are documented
in [`docs/provider-usage.md`](docs/provider-usage.md).

State, all under `$AO_DATA_DIR/provider-usage/` (files 0600):
`config.json` (`pricebook.autoCheck`, default true; unknown keys are kept for
later provider settings), `pricebook/deepseek-auto.json` (versions recorded
from the page, append-only) and `pricebook/check-state.json`.

Price-page check rules: at most once per 24 h (first run 5-30 min after
start), keyless, no cookies, redirects refused, HTTPS only, body at most
512 KB, 10 s timeout. A parsed change is recorded as a new version labelled
"auto-updated from page", effective from the fetch instant; earlier versions
are never edited. A price moving more than 10x either way, a currency other
than `$`, or more than half the models vanishing is held as suspicious until
`ao usage prices --accept <pageSha256>`. A failed fetch or unrecognized page
keeps the last version and warns; prices turn stale 7 days after the last good
check (30 days with the check off).

### Provider polling (PR C, opt-in)

`backend/internal/forkusage/providers` (wired in `fork_usage_wiring.go`) and
`backend/internal/cli/fork_usage_providers.go` poll the owner's own API
accounts. Every provider is **off by default**; `ao usage providers enable
deepseek|openrouter` switches one on (stored in `config.json` under
`providers`). Enable/disable is a write: the CLI refuses it with `--host` /
`AO_HOST`, and the daemon refuses the `POST` on the LAN listener
(`PROVIDERS_LOCAL_ONLY`), so a paired device cannot opt this host in.

| Host and path | Purpose | Schedule | Credentials |
|---|---|---|---|
| `api.deepseek.com/user/balance` | DeepSeek account balance (official endpoint only; granted vs topped-up, explicit currency) | every 15 min while enabled, and when a status read finds the last reading older than 5 min | the owner's DeepSeek API key, `Authorization: Bearer` |
| `openrouter.ai/api/v1/key` | OpenRouter key limit, `limit_remaining`, usage today/week/month (UTC), reset from the key budget | on demand (`ao usage limits`, `providers status`), cached 5 min | the owner's OpenRouter key (the dedicated PAL key) |

Rules: keys are read per request and dropped after it, never stored, cached
or logged; DeepSeek reads the DeepSeek Harness credential store
(`DSH_CREDENTIALS_PATH`, `$DSH_HOME/.credentials.yaml`, `~/.dsh`), API-key
entry `DEEPSEEK_API_KEY` only (never the login token), then the
`DEEPSEEK_API_KEY` env; OpenRouter reads the keychain item PAL uses (service
`OPENROUTER_API_KEY`, account `$USER`, via `security … -w`, secret on stdout,
never argv; macOS only), then the `OPENROUTER_API_KEY` env. Requests: HTTPS
to the fixed URL only, redirects refused, no cookies, 10 s timeout, body at
most 64 KB, one JSON document; amounts must be plain decimal strings
(DeepSeek) or JSON numbers (OpenRouter, passed through in `…Usd` fields).
Failures map to fixed reasons (`no key`, `invalid key (401)`, `timeout`,
`unexpected response`, …); response bodies and network errors are never
shown or logged. Errors back off 15 min, 30 min, then 1 h (jittered);
`enable` clears the backoff. `keyId` is the first 12 hex characters of
SHA-256(key), a one-way identifier used for `--fleet` de-duplication
(one row per key, "same key on: …"; hosts whose accounts answered but whose
provider rows did not are listed, `--json` key `providersMissing`). An
OpenRouter effective budget and the key limit are each shown with their own
reset period.

State: `provider-usage/deepseek-balance.jsonl` (0600, `{ts, keyId, currency,
total, granted, toppedUp}`, 90 days, compacted on write). A `keyId` or
currency change starts a new baseline. The 24 h change reports coverage,
gaps and top-up/grant adjustments; "DeepSeek outside AO" stays `null` with a
reason until the AO-session spend join (report extension) lands.

Routes: `GET /api/v1/usage/fork/providers[?refresh=0]` (rows,
`providersSchema: 1`, thresholds) and `POST /api/v1/usage/fork/providers
{provider, enabled}` (local only).

### Steering (PR F)

`backend/internal/forkusage/providers/steering.go` and `models.go`, shown by
`backend/internal/cli/fork_usage_steering.go`, add the `steering` block to
`GET /api/v1/usage/fork/providers` and so to `ao usage limits [--json]
[--fleet]`: the DeepSeek window and price factor (UTC and Europe/Berlin),
balance, runway, the OpenRouter binding limit and runway, PAL-allowed models
ranked by listed price, the `@preset/...` chains (informational) and the
advice codes `stop` / `low-runway` / `defer-nonurgent` / `ok-offpeak` /
`prefer-cheaper` / `ok` / `unknown` (docs/provider-usage.md, with the
orchestrator rule text). Read-only and local: nothing is blocked.

- The PAL allowed list is read from `~/.claude.json`
  (`mcpServers.pal.env.OPENROUTER_ALLOWED_MODELS`, names only) and preset
  chains from PAL's `OPENROUTER_MODELS_CONFIG_PATH`; both are read only, never
  written, and no other env value is kept.
- `ao usage providers set runwayLowDays=… balanceLow=… keyRemainingLowPct=…
  modelsListing=on|off` writes `config.json` (`thresholds`,
  `openrouterModels.autoFetch`); local only like enable/disable
  (`POST /api/v1/usage/fork/providers/settings`, `PROVIDERS_LOCAL_ONLY` on the
  LAN listener).
- State: `provider-usage/openrouter-models.json` (0600), the listing's price
  fields only, plus the last attempt and failure reason.

### PAL usage ledger reader (PR E, opt-in, local only)

`backend/internal/forkusage/palledger` reads the per-process JSONL ledger the
owner's PAL fork writes (Icosa2050/pal-mcp-server, `utils/usage_ledger.py`,
ledger `v: 1`): `~/.pal/usage/YYYY-MM/<host>-<pid>-<start>[-r<N>].jsonl`, or
`PAL_USAGE_LEDGER_DIR` when the daemon's environment sets it. **Off by
default**; `ao usage providers enable pal` switches it on (`config.json`,
`providers.pal`; local only like the other switches). It reads files only:
no key, no request, nothing written under `~/.pal`, no copy and no offset in
`$AO_DATA_DIR`. Every report read scans the month directories covering the
window (lines at most 16 KB, files at most 64 MB; partial, malformed,
oversized and newer-version lines are skipped and counted) and
de-duplicates by `(key_id, generation_id)`. A `key_id` that is not 12 hex
characters drops the line, so a key can never be echoed.

report-ext gains a `pal` block, and `ao usage report` adds its rows as
harness `pal` (`ext.source: "pal-ledger"`, `costBasis: "provider-reported"`)
before ranking and `--top`. Reconciliation against the OpenRouter key's
day/week/month usage uses the `/api/v1/key` reading provider polling already
holds (`providers.Service.KeyReadings`, never a new request); it is reported
as covered vs uncovered spend and never added to the rows. `--fleet`
de-duplicates calls across hosts and reconciles each key once (top-level
`pal`). Fields: [`docs/provider-usage.md`](docs/provider-usage.md).
Seams: `usage.go`'s fleet report call now also returns the fleet `pal` block
(same marker). Tests: `./internal/forkusage/palledger` (all),
`TestForkUsageWiringPALLedgerOptIn`, `TestForkUsageReportPAL*`,
`TestForkPALDedupeFleet`, `TestProvidersPAL*`/`TestProvidersKeyReadings*`.

### Default outbound endpoints

Requests the daemon sends by default, with no opt-in. Every new default
destination must be added here and to `TestForkDefaultOutboundHosts`
(`./internal/daemon`), which runs the price fetchers with default settings
against a recording transport and fails on any other host, a non-HTTPS
request, or a request carrying an `Authorization` header or cookies. The
packaged signed-out network check was a manual procedure (see the release
verification reports); add these hosts to its expected destinations.

| Host and path | Purpose | Schedule | Switch | Credentials |
|---|---|---|---|---|
| `raw.githubusercontent.com/BerriAI/litellm/main/model_prices_and_context_window.json` | LiteLLM model price table (upstream usage cost estimates) | daily refresh | upstream behaviour | none |
| `api-docs.deepseek.com/quick_start/pricing.md` | DeepSeek price-page check (price book drift) | at most daily, first 5-30 min after start; also `ao usage prices --check` | `ao usage prices auto off` (`TestForkPriceCheckSwitchOff`) | none, no cookies |
| `openrouter.ai/api/v1/models` | OpenRouter public model listing (steering: PAL-allowed model prices, cross-route DeepSeek prices) | at most daily (persisted; 1 h retry after a failure), from the provider loop | `ao usage providers set modelsListing=off` (`TestForkPriceCheckSwitchOff`) | none, no cookies, redirects refused |

Tests: `./internal/forkusage/pricebook` (all), `TestForkDefaultOutboundHosts`,
`TestForkPriceCheckSwitchOff` and `TestForkProviderUsageOffByDefault`
(`./internal/daemon`), `TestForkUsageRoutes*` (`./internal/httpd`),
`TestForkUsage*` (`./internal/cli`, including `TestForkUsageProviders*`),
`./internal/forkusage/reportext` (all, including the golden 30-day sample:
$21.67 windowed vs $36.03 peak-only), `./internal/forkusage/providers` (all,
including the sentinel-key leak test over 200, 401, timeout, redirect,
oversized and malformed answers), `TestForkUsageSeam*`
(`./internal/observe/usage`), `TestForkUsageDeepSeekEvents*`
(`./internal/storage/sqlite/store`) and `TestForkUsageWiring*`
(`./internal/daemon`), all in `protected-tests.sh`.

## Disk-write seam (SSD wear)

The desktop app's Chromium network process stored every polled API response
in `~/.ao/electron/Cache` and evicted it again at the cache cap (~100 GB of
writes a day measured on 2026-11-30, mostly the 4.6 MB `GET /api/v1/sessions`
every ~11 s and full conversation transcripts). The fix lives in
`backend/internal/httpd/fork_disk_writes.go` and attaches through two lines
marked `Fork: disk seam (FORK.md)`; the desktop remote proxy repeats the
API default through two more marked lines in `remote-proxy.ts`; the guard counts them with the fleet and
usage markers.

| Seam | Upstream file | Effect |
|---|---|---|
| `r.Use(forkAPINoStore)` after `middleware.RequestID` | `backend/internal/httpd/router.go` | every `/api/v1` response gets `Cache-Control: no-store` unless its handler sets its own Cache-Control (artifact files, preview pages and event streams keep theirs). The two reverse-proxied routes, `/api/v1/sessions/{id}/preview/app/*` and `/agent-browser/*`, get no default: `httputil.ReverseProxy` adds the proxied app's headers, so its own Cache-Control must stay alone (`TestForkDiskKnowsEveryAPIReverseProxy` fails when a new proxy appears). Covers the loopback and the LAN listener (same router); the desktop remote proxy forwards the header unchanged. |
| `log.Log(..., forkRequestLogLevel(r, status), ...)` | `backend/internal/httpd/log.go` | successful `GET` polls of `/api/v1/awake`, `/awake/observations`, `/mobile/status`, `/mobile/devices`, `/side-chats/launch/state` and `/browser/chrome` log one level below DEBUG, which the daemon logger (configured at DEBUG) drops; errors and all other routes stay INFO. |

| `forkProxyAPINoStore(headers, path, prefix)` in `relayResponse`, plus its import | `frontend/src/main/remote-proxy.ts` | defense in depth for hosts on a build without `forkAPINoStore`: a relayed response on the token (API) origin under `/api/v1` with no Cache-Control gets `cache-control: no-store`; an upstream Cache-Control is kept. Preview origins (app, static, artifact, render, agent viewer) are never touched, nor are token-origin `/sessions/{id}/preview/*` (app and preview/artifact files), `/agent-browser/*` and `/device/hub/*`. Logic in `frontend/src/main/fork-remote-proxy-no-store.ts`. |

Tests: `TestForkDisk*` in `./internal/httpd`, `fork-remote-proxy-no-store.test.ts` and the `fork disk seam` cases in `remote-proxy.test.ts`, all in `protected-tests.sh`. If an
upstream sync adds its own caching policy for `/api/v1`, keep `no-store` as
the default for responses without a validator.

## Provider event retention

`conversation_provider_events` is the raw provider-event archive (one row per
streamed delta). Nothing in the transcript reads it (see the design note in
the PR); on the MacBook it held 3.4 GB of a 5.4 GB `ao.db`. A fork-only daily
job deletes the archive of sessions **terminated** more than
`provider_event_retention_days` ago. Owner decision 2026-11-30: on in the
fork build, 7 days.

- Setting: `$AO_DATA_DIR/fork-retention.json`,
  `{"provider_event_retention_days": 7}`. Missing file or key = 7; `0` keeps
  everything; read at every run (no restart). An unreadable, malformed or
  out-of-range file (0..3650) skips the run with a WARN and deletes nothing.
  No migration, no `app_settings` column.
- Scope: rows whose session is terminated (`terminated_at`, or `updated_at`
  for rows archived before that column) at or before now − N days, and only
  when every session the row's conversation belongs to (owner, current
  session, reviewed session of a reviewer conversation) is in that set, so a
  handed-off or restored conversation keeps its archive; the set is listed
  again before every batch and the delete re-checks `is_terminated`, so a
  session restored mid-run keeps its archive. Every `turn.completed` row is
  kept (`SelectVerifiedAuthenticationTurn` needs the one of the latest
  successful turn, not just the newest; ~10k rows on the owner's DB). Sessions, conversations,
  turns, activities, worktrees, artifacts and `session_retention_days` are
  never touched.
- Pacing: first run 15–30 min after start, then every 24 h; 500 rows per
  short write transaction under the store write lock; after every batch that
  deleted rows (also across sessions) it sleeps at least 100 ms and at least
  as long as the batch took; before every
  batch and vacuum step it waits (re-checking every minute) until the daemon
  is idle: no provider event received for 2 min and no live session marked
  `active` with activity in the last 30 min. Reviewer activity states are not
  used: ended reviews are left `active` in real databases (59 of 61 on the
  owner's host on 2026-12-02), and a chat reviewer's turn writes provider
  events anyway.
- Space: `ao.db` is already `auto_vacuum = INCREMENTAL` (upstream migration
  `20261028124744441`), so the job returns free pages with
  `PRAGMA incremental_vacuum(1024)` steps, under the same idle and pacing rule,
  and only while free disk ≥ the database size (checked before every step). No full `VACUUM`. Freed pages
  that are not returned stay on the freelist and are reused by new inserts.
- One INFO line per run: `provider event retention retention_days=…
  sessions=… rows_deleted=… freed_bytes=… reclaimed_bytes=… db_bytes=…
  vacuum=… duration=…`.

Code: `backend/internal/forkretention/`, `backend/internal/daemon/fork_retention_wiring.go`,
`backend/internal/storage/sqlite/store/fork_provider_event_retention.go`. It
attaches through one line in `backend/internal/daemon/daemon.go` marked
`Fork: retention seam (FORK.md)`; the guard counts it with the other seam
markers. Tests: `./internal/forkretention` (all),
`TestForkProviderEventRetention*` (`./internal/storage/sqlite/store`, fails if
upstream renames a column the purge reads), `TestForkRetentionWiring*`
(`./internal/daemon`), all in `protected-tests.sh`.

## Upstream-sync review procedure (mandatory)

Never use GitHub's "Sync fork" button, `gh repo sync` or the merge-upstream
API. Every sync goes through a `sync/upstream-YYYY-MM-DD` PR, so the
`Fork guard` workflow reviews it and runs the protected tests.

```sh
git fetch origin && git fetch upstream

# 1. Review what upstream would bring in. Exit 0 = clean, 2 = needs review.
scripts/fork/upstream-guard.sh origin/main..upstream/main | tee /tmp/upstream-guard.md

# 2. Read every flagged section and the commits behind it.
git log --oneline origin/main..upstream/main -- <flagged path>
git show <commit> -- <flagged path>

# 3. Merge on a sync branch (merge, never rebase or force-push).
git switch -c sync/upstream-$(date +%F) origin/main
git merge --no-ff upstream/main

# 4. Re-run the guard on the merge result and run the protected tests. The test
#    script fails when a protected test fails, or when a listed test file or go
#    test selection disappears or drops below its floor.
scripts/fork/upstream-guard.sh origin/main..HEAD
(cd frontend && npm ci --ignore-scripts)
scripts/fork/protected-tests.sh

# 5. Open the sync PR against the fork only, with the guard report in the body.
git push origin HEAD
gh pr create -R Icosa2050/agent-orchestrator --base main --title "Sync upstream main to $(git rev-parse --short upstream/main)"
```

What to check in each flagged section of the report:

- **DELETED protected files:** a blocker unless the PR keeps an equivalent
  local path and test.
- **Fork fleet seam markers removed:** a blocker. Restore the seam (see Fleet
  seams) when resolving the merge; the protected seam tests must pass.
- **Account / sign-in gating:** any new gate on add, connect, list, the LAN
  listener or the CLI is a conflict (see below).
- **Upstream-domain literals:** a link or host on orchestrator.inc,
  aoagents.dev, trycloudflare.com, posthog.com or a Sentry ingest host in
  source. Links an agent or user sees must point at the local app or the fork;
  hosts must stay behind explicit opt-in.
- **New credential kinds / LAN dispatch:** a new `CredentialKind`, agent tokens
  on the LAN listener, or a LAN dispatch branch that skips `authMiddleware`.
  Check the device-credential rule still refuses everything but a paired
  device or the account token on its paths (`Fork: auth seam` markers).
- **Outbound endpoints, DSN / API-key defaults:** a new endpoint must require explicit opt-in; an absent opt-out is not consent. Dev builds must keep empty DSNs.
- **Telemetry opt-out / dev DSN guard changed:** the `telemetry_opt_out` marker
  must still stop export, and an opted-out install must stay opted out after
  the sync.
- **Migrations:** check that they do not move local data or credentials into
  cloud-only tables, and that they apply on top of the fork's schema.
- **Packages:** check for new telemetry or cloud SDKs, and keep the fork's
  versions from #18 or newer.
- **CI workflows / AGENTS.md:** upstream cloud-contract or boundary guards must
  not start failing local-only fork changes.

## Resolving a conflicting upstream change

1. Stop the sync. Note the offending commits in the sync PR description and
   ask the owner.
2. In the sync PR, keep the upstream change wherever possible, but restore the
   local capability: for example, keep the cloud path while leaving manual or
   signed-out paths ungated, or put a new endpoint behind the opt-out. Add or
   keep a regression test in the protected test set.
3. The owner reviews and merges. Merge with a merge commit; do not rebase or
   force-push `main`.
4. If upstream removes a capability outright (code moved to the private
   control plane), keep the fork's implementation and record it as a fork-only
   change in the table above.

## Sync 2026-11-16 additions

- `ao triage`, the bundled bug-triage skill, duplicate search, posting URL
  validation and Report a problem links target `Icosa2050/agent-orchestrator`.
  Terminal posting retains the default-no `[y/N]` confirmation; in-app agents
  must preview the full payload and obtain an explicit yes. `TestForkTriageTargetsFork`
  protects the destination and rejects upstream issue URLs.
- Agent-account routes at `/api/v1/agents/accounts` (including nested paths)
  require a paired per-device token or the account token on the authenticated
  LAN listener. The shared pairing password is always refused for this area,
  independently of `require-device-credentials`. The primary loopback listener
  remains unchanged. `TestForkAgentAccounts*` covers password refusal, paired
  device acceptance, revocation, account tokens, loopback and strict origins.
- Session deep-link readiness follows manual host-list completion even while
  signed out; signing out must not imply that hand-paired hosts cannot exist.
- Upstream #8492's rotated Sentry DSNs remain behind the existing explicit
  consent and legacy opt-out veto. Daemon tests use the rotated production DSN
  with an injected recording transport; Electron tests use the current default.

## Desktop host-profile platforms

`~/.ao/icosa-desktop.json` is supported on macOS and Linux. Electron and the Go
CLI validate its owner, owner-only POSIX permissions, schema and paths before
using it; malformed or unsafe profiles fail closed even with environment overrides.
Windows ignores this file entirely, including malformed or unreadable files:
POSIX mode/uid checks cannot establish Windows ACL safety. No Windows profile
support is claimed until an ACL-based contract is implemented in both readers.
On Windows, explicit `AO_DATA_DIR`, `AO_RUN_FILE` and `AO_PORT` still win over the
approved defaults (`~/.ao/dev/data`, `~/.ao/dev/running.json`, port 3002).

## Sync 2026-11-29 additions

- `ao serve` (upstream #8799) starts its daemons with `AO_TELEMETRY_REMOTE=off`
  unless `telemetry_opt_in` grants consent (the opt-out marker still wins),
  and so never prints its "shares anonymous usage analytics" notice by
  default. `TestForkServeTelemetryNeedsExplicitOptIn`.
- Remote host update (upstream #8446) is off: the self-hosted service path
  runs upstream's `setup-self-hosted.sh` from OrchestratorInc main and would
  install upstream's release over a fork host, and the local-distribution app
  reports its own updates unsupported. `hostupdate.New` selects no update kind
  (`forkRemoteHostUpdates`); hosts still report their version.
  `TestForkHostUpdateNeverOffersRemoteUpdates`.
- The LAN listener's device-credential rule also covers the loopback tunnel
  `/api/v1/loopback-tunnel` (upstream #8789), which reaches every loopback
  service on a host. `TestForkLoopbackTunnelRequiresDeviceCredentials`; the
  accounts test covers upstream #8555's `/api/v1/agents/accounts/api-keys` and
  `/{id}/api-key`.
- `remotes:loopbackReach` is gated by host ownership (`requireOwnedHost`), not
  `requireAccount`, so manual hosts keep working signed out (`remotes-main.test.ts`).
- Upstream #7942's commit/PR attribution beta defaults off
  (`TestForkCommitAttributionDefaultsOff`).
- GitHub CI: upstream #8875 counts current cancelled checks as failing; fork #47
  still treats a cancelled run that a newer run of the same workflow and event
  replaced as superseded (pending, not failing). `TestSupersededCancelledRunIsNotACIFailure`.
- Fork #6 keeps a finished Chat automation worker's session (also when a
  spawning run is adopted); upstream #8886 closes other finished runs,
  including a live orchestrator, and releases unfinished ones at the next
  occurrence.
- Usage is shown by upstream's footer button (#8996/#9220); the fork's top-nav
  Usage row was dropped.
- Report a problem (`ReportProblemContent.tsx`) offers only the fork's GitHub
  issues (Icosa2050/agent-orchestrator) in the local build: upstream's email
  (untrivial.ai / orchestrator.inc) and Discord entries are filtered out by
  `renderer/lib/fork-report-links.ts` at a `Fork: report seam (FORK.md)`
  marker, which the guard counts with the fleet and usage seams. Upstream's
  list stays inline so its edits keep merging. `fork-report-links.test.ts`,
  `ReportProblemContent.test.tsx` ("renders no upstream contact links").
- The disk seam's reverse-proxy exception also covers upstream's device hub
  (`/api/v1/sessions/{id}/device/hub/*`, a third `httputil.ReverseProxy`), so
  its proxied Cache-Control is not overridden (`TestForkDiskKnowsEveryAPIReverseProxy`).

## Sync 2026-12-07 additions

Pass 1 merges upstream `20e0dbc615` (#9639); pass 2 brings the rest.

- **LAN hooks (upstream #9169).** Upstream serves `POST /hooks/{hookKey}` on
  the LAN listener without auth, so a hook key alone starts an agent run. The
  fork routes it through `authMiddleware` (`lan_listener.go`, `Fork: auth seam`)
  and adds `/hooks` to the device-credential rule: a paired device or the
  account token is needed, the shared pairing password is refused. Loopback
  callers keep calling hooks without a credential.
  `TestForkLANHooksRequireCredential`, `TestLANManagerHookCallsNeedAuth`.
- **Remote computer use (upstream #8810)** is in the device-credential rule as
  well (`/api/v1/remote-computer-use`), on top of upstream's device-only
  controller check. `TestForkRemoteComputerUseRequiresDeviceCredential`,
  upstream `TestRemoteComputerUse*`. The desktop's "Run computer use on"
  works signed out for manual hosts (since the 2026-12-13 sync through
  upstream's lend model, `remotes:setLend`; `remotes:setComputerUseTarget`
  is gone).
- **Limit history accepts any provider.** Upstream #9394 records Agy limit
  readings; fork migration `20261207095025799_fork_agent_limit_periods_any_provider`
  relaxes the CHECK on `agent_limit_periods`/`agent_limit_days`, which
  `RecordAgentLimitReadings` folds into in the same transaction. It is
  timestamped after the pass-2 upstream head, so pass-1 and pass-2 builds
  share the schema head. `TestForkLimitPeriodsAcceptAnyProvider`,
  `TestForkUpgradeKeepsLimitHistory` (upgrades an exact fork-main ledger).
- **Newer-schema refusal (upstream #6807).** A build refuses an `ao.db` whose
  newest applied migration is newer than its own head. Rolling a host back
  from this sync to an older build needs a restored `ao.db` backup or
  `AO_ALLOW_NEWER_SCHEMA=1`. Roll the fleet forward together and back up
  `ao.db` before upgrading. `TestOpenRefuses*` in the protected list.
- `upstream-guard.sh` gained the "Upstream-domain literals" and "New credential
  kinds / LAN dispatch" sections and counts `Fork: auth seam` markers.

## Sync 2026-12-07 pass 2 additions

Pass 2 merges upstream `5ffde1ef73` (#10341).

- **Agent tokens are loopback-only (M1, upstream #8921).** The daemon never
  calls `lan.UseAgentTokens`; `authMiddleware` refuses any `aot_` bearer on
  the LAN listener even if a later sync wires the registry back in
  (`AGENT_TOKEN_LOOPBACK_ONLY`, or `DEVICE_CREDENTIAL_REQUIRED` on
  device-grade routes). Device-grade routes (`requiresDeviceCredential`:
  agent accounts, usage, loopback tunnel, `/hooks`, remote computer use and
  now `/api/v1/webhook`, upstream #9855) use an allow-list
  (`forkDeviceGradeCredential`): only `device` and `account` credentials pass,
  so a credential kind upstream adds later fails closed. Loopback keeps
  upstream's grant-checked agent tokens. Upstream's
  `TestRemoteListenerAcceptsAnAgentTokenAndKeepsItGated` is rewritten to the
  fork rule. `TestForkAgentTokenRefusedOnLANListener`,
  `TestForkDeviceCredentialKindAllowlist`,
  `TestForkAgentTokenWorksOnLoopbackWithinGrant`,
  `TestForkWebhookRequiresDeviceCredential`.
- **CLI host model (M4/M5, upstream #9384/#9846/#9666).** Upstream's
  `ao remote` tree (`remote.go`) is kept with fleet seams; the fork's saved
  remotes (`ao remote add/ls/rm`) live in `fork_remote.go` and the account
  refusals in `fork_account_cli.go`. Root `--host`/`$AO_HOST` and `--fleet`
  still read saved remotes (`fleet.go`); upstream's per-command `--host`
  (account machines) is not registered and its Cloud/account transports stay
  inert. `ao remote on` opens the LAN listener without an account (`--lan`
  adds the managed tunnel); `ao remote link`, `ao login` and `ao hosts`
  refuse before any request leaves this machine (the CLI's loopback
  invocation ping to the local daemon still runs); `ao logout` stays. `--host cloud` / `AO_HOST=cloud` refuse and
  `cloud` is a reserved remote name. `ao token` has its own `--host`
  (upstream Cloud API keys) that shadows the root flag; the fork refuses any
  value there (`forkRefuseTokenHost`). An explicit empty `--host` (an unset
  shell variable) is a usage error, never a local run.
  `TestForkHostEmptyValueRefused`.
- **Identity probe vs preview origins.** The LAN listener's unauthenticated
  `GET /api/v1/identity` exemption no longer applies to a preview Host
  (`isPreviewHost`), which the shared router would serve as a session
  artifact. `TestForkIdentityProbeIgnoresPreviewHost`.
- **Automation run completion.** Upstream's kept-session and manual-run paths
  complete runs after their own evidence, so `CompleteAutomationRun` is
  upstream's unconditional write again; fork #6's Chat-evidence gate lives in
  `CompleteSettledAutomationRun`, used where a live worker's run completes.
- The installed `using-ao` skill index drops upstream's `ao cloud` row; the
  rest of its command pages still describe upstream Cloud flags, which the
  CLI refuses (`TestForkPromptHasNoCloudSection` also reads `SKILL.md`). #9846's refusal of `--host` with
  `AO_TOKEN` applies only outside a session (`AO_SESSION_ID` empty, and it also refuses `--fleet` reads when remotes are saved, `TestForkHostFleetWithAgentTokenOnlyRefusedOutsideASession`; "outside a session" is `callerSession()`, so a session's user terminal tab counts as outside, `TestForkHostAgentTokenInSessionTerminalTabRefused`):
  Orchestrator never injects `AO_TOKEN` into its sessions (tokens are minted
  only by `ao token create`), and in-session dispatch helpers such as
  `ao usage limits --host <name>` keep working. `--dry-run` with `--host`
  is a usage error. Upstream's account/Cloud CLI tests (`login_test.go`,
  `cloud*_test.go`, `TestProjectAddWithHostSendsPathUnchanged`) are removed.
  `TestRemoteHost*`, `TestForkRemote*`, `TestForkLoginAndHostsRefuse`,
  `TestForkHost*`, `TestForkDryRunRefusedWithHost`.
- **Local session links and one OS scheme (M6/M7).** Session `url` fields are
  `icosa-orchestrator://sessions/{project}/{id}[?host=]`
  (`controllers/fork_session_link.go`), never a hosted page. Only the fork
  scheme is registered (`forge.config.ts`, `session-deep-link.ts`:
  `Fork: scheme seam`). `TestForkSessionLinkURLIsLocal`.
  A link's `?host=` survives `normalizeSessionDeepLink`, and the shell
  resolves it on that machine only (this one, by `/api/v1/identity`, or that
  saved remote), reporting it unavailable instead of opening a same-id session
  on another machine (`renderer/lib/fork-session-link-host.ts`, `_shell.tsx`:
  `Fork: fleet seam`). `fork-session-link-host.test.ts` (protected) and the
  shell tests "fork: links that name their machine".
- **No Orchestrator Cloud in prompts (M8, G7).** The orchestrator prompt has no
  "Orchestrator Cloud" section (`prompt.go`, `cloud: false`), `ao cloud`
  refuses, and the first-run onboarding guide (#9724) is rewritten line by
  line (`fork_onboarding_prompt.go`): no pricing, Cloud, Sign in highlight or
  hosted docs links; phone pairing needs no account; analytics off by
  default. `TestForkPromptHasNoCloudSection`, `TestForkOnboardingPromptIsLocal`.
- **Windows `botrepos` test paths (#9474/#9678).** Upstream's
  `botrepos/workspace_test.go` compared `git worktree list` (which prints
  `C:/...` on Windows) with `filepath` paths, so two Destroy tests failed in
  the windows-workspace lane and the negative checks passed vacuously. A
  `worktreeList` helper returns the list with OS separators, and `listed`
  also matches the path with its existing part resolved (Windows runners give
  `t.TempDir` an 8.3 short name, git prints the long one). Test-only.
- **Windows CLI test paths.** Upstream's `TestBotCreatePostsDefinitionWithAbsoluteRepoPaths`
  and `TestE2E_SpawnAndProjectAddDTORoundTrip/project_add` expected the
  literal `/src/web` and `/repo/mer`; the CLI resolves them with
  `filepath.Abs`, which adds a drive on Windows. The expected values now come
  from `filepath.Abs` too (unchanged on Unix). Test-only.
- **`ao serve` loser race.** Upstream's `stopLosingChild` killed a started
  child that had already exited when the winner was seen ready before the
  exit notice was forwarded (flaky `TestServeAcceptsConcurrentWinnerAfterChildExit`
  on the macOS cli-e2e lane). It now waits up to 100 ms for that notice
  (`serve.go`, `Fork: serve race fix`).
- **Host installer test (#9355).** `scripts/install.test.sh` section 16 writes
  its fake run file to `~/.ao/dev/running.json`, the Icosa build's default run
  file (host launch profile), which the bundled `ao status` reads; upstream's
  `~/.ao/running.json` made every host-package job fail.
- **No Sentry DSN for Icosa versions.** The bundle carries upstream's
  hard-coded Sentry DSNs (#9630), resolved only for a published build
  (`AO_PUBLISHED_BUILD=1`, which `build-icosa-local.sh` unsets) with a
  published version (`-icosa.N` never matches). `fork-sentry-dsn.test.ts`
  pins the version gate for the daemon and Electron main.
- **No Cloud host directory publish (Codex #3).** Upstream's remote-host
  directory publisher sends the machine's remote address and account-token
  digest to the AO Cloud control plane whenever an `AccountTokenHash` is
  persisted (and since this sync, the Tailscale address too). `daemon.go`
  starts `forkRemoteHostAddressPublisher` instead, which sends nothing
  (`fork_remote_host_publisher.go`, `Fork: cloud seam`); upstream's publisher
  and its tests are kept unwired. `TestForkRemoteHostPublisherNeverPublishes`
  (persisted hash, LAN running, remote access on → zero requests),
  `TestForkRemoteHostPublisherIsWiredInDaemon`.
- **Updater never crashes main (owner, pass 2).** electron-updater builds its
  platform updater on first read of `autoUpdater`, and `MacUpdater` throws for
  a non-semver app version; read at module load that was an uncaught exception
  and a crash dialog. `main/fork-updater-guard.ts` resolves it lazily: under
  `LOCAL_DISTRIBUTION` it is never built, otherwise a construction error is
  logged once and an inert updater (no network) stands in, and
  `getUpdateStatus()` reports `unsupported` (`auto-updater.ts`: `Fork: updater
  seam`). `fork-updater-guard.test.ts` (protected).
- **Local build telemetry (G1).** `build-icosa-local.sh` unsets the release
  PostHog key/host, official-build flag and Sentry DSNs before packaging.
  `build-icosa-local.node-test.mjs` ("release telemetry env never reaches
  packaging").
- **Use Tailscale (G4, upstream #8993)** stays off unless the user turns it on.
  `TestForkUseTailscaleOffByDefault`.
- **First-launch CLI link (G6, upstream #9023)**: `shared/cli-link.test.ts` is
  in the protected list.
- **Usage page.** The fork's fleet Limits view stays; upstream's Cloud usage
  scope (#9438) and upgrade nudge are not merged into `UsageView.tsx`.
- **Access log.** Upstream logs fast successful reads at trace; the fork's
  quiet-poll list now applies only below `routineRequestMaxDuration`, so a slow
  poll logs at info as upstream intends.
- Guard: `upstream-guard.sh` protects `httpd/auth.go`, the CLI
  login/hosts/cloud files, `prompt.go`, the onboarding guide, the session link
  in `controllers/sessions.go` and `forge.config.ts`.

## Updater stays off in the local build

Upstream's updater rewrite (RC channel, `d372156`) added direct GitHub fetches
next to electron-updater: the RC release list (`fetchPublishedReleases`), the
prerelease/nightly yml discovery (`configureDirectPrereleaseFeed`), the Stable
provider and the retirement poll. With `LOCAL_DISTRIBUTION` the updater is
never constructed (`fork-updater-guard.ts`) and every public entry point
returns first, so none of them run. Owner and repo would come from the bundled
`app-update.yml`, baked as `Icosa2050/agent-orchestrator`. Protected:
`fork-updater-guard.test.ts`, and two named tests in `auto-updater.test.ts`
("fork local policy blocks every acquisition/install entry point before
updater I/O"; "fork local build makes no network request from any updater
entry point or channel", which spies on `fetch` and `http(s).request/get`
across all eight entry points, all four channels and 48 hours of timers).
`protected-tests.sh` rows can name one test that must pass.

## Lent computer use checks the chat's target

Upstream's `Call` (`service/computeruse/computeruse.go`, #10515) forwards to a
lending Mac before `checkTarget` runs, so a chat set up on Mac A would send its
clicks and keystrokes, with A's coordinates and window IDs, to Mac B once B
lends its screen. The fork applies the same check to the lender
(`fork_lent_target.go`, `Fork: lend seam` in `Call`): a nonempty target that is
not the lending Mac's host ID is refused with `COMPUTER_USE_TARGET_CHANGED`
before anything is sent; an empty target and the lender's own host ID pass.
`TestForkLentCallChecksTheChatTarget` (protected). An upstream fix candidate.

## A full prompt journal keeps the agent running

Upstream's chat host stopped the agent mid-turn once one turn's provider
output passed the 256 MiB ACP prompt journal (a Claude worker reading about
160 pictures in one turn; each picture is journaled three times). The fork
keeps the agent running (`persistenthost/acp_journal.go`, `acp_relay.go`
`providerFrame` and `replayOverflowResultTo`, `host.go` `handle`): the journal
stays full until its next reset, frames past it are relayed unjournaled
(delivered live, or held in the bounded detached buffer), and a reattach
writes the turn's result after that buffer. A later replay of that turn lacks
the frames past the limit. Tests: `TestACPHostKeepsProviderRunningWhenPromptJournalIsFull`,
`TestACPHostReplaysTurnResultAfterFramesPastFullJournal`,
`TestACPRelayRelaysFramesAFullJournalCannotHold`. An upstream fix candidate.

## Move disabled

Upstream's session move between computers (#11233) and project move are
**turned off** in the fork (owner decision on the PR #67 review, 2026-12-13).
The fork does not patch upstream's move code: `gitworktree/workspace.go`,
`gitworktree/transfer.go`, `session_manager/transfer.go`,
`service/session/host_move.go` and `service/session/project_move.go` stay
byte-identical to upstream (the earlier assume-unchanged fix `163462abf3` was
reverted). The findings are to be reported upstream:

- A move can lose work: edits to `--skip-worktree` or assume-unchanged files,
  and new files hidden by `status.showUntrackedFiles=no`, are not sent, and
  the source worktree is removed.
- Replaying a failed cleanup force-removes the worktree, including the ignored
  files the backup step was meant to save; a late cancel can delete
  `cleanup.json` (or another session's pending archive) when the store
  deleted no row.
- A retry after a lost destination reply can run the session on both
  computers (`TRANSFER_PENDING` rollback resumes the source unconfirmed).
- Cancelling races the switch to "moving", so a cancelled move can go ahead.
- Project move counts a session whose source commit failed as moved, and hands
  issue intake to a destination project without checking its repository.
- The bundle excludes commits found on any remote (`--remotes`), which a fresh
  destination clone of `origin` cannot fetch.
- The desktop passes a saved address without a scheme (`192.0.2.1:3011`) to the
  daemon's identity check.
- Lent computer use (upstream #10515, not a move finding, listed here for the
  same upstream report): a lent call uses `remoteResult`'s 64 MiB response
  budget, but the browser runtime link carries 8 MiB frames
  (`MAX_RESULT_BYTES`, `maxRuntimeFrameBytes`), so a large screenshot fails
  with `BROWSER_RESULT_TOO_LARGE` after the action already ran, and a retry
  can repeat it (`service/computeruse/remote.go`). Not fixed in the fork.
- Lent computer use, residual takeover race (PR #67 review): the fork's
  target check (`forkCheckLentTarget`) runs before dispatch, but a Mac that
  finishes a takeover in between still receives the call, because
  `Broker.Execute` picks the current connection. Not fixed in the fork; a full
  fix needs upstream lend/broker internals (about 55 lines):
  `browserruntime/broker.go` gets an `ExecuteIf(ctx, accept func(net.Conn) bool, ...)`
  checked under `b.mu` where the request is registered (`if b.conn == conn`),
  so the request is pinned to the checked connection and a later takeover fails
  it instead of redirecting it; `lend/lend.go` keeps a conn-to-Mac-host-ID map
  (set in `ServeHTTP`, read without `l.mu` to avoid lock inversion) behind an
  `ExecuteFor(macHostID)`; the fork passes the expected host ID from
  `fork_lent_target.go` through `lentRequest` (optional interface, so upstream
  test fakes stay unchanged), plus a protected race test.

What refuses, with `MOVE_DISABLED_IN_FORK` and "Moving sessions between
computers is turned off in this build until upstream fixes known data-loss
issues" (`Fork: move disabled` markers, counted by the guard):

- Daemon (`httpd/fork_move_disabled.go`, mounted in `router.go` after the
  access gate, so loopback and the LAN listener both refuse; 403):
  `POST sessions/{id}/transfer/prepare`, `GET sessions/{id}/transfer/{t}/archive`,
  `PUT sessions/transfer/{t}/archive`, `POST sessions/transfer/receive`,
  `POST sessions/{id}/transfer/commit`, `POST sessions/{id}/move`,
  `POST sessions/{id}/move-request` (the agent's ask to move),
  `POST projects/{id}/move`, and the cancels, which can delete transfer files:
  `POST sessions/{id}/transfer/cancel`, `POST sessions/transfer/{t}/cancel`
  and `DELETE sessions/{id}/move`. Reads of move state and clearing an agent's
  move request stay open.
- Startup: `ReconcileBackground` does not replay an interrupted move's cleanup
  (`retryTransferCleanup` calls `CommitTransfer` outside the HTTP gate and
  force-removes the worktree). Transfer folders, `cleanup.json` markers and
  worktrees an earlier build left stay as they are; one line is logged
  (`session_manager/fork_move_disabled.go`).
- CLI: `ao session move` / `ao project move` exit 5 before resolving a host;
  `--status` still works, `--cancel` is refused by the daemon.
- Desktop: `remotes:startMove` returns the 403 shape without calling the
  daemon, and `useMoveTargets` offers no targets, so the session menu's
  computers, the sidebar's Move project menu and the move banner's targets
  are hidden.

Not covered: the older Orchestrator Cloud move (`controllers/session_moves.go`,
export/import, unchanged by this sync and Cloud-only) is not part of the
switch.

To turn moving back on: set `forkmove.Enabled` (`backend/internal/forkmove`)
and `FORK_MOVE_ENABLED` (`frontend/src/shared/fork-move.ts`) to true, then
update the guard tests (`TestForkMoveDisabled*`, `fork-move-disabled*.test.*`)
and this section. Upstream's own move tests keep running meanwhile: the CLI
and controller ones through the test-only `forkmove.AllowInTests` (only test
files may call it), `remotes-main.test.ts` with the switch mocked on.

## Sync 2026-12-13 additions

Pass 1 merges upstream `9a56cfeaa9` (#10819, merge `072bf9ae8f`, 19
conflicts); pass 2 merges `d3781936bc` (#11248, merge `eadcd981ab`, 27
conflicts). Fork fixes: `84794e8ddc` (pass 1), `97004edb21` (pass 2).

- **Report lanes (upstream report coordinator rewrite).** Upstream claims
  reports per `domain.ReportLane`. The fleet router now runs after the claim
  (`deliverLane` → `routeClaimed`, `PreparePiggyback` → `routePiggyback`,
  both `Fork: fleet seam`) and acknowledgement notes are lane-based. With no
  active orchestrator a report stays pending and unclaimed (upstream's
  defer-until-recipient rule); `TestForkReportRouter*` follow that.
- **Linux URL handler and `ao-app://` (upstream #10834).** Upstream registers
  `ao-app://` and `ao://` and writes an AppImage `.desktop` handler. The fork
  registers only `icosa-orchestrator` there too: `linux-url-handler.ts`
  writes `icosa-orchestrator.desktop` for that scheme only, `start.go`'s
  `linuxURLSchemes` is `icosa-orchestrator` (`Fork: scheme seam`) and
  `registerSessionProtocol` still returns false. Cloud sign-in callbacks
  (`cloud-auth.ts`) use `icosa-orchestrator://` (they stay inert without an
  account). `linux-url-handler.test.ts`, `session-deep-link.test.ts`.
- **Remote hosts on upstream's lend model (#10515).** `remotes-main.ts` is
  upstream's file with the manual-pairing rules re-applied: list, add,
  update, connect, preview, agent browser, external links and loopback reach
  work signed out for manual hosts (`requireOwnedHost`,
  `refuseForeignCollision`), account sync never imports, prunes or links a
  manual pairing, and lending works signed out. `remote-host-removal.ts`
  deletes a host on Cloud only when it is account-linked (`accountLinked`),
  never for a manual pairing. `remotes-main.test.ts` "(fork #14)",
  `remote-host-removal.test.ts` "never contacts Cloud for a manual pairing".
- **LAN listener: lend and move (upstream #10515, #11233).** `/api/v1/lend`
  and the session/project move routes ride the LAN listener. An `aot_` agent
  token is refused there (`AGENT_TOKEN_LOOPBACK_ONLY`) with or without
  `UseAgentTokens`, no credential gets 401, a paired device passes; a move
  POST over LAN never reaches its handler.
  `TestForkLANLendAndMoveKeepTheLANRule` (protected). `/api/v1/lend` also
  accepts the shared pairing password, as upstream; it is not device-grade.
- **`ao session move` / `ao project move` from the CLI** resolve the target
  through `resolveHost` (`cli/client.go`), which reads only the account
  login's hosts, so even with moving on they could not reach a manually
  paired remote. Moving is off in the fork for now (see "Move disabled").
- **Upstream tests adapted to fork rules (sync CI).** Kimi accepts bypass
  through its session modes, so `TestFailureOriginStack` uses accept-edits.
  Helper-error consent needs a schema-3 policy (`TestHelperRecords...` also
  checks that a schema-1 "on" file drops records). `TestLendRefusesAgentToken`
  expects 401 `AGENT_TOKEN_LOOPBACK_ONLY`. `ao session move --host` is refused
  as a remote write. The AppImage registers only `icosa-orchestrator`. Fork
  `usage` commands are `markJSON` (own `--json` flags) and `ao cloud` is in
  `jsonRefused` (`fork_json_refused.go`). The fork's `cloud`, `hosts` and
  `login` are hidden commands. Fork files use `internal/errors`, as upstream's
  lint now requires.
- **Sidebar removal knows account hosts.** `useRemoteHosts` carries
  `accountLinked`, so the sidebar deletes an account host from Cloud and
  shows the "from your account" wording only for one; a manual pairing is only
  forgotten here (`RemoteHostsSection.test.tsx`, `remote-host-retry.spec.ts`).
- **`remote.aoCloud` follows upstream again.** An earlier sync kept the
  pre-#7685 "AO Cloud" text for this key, which sits next to the fork #14
  `remote.signInDescription`. It is not a fork string: every locale now uses
  upstream's "Orchestrator Cloud" (`SessionContextMenuItems.bots.test.tsx`).
  When resolving i18n conflicts around fork #14, take only
  `remote.signInDescription` from the fork side.
- **`ao update` refuses (PR #67 review).** Upstream's `ao update` downloads
  OrchestratorInc's `install.sh` (or `setup-self-hosted.sh --upgrade` on a
  self-hosted host) and runs it, which would replace a fork host's release and
  bypass `forkRemoteHostUpdates`. The fork refuses first, with exit code 5 and
  no version read, process or request (`cli/fork_update.go`,
  `update.go`: `Fork: update seam`). Fork hosts update with Icosa releases
  (the fleet updater). Upstream's `update_test.go` is replaced by
  `TestForkUpdate*` (protected).
- **Keep sessions on merge (upstream #11127, not merged yet).** The fork keeps
  worker sessions open when their PR merges unless the user turns
  archive-on-merge on per project or session. `TestForkKeepSessionsOnMergeByDefault`
  pins `resolveTerminateOnPRMerge` and the seeded record to false for every
  session kind with no setting; `TestForkKeepSessionsOnMergeMigrations` fails
  if a migration backfills `terminate_on_pr_merge = 1` or defaults an
  archive-on-merge column to on (checked against #11127's migration). The
  guard's "Archive-on-merge default" section flags any upstream change that
  touches it. A sync that brings #11127 must keep the fork default off.
  Onboarding's `INITIAL_PROJECT_DEFAULTS.archiveOnMerge` (upstream #8945)
  starts off in the fork (`project-defaults.ts`, `Fork: retention seam`).
  Upstream starts it on, and `saveProjectDefaults` merges every onboarding
  page into those initial values, so saving only the agents page used to
  store archive-on-merge on, and Add Project and the onboarding chat import
  then created projects with `terminateOnPrMerge: true`.
  `fork-keep-on-merge-defaults.test.ts` (protected) fails if it flips back.
- **Telemetry events the fork never sends.** Even with usage analytics
  granted, these upstream additions never leave the machine
  (`Fork: telemetry seam`):
  - backend `PostHogSink` drops `ao.pr_feedback.delivered`,
    `ao.pr_feedback.picked_up` (#10877), `ao.scm_polls.summarized` and
    `ao.scm_providers.rate_limited` before queueing and before sending
    (`adapters/telemetry/fork_denied_events.go`).
    `TestForkDeniedEventsNeverExported` (protected).
  - renderer `before_send` drops `ao.app.web_download_matched` (#10627) and
    `ao.projects.click_target_changed` (#10655) and strips
    `dead_click_zones`, `toast_key`, `queued_steer_count` (#10659),
    `project_click_opens_orchestrator` and the website-match fields
    (`renderer/lib/fork-telemetry-deny.ts`). `fork-telemetry-deny.test.ts`
    (protected).
  - `claimWebDownload` never asks orchestrator.inc whether this network
    downloaded the app (`shared/web-download-match.ts`);
    `web-download-match.test.ts` asserts no request.
  - Upstream's new nightly Sentry DSN sits behind the same published-build
    gate; `fork-sentry-dsn.test.ts` pins it.
- **Fork migration no longer the schema head.** Upstream migrations now sort
  after `20261207095025799_fork_agent_limit_periods_any_provider`;
  `TestForkUpgradeKeepsLimitHistory` requires it applied and the head at or
  after it. Upstream's `20261107222615402_session_transfers` is older than
  migrations fork hosts already applied; goose applies it out of order and
  the upgrade test covers it.
- **Usage page** keeps the fork's `UsageView.tsx`; upstream's `UsageLimits.tsx`
  stays deleted.
- Guard: `upstream-guard.sh` counts `Fork: telemetry seam` markers and has the
  "Archive-on-merge default" section.

## Sync 2026-12-21 additions

Pass 1 merges upstream `96b6dfc209` (merge `2135985bfe`, 8 conflicts); pass 2
merges `81b57aa75e` (merge `585a96884f`, 43 conflicts: Orchestrator V2,
retired bots, ACP 0.118, notifications revamp). Upstream commits after
`81b57aa75e` were not triaged and wait for the next sync.

- **Keep sessions on merge (upstream #11127 merged).** Upstream removed the
  per-project `archiveOnMerge` default and added an app-wide switch. The fork
  keeps it off: `resolveTerminateOnPRMerge` falls back to false
  (`Fork: retention seam`), migration
  `20261210073958715_default_worker_terminate_on_pr_merge` keeps only the
  orchestrator reset and adds `app_settings.archive_on_merge` defaulting to 0,
  and `ArchiveOnMergeNotice` opens only when the switch is on.
  `TestForkArchiveOnMergeSettingDefaultsOff`,
  `TestDefaultWorkerTerminateOnPRMergeMigration`,
  `fork-keep-on-merge-defaults.test.ts`, `ProjectClickOrchestratorNotice.test.tsx`
  (all protected). Turning the switch on does not flip flags already stored on
  sessions; workers spawned after that, with no explicit, project, role, daemon
  or environment policy, take the saved switch (`SetArchiveOnMergeDefault`,
  `fork_archive_on_merge_default.go`), so they archive on merge.
  `TestForkNewWorkersFollowTheArchiveOnMergeSwitch` and the real-git
  `TestForkArchiveOnMergeSwitchAgainstRealGit` (default off keeps the session,
  switch on archives it; both protected).
- **Browser approval gate (upstream #11025 reverted).** Upstream deleted the
  risky-action approval gate. The fork restores `internal/approval`, its
  controller, the browser-service checks and the renderer approval binding;
  `daemon.go` wires `approval.Open` (`Fork: approval seam`).
  `TestForkBrowserApprovalGateIsWired` plus the approval and browser gate
  rows in `protected-tests.sh`. Upstream's new notifications schema has no
  `browser_approval` kind, so approvals show in the session's Browser panel
  only, not in the bell, push or mobile (`approvalnotify` is not restored).
- **No permission bypass for orchestrators (V2).** Upstream runs orchestrator
  chats with fixed bypassed permissions and hides the picker. The fork keeps
  the user's chosen permissions: `fixedPermissionsFor` returns nothing while
  `forkOrchestratorBypass` is off (`chat/fork_orchestrator_permissions.go`,
  `Fork: permission seam`), and `FORK_ORCHESTRATOR_PERMISSIONS_FIXED = false`
  keeps the picker in `SessionChatSurface.tsx`.
  `TestForkOrchestratorKeepsTheUsersPermissions`, `fork-permissions.test.ts`.
  A worker a V2 orchestrator starts runs at the stricter of the orchestrator's
  mode and Auto (upstream assumes a bypassed orchestrator and gives Auto), and
  inherits that mode when nothing is requested (`manager.go`, `Fork: permission
  seam`). `TestForkV2WorkerKeepsTheOrchestratorsStricterMode` (protected).
- **Agent auto-updates opt-in.** `harness-auto-update-store.ts` starts off and
  turns on only for a stored `"true"`; `HarnessUpdateNotice` updates the
  local host only. `fork-harness-auto-update.test.ts` (protected).
- **Telemetry.** Backend also drops `ao.sessions.usage_limited`,
  `ao.sessions.usage_limit_resolved` and the agent-switch events (#11378);
  the renderer drops `ao.sessions.archive_on_merge_changed` (#11127).
- **Remote preview URLs** (`remotes:previewUrls`) check the manual host with
  `requireOwnedHost`, not the account.
- **Onboarding guide removed upstream (#11928).** The fork's no-Cloud
  onboarding seam went with it; `TestForkPromptHasNoCloudSection` now covers
  the worker, orchestrator and V2 prompts (floor 1).
- **Retired bots.** `cli/fork_helpers.go` keeps `orDash`;
  `cli/fork_upstream_cloud_fake_test.go` keeps upstream's Cloud fake helpers
  for tests that still use them. `ao artifact share` on Cloud refuses in the
  local build (`TestArtifactShareOnCloud`).
- **Usage route.** `_shell.usage.tsx` maps upstream's `scope`/`view` search
  onto the fork's `UsageView` tabs.
- **Session list stays out of the disk cache (upstream #9419).** Upstream
  answers `GET /api/v1/sessions` with an ETag and `private, no-cache`, which
  lets Chromium store every poll on disk. `writeJSONWithETag` sends `no-store`
  (`Fork: disk seam`); a client that sends `If-None-Match` still gets 304.
  `TestForkDiskNoStoreOnPolledAPIResponses` (protected).
- **Orchestrator shell refuses the hidden Cloud commands.** `ao cloud` and
  `ao hosts` are hidden in the local build, so `orchestratorshell` no longer
  allows them; `ao usage` stays refused. `TestEveryCommandIsAllowedOrRefusedForAnOrchestrator`.
- **Windows installer** keeps the Icosa NSIS name; upstream's ARM64 suffix is
  not taken.
- Guard: `upstream-guard.sh` counts `Fork: approval seam` and
  `Fork: permission seam` markers.

## Sync 2026-12-28 additions

Pass 1 merges upstream `1361e9ec35` (tmux removal, inclusive; 343 commits,
41 conflicts). Upstream commits after it, including the CLI `--host` clash
(#12706), wait for pass 2.

- **Agent updates never fan out (upstream #11562).** Upstream can push an
  agent update started here to every connected remote host. The fork keeps
  `FORK_HARNESS_UPDATE_FANOUT = false` (`shared/fork-harness-updates.ts`):
  `syncHarnessUpdateToHosts` returns before contacting a host
  (`Fork: update seam`) and Settings → Remote hosts shows no switch for it.
  `fork-harness-auto-update.test.ts` (protected, 5). Upstream's fan-out tests
  run with the seam mocked on.
- **Telemetry.** The daemon denies every failure-alert event
  (`failuretelemetry.Keys`, #12142), including ones a later sync adds there,
  and strips `orchestrator_mode` (#12537) from every payload
  (`forkDeniedPayloadKey`). The renderer denies `ao.orchestrators.mode_changed`
  and strips `orchestrator_mode` from the heartbeat and session-state rollup.
  `TestForkDeniedEventsNeverExported`, `TestForkDeniedPayloadKeysStripped`,
  `fork-telemetry-deny.test.ts`.
- **Cloud spawns (upstream #12207)** are refused on the LAN listener, even for
  a paired device (`lan_listener.go`, `Fork: auth seam`).
  `TestForkLANRefusesCloudSpawns` (protected). On loopback the route is a
  session start tagged with a Cloud origin; the desktop relay that would call
  it needs a Cloud sign-in and stays inert.
- **Orchestrator shell.** The ao command list moved to
  `adapters/chatdriver/localshell/ao.go`; `cloud` and `hosts` stay out of it.
- **Packaging.** Upstream's tmux removal also deleted most of
  `forge.config.test.ts`; the fork keeps its signing, Icosa label, scheme and
  postMake tests, without the tmux cases, and takes upstream's node:sqlite
  "packaged Vite bundle" test. The Icosa build still ships no `Assets.car`.
- `ProjectClickOrchestratorNotice.test.tsx`'s keep-closed check uses the
  renamed "Workers now archive on merge" dialog, so it cannot pass vacuously.
- **Prompts.** The V2 orchestrator prompt (`pkg/orchestratorv2/prompt.md`) drops
  the `ao cloud advise` step for local orchestrators;
  `TestForkPromptHasNoCloudSection` and the adapted
  `TestCloudPromptNamesOnlyWhatCloudHas` check it.
- **Upstream tests adapted.** `TestSessionDelete_DeleteArtifactsOnAnotherMachine`
  is removed (`--host` is read-only); the review `--host` test accepts the
  fork refusal; the lifetime-sessions telemetry test uses a consented sink;
  Cloud sign-out tests use the fork callback scheme; a signed-out project link
  reports the project unavailable, never a Cloud sign-in. Perplexity's
  stop-commands tests skip where the OS hides other processes' environments
  (macOS 27): there the feature cannot find its commands (upstream issue).
- **Hooks lint ratchet**: the fork's `hooks-lint` compares a PR with fork main,
  so upstream code that carries exhaustive-deps findings (accepted upstream)
  counts as new. Nine such lines carry
  `oxlint-disable-next-line react-hooks/exhaustive-deps -- Fork: upstream code from sync 2026-12-28`
  above their dependency arrays; no hook was changed. Drop a comment when
  upstream fixes its line.
- **tmux seam** (`Fork: tmux seam`): `runtimeselect.tmuxPanePIDs` (the start-up cleanup of
  panes an older tmux build left) stops only a process group whose parent is a
  tmux server, and a pane known only by its worktree folder must also end in an
  AO launch tail, so a build or shell that merely runs in an AO worktree (even
  as a user's own tmux pane) is never killed. Guarded by `TestForkTmuxPanePIDsNeedATmuxParent`. Keep it until
  upstream checks pane ownership itself, then drop it. Not fixed: an
  inconclusive cleanup (ps fails) leaves a legacy tmux handle treated as
  exited; no fleet host runs tmux, so check that before updating a host.

## Sync 2026-12-28 pass 2 additions

Pass 2 merges upstream `1361e9ec35..c0721ebf09` (293 commits, 38 conflicts).

- **`--host` stays a saved remote (upstream #12706, #12827).** Upstream sends
  `--host` to a daemon whose run file says `hosted` (an Orchestrator Cloud
  sandbox), adds `spawn --host` and Cloud-session commands (`ao secrets`,
  `ao worker`, `ao repo-request`). The fork's root `--host` still selects a
  saved remote (read-only) and never sets upstream's account target, so a
  hosted run file changes nothing; the loopback daemon refuses `X-AO-Host`
  anyway. Upstream's account-`--host` send, claim-pr and switch tests are
  removed. `TestForkHostedRunFileKeepsHostOffTheDaemon` (protected).
- **Manual hosts without an account (#14).** Upstream's `remotes:connect`
  now requires an account; the fork keeps `getAccountId()` there and in its
  offline branch. The new `remotes:rename` (#13058, #12633) returns false for
  a manual pairing before any account or Cloud call, so the renderer renames
  it locally with `remotes:update`. Covered by the signed-out case in
  `remotes-main.test.ts`.
- **Loopback Host guard (upstream #8981)** wraps only the loopback listener;
  the LAN listener (port 3011, LAN IP or MagicDNS Host) gets the bare router.
  Upstream's `TestServerRejectsForeignHostOnLoopbackOnly` is protected.
- **Superseded CI runs (#47)** sit in front of upstream's new `pkg/githubci`
  rules: `latestCheckRuns` flags them, and `forkDropSupersededCancelled`
  drops the cancelled checks of a replaced run after the newest run per job
  is chosen.
- **Usage.** The fork's Limits table keeps its own view; OpenCode Go
  accounts (#11848) get a harness avatar and sort last.
- `send --attach` refuses a file behind a symlinked folder (upstream
  `openFile`), which on macOS includes `$TMPDIR` and `/tmp`. Upstream code is
  unchanged; its test uses a resolved temp folder.
- **Design lint is blocking (upstream `24ef955`).** Fork-only files that were
  on fork main while the lint was warn-only (the fleet Limits table and limit
  history, the approval-gate UI, `UsageView.tsx`, `CloudUsageLimits.tsx`) are
  in `design-lint-baseline.json` at their counts, through upstream's
  `--rebaseline` rule for code that predates the blocking lint. The counts can
  only go down from here.
- Upstream removed the project-click notice (#13066); its protected
  keep-closed check moved to `ArchiveOnMergeNotice.test.tsx`.
- **Image pasted right after typing (composer).** `ChatComposer.attachFiles`
  reserves the inline chip only beside prose it has read, but the editor
  publishes typing a frame later, so a fast paste lost its chip (fork main and
  upstream alike). The fork flushes the pending snapshot first (`Fork:`
  comment). Drop it once upstream fixes this.
