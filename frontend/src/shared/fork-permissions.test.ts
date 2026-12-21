// @vitest-environment node
import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { FORK_ORCHESTRATOR_PERMISSIONS_FIXED } from "./fork-permissions";

describe("fork: orchestrator chats keep their permission picker", () => {
	it("never fixes V2 orchestrator permissions", () => {
		expect(FORK_ORCHESTRATOR_PERMISSIONS_FIXED).toBe(false);
	});

	it("SessionChatSurface hides the picker only through the fork switch", () => {
		const source = readFileSync(new URL("../renderer/components/chat/SessionChatSurface.tsx", import.meta.url), "utf8");
		expect(source).toMatch(/const permissionsFixed = FORK_ORCHESTRATOR_PERMISSIONS_FIXED &&/);
	});
});
