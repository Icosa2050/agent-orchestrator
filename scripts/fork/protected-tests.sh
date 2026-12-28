#!/usr/bin/env bash
# Fork guard (Icosa2050): run the tests that protect local-only operation
# (manual remote pairing, remote proxy, LAN listener, remote-host CLI,
# telemetry opt-out, empty dev Sentry DSNs). See FORK.md.
#
# Usage: scripts/fork/protected-tests.sh [frontend|backend|all]   (default all)
#
# A selection that disappears or shrinks fails, not just a failing test: every
# listed vitest file must exist and pass at least its floor of tests, and every
# go test selection must list at least its floor of tests before it runs.
# Floors are the counts when the guard was added. Raise them when tests are
# added; lower one only in a reviewed PR that explains the removal.
#
# Expects frontend dependencies installed (npm ci --ignore-scripts).

set -euo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
mode=${1:-all}

# path (relative to frontend/), minimum passing tests, and optionally the exact
# title of one test in that file that must pass (for a fork test inside a large
# upstream file). A file may be listed on several lines.
frontend_tests='
forge.config.test.ts 35
src/main/host-launch-profile.test.ts 34
src/main/local-distribution-ipc.test.ts 1
src/main/fork-local-distribution.test.ts 1
src/renderer/components/settings/ForkLocalSettings.test.tsx 2
src/renderer/components/ShareArtifactPopover.test.tsx 68
src/main/remotes-main.test.ts 41
src/main/remotes-ipc.test.ts 8
src/main/remotes-store.test.ts 22
src/main/remote-proxy.test.ts 79
src/main/fork-remote-proxy-no-store.test.ts 21
src/renderer/components/settings/RemoteHostsSettings.test.tsx 12
src/renderer/components/RemoteHostsSection.test.tsx 1
src/renderer/hooks/useRemoteHosts.test.tsx 15
src/renderer/hooks/useRemoteHosts.self.test.tsx 3
src/shared/sentry-config.test.ts 7
src/main/sentry-main.test.ts 19
src/main/telemetry-identity.test.ts 20
src/main/fork-telemetry-defaults.test.ts 8
src/main/fork-version-floor.test.ts 2
src/renderer/fork-local-usage.test.tsx 5
src/renderer/lib/fork-report-links.test.ts 2
src/main/telemetry-policy-file.test.ts 12
src/shared/telemetry-policy.test.ts 18
src/main/desktop-telemetry-controller.test.ts 20
src/renderer/lib/telemetry.init.test.ts 53
src/main/cloud-share.test.ts 20
src/main/cloud-share-ipc.test.ts 20
src/main/cloud-cp-proxy.test.ts 22
src/main/cloud-folder-push.test.ts 84
src/shared/cli-link.test.ts 25
src/main/fork-updater-guard.test.ts 5
src/shared/fork-sentry-dsn.test.ts 2
src/renderer/lib/fork-session-link-host.test.ts 2
src/renderer/lib/fork-telemetry-deny.test.ts 4
src/shared/web-download-match.test.ts 3
src/main/linux-url-handler.test.ts 24
src/renderer/lib/remote-host-removal.test.ts 9
src/main/session-deep-link.test.ts 31
src/renderer/lib/fork-keep-on-merge-defaults.test.ts 4
src/shared/fork-permissions.test.ts 2
src/renderer/stores/fork-harness-auto-update.test.ts 5
src/renderer/components/ProjectClickOrchestratorNotice.test.tsx 1 fork: stays closed while Archive on merge is off, the fork default
src/main/remotes-main.test.ts 1 maps a list of preview addresses in one call with one account check, in order
src/main/fork-move-disabled.test.ts 2
src/renderer/hooks/fork-move-disabled-targets.test.tsx 2
src/main/auto-updater.test.ts 311 fork local policy blocks every acquisition/install entry point before updater I/O
src/main/auto-updater.test.ts 311 fork local build makes no network request from any updater entry point or channel
'

