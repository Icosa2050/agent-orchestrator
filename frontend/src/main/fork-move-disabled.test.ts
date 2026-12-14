// Fork: move disabled (FORK.md, "Move disabled"). The desktop's only way to
// start a move between computers is the remotes:startMove IPC; while moving is
// off it answers with the daemon's refusal shape and never asks the daemon.
import { chmod, mkdtemp, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { RemoteRegistry } from "./remote-registry";
import { registerRemotesIpc } from "./remotes-main";
import { FORK_MOVE_DISABLED_CODE, FORK_MOVE_DISABLED_MESSAGE, FORK_MOVE_ENABLED } from "../shared/fork-move";

type Handler = (event: unknown, ...args: unknown[]) => unknown;

async function remotesFile(): Promise<string> {
	const dir = await mkdtemp(join(tmpdir(), "ao-fork-move-"));
	const path = join(dir, "remotes.json");
	await writeFile(path, `{"remotes":[{"hostId":"h_workbox","label":"workbox","url":"http://192.0.2.1:1","password":"old"}]}`, "utf8");
	await chmod(path, 0o600);
	return path;
}

describe("fork: moving sessions between computers is off", () => {
	it("is off in this build", () => {
		// Turning moving back on is a one-line change here and in backend/internal/forkmove,
		// plus these guard tests and FORK.md.
		expect(FORK_MOVE_ENABLED).toBe(false);
	});

	it("remotes:startMove refuses with MOVE_DISABLED_IN_FORK without calling the daemon", async () => {
		const handlers = new Map<string, Handler>();
		const daemonCalls: string[] = [];
		let daemonBaseReads = 0;
		registerRemotesIpc({ handle: (channel: string, handler: Handler) => void handlers.set(channel, handler) } as never, {
			file: await remotesFile(),
			requireAccount: async () => {},
			registry: new RemoteRegistry(async () => { throw new Error("must not connect"); }),
			identity: async () => { throw new Error("must not check a host's identity"); },
			localIdentity: async () => { throw new Error("must not read this computer's identity"); },
			cloudRequest: async () => { throw new Error("must not call Cloud"); },
			pair: async () => ({ kind: "unsupported" }),
			authErrorCode: async () => undefined,
			deviceName: async () => "Test Mac",
			getAccountId: async () => "acct",
			localDaemonBase: () => { daemonBaseReads++; return "http://127.0.0.1:3001"; },
			daemonFetch: (async (url: string | URL | Request) => {
				daemonCalls.push(String(url));
				return Response.json({ move: { state: "moving" } }, { status: 202 });
			}) as typeof fetch,
		} as never);
		const startMove = handlers.get("remotes:startMove");
		expect(startMove).toBeDefined();
		const refusal = { ok: false, status: 403, body: { error: "forbidden", code: FORK_MOVE_DISABLED_CODE, message: FORK_MOVE_DISABLED_MESSAGE } };
		for (const hostId of ["h_workbox", "h_unknown"]) {
			await expect(startMove!({}, hostId, "web-3", { projectId: "web", stopTurn: true })).resolves.toEqual(refusal);
		}
		expect(daemonCalls).toEqual([]);
		expect(daemonBaseReads).toBe(0);
	});
});
