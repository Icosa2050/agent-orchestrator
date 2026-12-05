/**
 * Fork-only (FORK.md "Chat seam: visible orchestrator replies"). An orchestrator's
 * settled turn keeps its written answer in view: harness noise after it never takes
 * its place outside "Worked for", and a background-led turn that answered in
 * writing stays out of the background-updates line.
 */

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import { ChatWorkspace } from "./ChatWorkspace";
import { workspaceQueryKey } from "../../hooks/useWorkspaceQuery";
import { chatFixtureEmpty } from "../../lib/chat-fixture";
import type { ConversationItem, ConversationMessage, ConversationSnapshot } from "../../types/conversation";
import { TooltipProvider } from "../ui/tooltip";

const at = (second: number) => `2026-12-04T06:54:${String(second).padStart(2, "0")}Z`;

let sequence = 0;
function message(turnId: string, id: string, role: "user" | "assistant", origin: ConversationMessage["origin"], text: string): ConversationMessage {
	sequence += 1;
	return { kind: "message", id, turnId, sequence, revision: 0, role, origin, streaming: false, createdAt: at(sequence), text };
}
const human = (turnId: string, text: string) => message(turnId, `${turnId}-prompt`, "user", "human", text);
const report = (turnId: string, entry: string) => message(turnId, `${turnId}-report`, "user", "automation", `Reports since your previous turn:\n\n${entry}`);
const reply = (turnId: string, id: string, text: string) => message(turnId, id, "assistant", "provider", text);

function snapshot(items: ConversationItem[], state: "completed" | "running" = "completed"): ConversationSnapshot {
	const turnIds = [...new Set(items.map((item) => item.turnId!))];
	return {
		...chatFixtureEmpty,
		latestSequence: Math.max(...items.map((item) => item.sequence)),
		turns: turnIds.map((id) => ({
			id, state, providerTurnId: `provider-${id}`,
			requestedAt: items.find((item) => item.turnId === id)!.createdAt,
			completedAt: state === "completed" ? items.filter((item) => item.turnId === id).at(-1)!.createdAt : undefined,
		})),
		items,
	};
}

function renderChat(items: ConversationItem[], sessionRole: "orchestrator" | "worker" = "orchestrator", state: "completed" | "running" = "completed") {
	const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
	queryClient.setQueryData(workspaceQueryKey, []);
	render(
		<QueryClientProvider client={queryClient}>
			<TooltipProvider>
				<ChatWorkspace snapshot={snapshot(items, state)} sessionRole={sessionRole} />
			</TooltipProvider>
		</QueryClientProvider>,
	);
}

const ANSWER = "Both hosts are now free for the Orchestrator update. On mini-pro-1, nebrivo-99 has quit its app and released the reservation. It is waiting for my go to continue.";
const STILL_WAITING = "Still waiting on your decisions (seven defects, oil CO2 option) and the App Review build.";
const HOOK_WARNING = "**Warning:** A hook blocked the turn from ending 9 consecutive times—overriding and ending turn.";

function hookTurn(): ConversationItem[] {
	return [
		human("t1", "Is pro-1 free yet?"),
		reply("t1", "status-1", STILL_WAITING),
		reply("t1", "status-2", STILL_WAITING),
		reply("t1", "answer", ANSWER),
		reply("t1", "status-3", STILL_WAITING),
		reply("t1", "warning", HOOK_WARNING),
	];
}

