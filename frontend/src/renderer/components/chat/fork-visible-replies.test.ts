// Fork-only (FORK.md "Chat seam: visible orchestrator replies").
import { describe, expect, it } from "vitest";
import type { ConversationItem } from "../../types/conversation";
import { FORK_ANSWER_MIN_CHARS, forkAsksReader, forkHasSubstantiveReply, forkLastSubstantiveReplyId, forkReplyNoise } from "./fork-visible-replies";

let sequence = 0;
const message = (id: string, role: "user" | "assistant", text: string): ConversationItem => ({
	kind: "message", id, turnId: "turn", sequence: ++sequence, revision: 0, role,
	origin: role === "user" ? "human" : "provider", streaming: false, createdAt: "2026-12-04T06:54:00Z", text,
});
const tool = (id: string): ConversationItem => ({
	kind: "activity", id, turnId: "turn", sequence: ++sequence, revision: 0, activityKind: "command",
	status: "completed", summary: "ls", detail: { command: "ls" }, createdAt: "2026-12-04T06:54:00Z",
});

const HOOK_WARNING = "**Warning:** A hook blocked the turn from ending 9 consecutive times — overriding and ending turn. For Stop/SubagentStop hooks, check stop_hook_active in the input and return success while it's true. Set CLAUDE_CODE_STOP_HOOK_BLOCK_CAP to raise this limit.";
const ANSWER = "Both hosts are now free for the Orchestrator update. On mini-pro-1, nebrivo-99 has quit its app and released the reservation. It is waiting for my go to continue.";
const STILL_WAITING = "Still waiting on your decisions (seven defects, oil CO2 option) and the App Review build.";

