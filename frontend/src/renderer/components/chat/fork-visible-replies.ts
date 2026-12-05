// Fork-only (FORK.md "Chat seam: visible orchestrator replies").
//
// An orchestrator's settled turn shows one assistant message outside the
// "Worked for" fold. Upstream keeps the last non-empty one, which can be harness
// noise: Claude Code's "A hook blocked the turn from ending N consecutive
// times" warning, or the same status line repeated each time a Stop hook sent
// the turn back. These helpers pick the last substantive reply instead, and say
// whether a background-led turn holds a written answer, so it is not folded into
// the background-updates line.

import type { ConversationItem, ConversationMessage } from "../../types/conversation";

// Claude Code's own message, as the whole reply: optionally after its compaction
// output, never inside prose (an answer that quotes the warning stays an answer).
const HOOK_WARNING = /^((?:Compacting(?:\.{3}| completed\.)\s*)*)(?:\*\*Warning:\*\*|Warning:) A hook blocked the turn from ending \d+ consecutive times?\b/i;
const HOOK_WARNING_MAX_CHARS = 400;
const isHookWarning = (text: string) => {
	const match = HOOK_WARNING.exec(text);
	return match !== null && text.length - match[1]!.length <= HOOK_WARNING_MAX_CHARS;
};

const isReply = (item: ConversationItem): item is ConversationMessage =>
	item.kind === "message" && item.role === "assistant" && item.text.trim() !== "";

const normalized = (text: string) => text.replace(/\s+/g, " ").trim();

/**
 * Assistant messages of one turn that are harness noise: a Stop-hook override
 * warning, or a verbatim repeat of an earlier assistant message in the same turn.
 */
export function forkReplyNoise(items: readonly ConversationItem[]): ReadonlySet<string> {
	const noise = new Set<string>();
	const seen = new Set<string>();
	for (const item of items) {
		if (!isReply(item)) continue;
		const text = normalized(item.text);
		if (isHookWarning(text) || seen.has(text)) noise.add(item.id);
		seen.add(text);
	}
	return noise;
}

/** The id of the turn's last assistant message that is not harness noise. */
export function forkLastSubstantiveReplyId(items: readonly ConversationItem[]): string | undefined {
	const noise = forkReplyNoise(items);
	return items.findLast((item) => isReply(item) && !noise.has(item.id))?.id;
}

/**
 * Shortest reply that counts as an answer written for the reader in a
 * background-led turn. One-line acknowledgements ("Noted.", "Merged #5051
 * after CI went green.") stay below it and keep folding into the background
 * line as upstream intends; an orchestrator's summary for the owner (160+
 * characters in every case of the 2026-12-04 incident) is above it.
 */
export const FORK_ANSWER_MIN_CHARS = 140;

/** Whether a turn holds an answer written for the reader: a reply that is neither noise nor a one-line acknowledgement. */
export function forkHasSubstantiveReply(items: readonly ConversationItem[]): boolean {
	const noise = forkReplyNoise(items);
	return items.some((item) => isReply(item) && !noise.has(item.id) && normalized(item.text).length >= FORK_ANSWER_MIN_CHARS);
}