describe("fork: visible orchestrator replies", () => {
	it("keeps a normal turn's last reply in view and its earlier prose under Worked for", async () => {
		renderChat([human("t1", "Inspect the implementation"), reply("t1", "mid", "I found the relevant component."), reply("t1", "final", "The implementation is correct.")]);
		expect(screen.getByText("The implementation is correct.")).toBeVisible();
		expect(screen.queryByText("I found the relevant component.")).toBeNull();
		await userEvent.click(screen.getByRole("button", { name: /Worked for/ }));
		expect(screen.getByText("I found the relevant component.")).toBeVisible();
	});

	it("keeps the answer in view when a Stop-hook warning and repeated status lines end the turn", async () => {
		renderChat(hookTurn());
		expect(screen.getByText(ANSWER)).toBeVisible();
		expect(screen.queryByText(/A hook blocked the turn from ending/)).toBeNull();
		// Expanding the fold still shows everything the turn wrote.
		await userEvent.click(screen.getByRole("button", { name: /Worked for/ }));
		expect(screen.getByText(/A hook blocked the turn from ending/)).toBeVisible();
		expect(screen.getAllByText(STILL_WAITING)).toHaveLength(3);
	});

	it("keeps a question the agent asked mid-turn out of the fold, above the turn's last reply", async () => {
		renderChat([
			human("t1", "Ship the menus work"),
			reply("t1", "progress", "I found the relevant component."),
			reply("t1", "question", "Should I merge [#5051](https://example.com/pr?id=5051) now?"),
			reply("t1", "final", "Merging it once CI is green."),
		]);
		expect(screen.getByText(/Should I merge/)).toBeVisible();
		expect(screen.getByText("Merging it once CI is green.")).toBeVisible();
		expect(screen.queryByText("I found the relevant component.")).toBeNull();
		await userEvent.click(screen.getByRole("button", { name: /Worked for/ }));
		expect(screen.getByText("I found the relevant component.")).toBeVisible();
		expect(screen.getAllByText(/Should I merge/)).toHaveLength(1);
	});

	it("leaves a worker chat's mid-turn question under the fold, as upstream does", () => {
		renderChat([
			human("t1", "Ship the menus work"),
			reply("t1", "question", "Should I merge #5051 now?"),
			reply("t1", "final", "Merging it once CI is green."),
		], "worker");
		expect(screen.queryByText("Should I merge #5051 now?")).toBeNull();
	});

	it("leaves a running turn inline, as upstream draws it", () => {
		renderChat(hookTurn(), "orchestrator", "running");
		expect(screen.getByText(ANSWER)).toBeVisible();
		expect(screen.getByText(/A hook blocked the turn from ending/)).toBeVisible();
		expect(screen.queryByRole("button", { name: /Worked for/ })).toBeNull();
	});

	it("leaves a worker session's turn as upstream draws it", () => {
		renderChat(hookTurn(), "worker");
		expect(screen.getByText(/A hook blocked the turn from ending/)).toBeVisible();
		expect(screen.queryByText(ANSWER)).toBeNull();
	});

	it("keeps a background-led turn that answered in writing out of the background line", () => {
		renderChat([
			report("t1", "[done] [Menus](ao://sessions/proj/proj-285)\nMenus render above the browser."),
			reply("t1", "answer", ANSWER),
		]);
		expect(screen.queryByTestId("background-updates")).toBeNull();
		expect(screen.getByText(ANSWER)).toBeVisible();
	});

	it("keeps a background-led turn that asked the user something in view, however short", () => {
		renderChat([
			report("t1", "[done] [Menus](ao://sessions/proj/proj-285)\nMenus render above the browser."),
			reply("t1", "question", "Should I spawn the worker?"),
			reply("t1", "after", "Noted."),
			report("t2", "[done] [iOS pages](ao://sessions/proj/proj-286)\nPages load over the tunnel."),
			reply("t2", "ack", "Noted, nothing to do."),
		]);
		// The question is not the turn's last reply, so upstream's own "asks" check misses it.
		expect(screen.getAllByTestId("background-updates")).toHaveLength(1);
		expect(screen.getByTestId("background-updates")).toHaveTextContent(/^1 background update/);
		expect(screen.queryByText("Noted, nothing to do.")).toBeNull();
		// The question itself stays out of "Worked for", above the turn's last reply.
		expect(screen.getByText("Should I spawn the worker?")).toBeVisible();
		expect(screen.getByText("Noted.")).toBeVisible();
	});

	it("still folds background turns that wrote only an acknowledgement or harness noise", () => {
		renderChat([
			report("t1", "[done] [Menus](ao://sessions/proj/proj-285)\nMenus render above the browser."),
			reply("t1", "ack", "Noted."),
			report("t2", "[done] [iOS pages](ao://sessions/proj/proj-286)\nPages load over the tunnel."),
			reply("t2", "warning", HOOK_WARNING),
		]);
		expect(screen.getByTestId("background-updates")).toHaveTextContent(/^2 background updates/);
		expect(screen.queryByText("Noted.")).toBeNull();
		expect(screen.queryByText(/A hook blocked the turn from ending/)).toBeNull();
	});
});
