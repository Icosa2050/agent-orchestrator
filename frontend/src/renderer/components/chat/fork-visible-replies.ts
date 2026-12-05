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

// Claude Code's own message as the whole reply: its compaction output and the
// override warning, in Claude Code's exact words, written once or more and
// nothing else. A reply with any other text (an answer that quotes the warning
// or goes on after it, or a reworded warning) counts as written by the agent,
// so an unknown variant falls back to upstream's choice instead of hiding text.
const COMPACTION = /Compacting(?:\.{3}| completed\.)/gi;
const HOOK_WARNING = /(?:\*\*Warning:\*\*|Warning:) A hook blocked the turn from ending \d+ consecutive times?\s*[—–-]+\s*overriding and ending turn\.(?:\s*For Stop\/SubagentStop hooks, check stop_hook_active in the input and return success while it['’]s true\.)?(?:\s*Set CLAUDE_CODE_STOP_HOOK_BLOCK_CAP to raise this limit\.)?/gi;
const isHookWarning = (text: string) =>
	text.search(HOOK_WARNING) >= 0 && text.replace(HOOK_WARNING, "").replace(COMPACTION, "").trim() === "";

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
		if (isHookWarning(item.text) || seen.has(text)) noise.add(item.id);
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

/**
 * Whether a reply asks the reader something: a question mark outside code
 * (fenced blocks, inline spans), links and URLs, which often carry "?" in a
 * query string.
 */
export function forkAsksReader(text: string): boolean {
	const prose = text
		// Fenced blocks: ``` or ~~~ opening a line, closed by a line with the same run, or unclosed to the end.
		.replace(/^ {0,3}(`{3,}|~{3,})[^\n]*(?:\n[\s\S]*?(?:\n {0,3}\1[`~]*[ \t]*(?=\n|$)|$)|$)/gm, " ")
		// Code spans of any backtick run; they may wrap a line but never cross a paragraph break.
		.replace(/(`+)(?:(?!\n[ \t]*\n)[\s\S])*?\1/g, " ")
		// Links and images, label and title included: "[What changed?](notes.md)" asks nothing.
		// A destination has no unquoted spaces, so "[x](should I?)" stays prose.
		.replace(/!?\[[^\]\n]*\]\((?:<[^>\n]*>|[^\s()<>]*)(?:[ \t]+(?:"[^"\n]*"|'[^'\n]*'|\([^()\n]*\)))?[ \t]*\)/g, " ")
		.replace(/<?\b[a-z][a-z0-9+.-]*:\/\/[^\s>)]*>?/gi, " ");
	return /[?？]/.test(prose);
}

/** Ids of a turn's replies that ask the reader something and are not noise; they stay out of the fold. */
export function forkAskingReplyIds(items: readonly ConversationItem[]): ReadonlySet<string> {
	const noise = forkReplyNoise(items);
	return new Set(items.flatMap((item) => isReply(item) && !noise.has(item.id) && forkAsksReader(item.text) ? [item.id] : []));
}

/**
 * Whether a turn holds a reply written for the reader: one that is not noise and
 * either asks the reader something (any length: "Should I spawn the worker?" must
 * not fold away) or is longer than a one-line acknowledgement.
 */
export function forkHasSubstantiveReply(items: readonly ConversationItem[]): boolean {
	const noise = forkReplyNoise(items);
	return items.some((item) => isReply(item) && !noise.has(item.id) &&
		(forkAsksReader(item.text) || normalized(item.text).length >= FORK_ANSWER_MIN_CHARS));
}
