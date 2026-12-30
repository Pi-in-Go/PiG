// SPDX-License-Identifier: MIT
// Port of apps/p4/plugins/transcript/conversation-figures.ts
// The figures below the composer, from the conversation's messages: the newest answer's measure of the context, and an
// estimate of what came after it. An answer still being written changes nothing until a request of it is measured.

import { type FiguresSnapshot, promptOf } from "./figures.ts";
import type { TranscriptChatMessage, TranscriptShellStateLike, Usage } from "./types.ts";

type Counts = NonNullable<TranscriptChatMessage["tokens"]>;

// An answer from before the prices were kept has only the turn's cost alongside the counts.
type Measured = Counts & { readonly cost?: Usage["cost"] };
const kinds = ["input", "output", "cacheRead", "cacheWrite"] as const;

const usageOf = (counts: Measured, cost = 0): Usage => ({
	input: counts.input ?? 0,
	output: counts.output ?? 0,
	cacheRead: counts.cacheRead ?? 0,
	cacheWrite: counts.cacheWrite ?? 0,
	cost: counts.cost ?? { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: cost },
});

/** pi-ai's characters per token (`utils/estimate.ts`). */
const CHARS_PER_TOKEN = 3.5;
const tokensOf = (chars: number) => Math.ceil(chars / CHARS_PER_TOKEN);

/** A turn's estimated tokens: what was said, thought and called, and what each call gave back. */
function estimate(message: TranscriptChatMessage): number {
	let said = message.content.length + (message.thinking?.length ?? 0);
	let results = 0;
	for (const call of message.toolCalls ?? []) {
		said += call.name.length + (call.input ?? call.args ?? "").length;
		results += tokensOf((call.output ?? call.result ?? "").length);
	}
	return tokensOf(said) + results;
}

/** The context's size, back from the newest message to a measured answer or to a compaction's summary. */
export function contextOf(messages: readonly TranscriptChatMessage[]): number {
	let after = 0;
	for (let i = messages.length - 1; i >= 0; i--) {
		const message = messages[i]!;
		if (message.kind === "compaction") return after + tokensOf(message.content.length);
		if (message.role === "system" || message.kind === "error" || message.kind === "retry") continue;
		// The model isn't sent an answer that failed or was stopped.
		if (message.error || message.stopped) continue;
		if (message.role === "assistant" && message.tokens) {
			const usage = usageOf(message.tokens);
			const measured = promptOf(usage) + usage.output;
			if (measured > 0) return measured + after;
		}
		if (!message.streaming) after += estimate(message);
	}
	return after;
}

export function conversationFigures(state: TranscriptShellStateLike, narrow?: boolean): FiguresSnapshot {
	const messages = state.loadingSession ? [] : state.messages ?? [];
	const model = state.models?.find((each) => each.id === state.activeModel);
	const total = { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 };
	const cost = { ...total, total: 0 };
	let newest: TranscriptChatMessage | undefined;
	let counted = false;
	let costUnpriced = false;
	for (const message of messages) {
		const counts: Measured | undefined = message.spent ?? message.tokens;
		const price = counts?.cost?.total ?? message.cost;
		if (typeof price === "number" && Number.isFinite(price)) cost.total += price;
		if (price && !kinds.some((kind) => counts?.cost?.[kind])) costUnpriced = true;
		if (!counts) continue;
		const tokens = message.tokens;
		if (tokens && (tokens.input ?? 0) + (tokens.cacheRead ?? 0) + (tokens.cacheWrite ?? 0) > 0) newest = message;
		counted = true;
		for (const kind of kinds) {
			total[kind] += counts[kind] ?? 0;
			cost[kind] += counts.cost?.[kind] ?? 0;
		}
	}
	const measured: Measured | undefined = newest?.tokens ?? state.sessionTokens;
	// A turn total cannot stand for its last request when earlier requests contributed to it.
	const turn = newest?.spent;
	const lastCostUnavailable = !measured?.cost && turn !== undefined &&
		kinds.some((kind) => (turn[kind] ?? 0) !== (measured?.[kind] ?? 0));
	return {
		context: state.contextUsage?.used ?? contextOf(messages),
		contextWindow: state.contextUsage?.window ?? (model?.contextWindow || null),
		last: measured && usageOf(measured, lastCostUnavailable ? 0 : newest?.cost),
		lastCostUnavailable,
		costUnpriced,
		spent: counted ? { ...total, cost } : state.sessionTokens && usageOf(state.sessionTokens, cost.total),
		narrow,
	};
}
