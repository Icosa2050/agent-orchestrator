// Fork: move disabled (FORK.md, "Move disabled"). While moving is off the
// desktop offers no computer to move a session or project to, so the session
// menu, the sidebar's Move project menu and the move banner show no targets.
import { renderHook } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { useMoveTargets } from "./useMoveSession";

const state = vi.hoisted(() => ({ enabled: false }));

vi.mock("../../shared/fork-move", async (importOriginal) => {
	const actual = await importOriginal<typeof import("../../shared/fork-move")>();
	return { ...actual, get FORK_MOVE_ENABLED() { return state.enabled; } };
});
vi.mock("@tanstack/react-router", () => ({ useNavigate: () => vi.fn() }));
vi.mock("./useWorkspaceQuery", async (importOriginal) => ({
	...(await importOriginal<typeof import("./useWorkspaceQuery")>()),
	useWorkspaceQuery: () => ({ data: [{ id: "web", name: "web", repoKey: "github.com/acme/web", sessions: [] }] }),
	useRemoteWorkspaces: () => ({ data: [{ id: "web-b", name: "web", hostId: "h_b", repoKey: "github.com/acme/web", sessions: [] }], failedHostIds: [] }),
}));
vi.mock("../lib/host-clients", async (importOriginal) => ({
	...(await importOriginal<typeof import("../lib/host-clients")>()),
	labelForHost: () => "Build Box",
}));

beforeEach(() => { state.enabled = false; });

describe("fork: no move targets while moving is off", () => {
	it("ships with moving off", async () => {
		const actual = await vi.importActual<typeof import("../../shared/fork-move")>("../../shared/fork-move");
		expect(actual.FORK_MOVE_ENABLED).toBe(false);
	});

	it("offers no computer to move to, though one has the same repository", () => {
		const { result } = renderHook(() => useMoveTargets({ workspaceId: "web" }));
		expect(result.current.targets).toEqual([]);
		// The fixture does offer a target when moving is on, so the check above is meaningful.
		state.enabled = true;
		const on = renderHook(() => useMoveTargets({ workspaceId: "web" }));
		expect(on.result.current.targets.map((target) => target.hostId)).toEqual(["h_b"]);
	});
});