describe("fork visible replies", () => {
	it("keeps the last reply of a normal turn", () => {
		const items = [message("p", "user", "Inspect"), message("a1", "assistant", "I found it."), tool("t"), message("a2", "assistant", "Done.")];
		expect(forkReplyNoise(items).size).toBe(0);
		expect(forkLastSubstantiveReplyId(items)).toBe("a2");
	});

	it("skips a trailing Stop-hook warning and the status line the hook made the agent repeat", () => {
		// The shape of nebrivo-1's turn on 2026-12-04: the Stop hook sent the turn back
		// again and again, the agent repeated its status line, then Claude Code
		// ended the turn with a warning.
		const items = [
			message("p", "user", "Status?"),
			message("w0", "assistant", STILL_WAITING),
			message("w1", "assistant", STILL_WAITING),
			message("answer", "assistant", ANSWER),
			message("w2", "assistant", STILL_WAITING),
			message("w3", "assistant", `  ${STILL_WAITING.replace(" and", "\nand")}  `),
			message("warning", "assistant", HOOK_WARNING),
		];
		expect([...forkReplyNoise(items)]).toEqual(["w1", "w2", "w3", "warning"]);
		expect(forkLastSubstantiveReplyId(items)).toBe("answer");
	});

	it("keeps a status line the turn wrote for the first time", () => {
		const items = [message("answer", "assistant", ANSWER), message("status", "assistant", STILL_WAITING), message("warning", "assistant", HOOK_WARNING)];
		expect(forkLastSubstantiveReplyId(items)).toBe("status");
	});

	it("recognises the hook warning glued behind compaction output", () => {
		const items = [message("a", "assistant", ANSWER), message("w", "assistant", `Compacting...Compacting...  Compacting completed.${HOOK_WARNING}`)];
		expect(forkLastSubstantiveReplyId(items)).toBe("a");
	});

	it("recognises the hook warning written twice in one message", () => {
		for (const twice of [`${HOOK_WARNING}${HOOK_WARNING}`, `${HOOK_WARNING}\n\n${HOOK_WARNING}`]) {
			const items = [message("a", "assistant", ANSWER), message("w", "assistant", twice)];
			expect(forkLastSubstantiveReplyId(items)).toBe("a");
		}
	});

	it("recognises the singular wording of the hook warning", () => {
		const items = [message("a", "assistant", ANSWER), message("w", "assistant", "**Warning:** A hook blocked the turn from ending 1 consecutive time—overriding and ending turn.")];
		expect(forkLastSubstantiveReplyId(items)).toBe("a");
	});

	it("keeps an answer that quotes the hook warning", () => {
		const diagnosis = `The Stop hook is the problem. Claude Code ended the turn with "${HOOK_WARNING}" so the hook must check stop_hook_active.`;
		const items = [message("i", "assistant", "I will investigate."), message("d", "assistant", diagnosis)];
		expect(forkReplyNoise(items).size).toBe(0);
		expect(forkLastSubstantiveReplyId(items)).toBe("d");
		expect(forkHasSubstantiveReply(items)).toBe(true);
		// Warning first, then an answer in the same message (short or long): not the bare warning either.
		expect(forkReplyNoise([message("w", "assistant", `${HOOK_WARNING}\n\n${ANSWER}`)]).size).toBe(0);
		expect(forkReplyNoise([message("w", "assistant", `${HOOK_WARNING}\n\nDone.`)]).size).toBe(0);
		expect(forkReplyNoise([message("w", "assistant", `${HOOK_WARNING} Done.`)]).size).toBe(0);
		// A reworded warning is not recognised, so it falls back to being shown, as upstream does.
		expect(forkReplyNoise([message("w", "assistant", "**Warning:** A hook blocked the turn from ending 9 consecutive times. Something new.")]).size).toBe(0);
		expect(forkReplyNoise([message("w", "assistant", `${HOOK_WARNING}\n\n${ANSWER} ${ANSWER}`)]).size).toBe(0);
	});

	it("has no substantive reply when the turn wrote only noise", () => {
		const items = [message("p", "user", "Status?"), tool("t"), message("w", "assistant", HOOK_WARNING), message("e", "assistant", "   ")];
		expect(forkLastSubstantiveReplyId(items)).toBeUndefined();
		expect(forkHasSubstantiveReply(items)).toBe(false);
	});

	it("counts a written answer, but not a one-line acknowledgement, as a reply for the reader", () => {
		expect(ANSWER.length).toBeGreaterThanOrEqual(FORK_ANSWER_MIN_CHARS);
		expect(forkHasSubstantiveReply([message("r", "user", "[done] x"), message("a", "assistant", ANSWER)])).toBe(true);
		expect(forkHasSubstantiveReply([message("r", "user", "[done] x"), message("a", "assistant", "Noted.")])).toBe(false);
		expect(forkHasSubstantiveReply([message("r", "user", "[done] x"), message("a", "assistant", "Merged the rebased #5051 after CI went green.")])).toBe(false);
		// A long answer repeated by a Stop hook counts once; the repeat alone is not an answer.
		expect(forkHasSubstantiveReply([message("a", "assistant", ANSWER), message("b", "assistant", ANSWER)])).toBe(true);
		// A long hook warning is never an answer.
		expect(HOOK_WARNING.length).toBeGreaterThanOrEqual(FORK_ANSWER_MIN_CHARS);
		expect(forkHasSubstantiveReply([message("w", "assistant", HOOK_WARNING)])).toBe(false);
	});

	it("counts a short question to the reader, but not a question mark in code, links or URLs", () => {
		expect(forkAsksReader("Should I spawn the worker?")).toBe(true);
		expect(forkAsksReader("Spawn it now? Or wait for CI.")).toBe(true);
		expect(forkAsksReader("#5051をマージしますか？")).toBe(true);
		expect(forkAsksReader("Merged https://example.com/pr?id=5 after CI.")).toBe(false);
		expect(forkAsksReader("Merged [the PR](https://example.com/pr?id=5).")).toBe(false);
		expect(forkAsksReader("Ran `ls foo?` fine.")).toBe(false);
		expect(forkAsksReader("Done:\n```sh\nfind . -name '?.ts'\n```")).toBe(false);
		expect(forkAsksReader("Done:\n~~~sh\nls foo?\n~~~")).toBe(false);
		expect(forkAsksReader("Ran ``ls `x`?`` fine.")).toBe(false);
		expect(forkAsksReader("Ran `ls\nfoo?` fine.")).toBe(false);
		expect(forkAsksReader("Read [What changed?](./notes.md).")).toBe(false);
		expect(forkAsksReader('Read [notes](./notes.md "What changed?").')).toBe(false);
		expect(forkAsksReader("Read [notes](./notes.md). Merge it?")).toBe(true);
		expect(forkAsksReader("Unclosed `span? stays prose")).toBe(true);
		// Never hide a real question: these shapes are not code or links in Markdown.
		expect(forkAsksReader("Use `~~~` as the delimiter. Proceed?")).toBe(true);
		expect(forkAsksReader("The output ends with a lone ` character.\n\nShould I retry?\n\nRun `test` afterward.")).toBe(true);
		expect(forkAsksReader("[optional](should I enable this?)")).toBe(true);
		expect(forkAsksReader("Done:\n```\nunclosed? fence")).toBe(false);
		expect(forkHasSubstantiveReply([message("r", "user", "[done] x"), message("q", "assistant", "Should I spawn the worker?")])).toBe(true);
		expect(forkHasSubstantiveReply([message("r", "user", "[done] x"), message("a", "assistant", "Noted.")])).toBe(false);
		// A question that is only a Stop-hook repeat does not count twice, but its first copy does.
		expect(forkHasSubstantiveReply([message("q1", "assistant", "Ready to merge?"), message("q2", "assistant", "Ready to merge?")])).toBe(true);
	});
});