# package (relative to backend/), -run regex (no spaces) and minimum listed tests.
backend_tests='
./internal/httpd ^(TestLAN|TestMobileLAN|TestAccountTokenIssuanceReturnsThroughRealLANListener) 29
./internal/httpd ^(TestForkAgentAccounts|TestForkUsageRequiresDeviceCredentials|TestForkLoopbackTunnel|TestForkLANHooks|TestForkRemoteComputerUse|TestForkAgentToken|TestForkDeviceCredentialKind|TestForkWebhook|TestForkUseTailscale|TestRemoteListenerAcceptsAnAgentToken) 12
./internal/httpd/controllers ^TestRemoteComputerUse 4
./internal/httpd/controllers ^(TestLANOnly|TestTunnelOnly|TestMobileStatus) 19
./internal/cli ^(TestRemoteHost|TestFork(Remote|Login|Host|DryRun)) 20
./internal/httpd/controllers ^TestForkSessionLink 1
./internal/session_manager ^TestForkPromptHasNoCloudSection$ 1
./internal/config ^TestForkHostLaunchProfile 4
./internal/cli ^TestForkCLIUsesHostLaunchProfileWithoutEnvironment 1
./internal/cli ^(TestForkTriage|TestForkPackagedIdentity|TestForkStartMissingInstallDoesNotAcquire|TestForkContainerInstallCheckMatchesMissingInstallError|TestForkLinuxAppImagePath|TestForkNonDarwinScanLocations|TestForkMarkerIdentityOnEveryPlatform|TestForkStartLocalDistributionNotice) 8
./internal/daemon ^TestPublishRemoteHost 1
./internal/daemon ^TestForkRemoteHostPublisher 2
./internal/daemon ^(TestOptOut|TestForkDefaultPolicy) 5
./internal/storage/sqlite/store ^TestForkSessionRetention 1
./internal/storage/sqlite/store ^TestForkArchiveOnMergeSettingDefaultsOff 1
./internal/daemon ^TestForkBrowserApprovalGateIsWired$ 1
./internal/service/chat ^TestForkOrchestratorKeepsTheUsersPermissions$ 1
./internal/session_manager ^TestForkV2WorkerKeepsTheOrchestratorsStricterMode$ 1
./internal/approval ^Test 38
./internal/service/browser ^(TestRiskyClick|TestBenignClickNeverAsks|TestEveryGatedActionPathIsChecked|TestChromeModeIsGated|TestApprovalTimeoutDenies) 6
./internal/storage/sqlite/store ^TestForkCommitAttributionDefaultsOff$ 1
./internal/cli ^TestForkServeTelemetryNeedsExplicitOptIn$ 1
./internal/hostupdate ^TestForkHostUpdate 1
./internal/service/session ^TestDeleteExpired 1
./internal/mobilebridge . 116
./internal/httpd ^(TestForkFleet|TestForkOnDevicePaired|TestForkDeviceToken) 9
./internal/service/report ^(TestCoordinator|TestForkReportRouter) 17
./internal/daemon ^TestForkFleetWiring 1
./internal/cli ^TestForkFleetWrite 3
./internal/adapters/telemetry (OptOut|TestFork) 5
./internal/adapters/telemetry ^TestForkDeniedEventsNeverExported$ 1
./internal/adapters/telemetry ^TestForkDeniedPayloadKeysStripped$ 1
./internal/adapters/telemetry/policyauthority . 4
./internal/forkusage/pricebook . 25
./internal/daemon ^(TestForkDefaultOutboundHosts|TestForkPriceCheckSwitchOff|TestForkProviderUsageOffByDefault)$ 3
./internal/httpd ^TestForkUsageRoutes 3
./internal/cli ^(TestForkUsage|TestForkPAL) 37
./internal/forkusage/reportext . 10
./internal/forkusage/providers . 31
./internal/forkusage/palledger . 14
./internal/observe/usage ^TestForkUsageSeam 1
./internal/storage/sqlite/store ^TestForkUsageDeepSeekEvents 1
./internal/daemon ^TestForkUsageWiring 2
./internal/httpd ^TestForkDisk 7
./internal/forkretention . 10
./internal/storage/sqlite/store ^TestForkProviderEventRetention 4
./internal/daemon ^TestForkRetentionWiring 1
./internal/storage/sqlite/store ^(TestForkLimitPeriodsAcceptAnyProvider|TestForkUpgradeKeepsLimitHistory)$ 2
./internal/storage/sqlite ^TestForkAgentLimitPeriodsAnyProviderUpDown$ 1
./internal/storage/sqlite ^(TestOpenRefuses|TestOpenWithSchemaPolicyAllowsANewerDatabase|TestOpenAcceptsDatabaseAtTheEmbeddedHead) 6
./internal/session_manager ^TestForkKeepSessionsOnMerge 2
./internal/session_manager ^TestForkNewWorkersFollowTheArchiveOnMergeSwitch$ 1
./internal/integration ^TestForkArchiveOnMergeSwitchAgainstRealGit$ 1
./internal/httpd ^TestForkLANLendAndMoveKeepTheLANRule$ 1
./internal/httpd ^TestForkLANRefusesCloudSpawns$ 1
./internal/adapters/runtime/runtimeselect ^TestForkTmuxPanePIDsNeedATmuxParent$ 1
./internal/cli ^TestForkUpdate 2
./internal/httpd ^TestForkMoveDisabled 3
./internal/cli ^TestForkMoveDisabled 2
./internal/session_manager ^TestForkMoveDisabled 2
./internal/service/computeruse ^TestForkLent 1
./internal/httpd ^TestServerRejectsForeignHostOnLoopbackOnly$ 1
./internal/cli ^TestForkHostedRunFileKeepsHostOffTheDaemon$ 1
'

fail() { echo "protected-tests: $*" >&2; exit 1; }

run_frontend() {
	cd "$root/frontend"
	local files=() report
	while read -r file _min _title; do
		[ -n "$file" ] || continue
		[ -f "$file" ] || fail "missing protected test file frontend/$file"
		[[ " ${files[*]-} " == *" $file "* ]] || files+=("$file")
	done <<<"$frontend_tests"
	report=$(mktemp "${TMPDIR:-/tmp}/protected-vitest.XXXXXX")
	npx vitest run --maxWorkers=2 --config vite.renderer.config.ts --reporter=default --reporter=json --outputFile.json="$report" "${files[@]}"
	# vitest's file arguments are substring filters, so check every file ran
	# and kept at least its floor of passing tests.
	# shellcheck disable=SC2016 # JavaScript template literals, not shell.
	GUARD_FLOORS=$frontend_tests node -e '
		const report = JSON.parse(require("fs").readFileSync(process.argv[1], "utf8"));
		const results = new Map(report.testResults.map((r) => [
			require("path").relative(process.cwd(), r.name),
			r.assertionResults.filter((a) => a.status === "passed"),
		]));
		let bad = 0;
		for (const line of process.env.GUARD_FLOORS.split("\n")) {
			const [file, min, ...words] = line.trim().split(/\s+/);
			if (!file) continue;
			const title = words.join(" ");
			const passedTests = results.get(file) ?? [];
			const got = passedTests.length;
			const named = !title || passedTests.some((a) => a.title === title);
			const ok = got >= Number(min) && named;
			console.log(`${ok ? "ok  " : "FAIL"} ${got} passed (floor ${min}) frontend/${file}${title ? ` [${named ? "passed" : "MISSING"}: ${title}]` : ""}`);
			if (!ok) bad++;
		}
		process.exit(bad ? 1 : 0);
	' "$report" || fail "a protected vitest file ran fewer tests than its floor"
	rm -f "$report"
}

run_backend() {
	cd "$root/backend"
	local pkg re min count
	while read -r pkg re min; do
		[ -n "$pkg" ] || continue
		# go test -run passes with "no tests to run"; count the selection first.
		count=$(go test -p 2 -list "$re" "$pkg" | grep -cE '^(Test|Example|Fuzz)' || true)
		echo "go test $pkg -run '$re': $count tests (floor $min)"
		[ "$count" -ge "$min" ] || fail "$pkg -run '$re' selects $count tests, below the floor of $min"
		go test -p 2 -count=1 -run "$re" "$pkg"
	done <<<"$backend_tests"
}

case "$mode" in
	frontend) run_frontend ;;
	backend) run_backend ;;
	all) run_frontend; run_backend ;;
	*) fail "usage: $0 [frontend|backend|all]" ;;
esac
