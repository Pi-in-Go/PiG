// Shared types, formatters, and English message catalog for @pig-roam/gui-transcript.
// Pure TypeScript with zero external UI framework dependencies and strict #30 CSP compliance.

import type { ComposerPlace } from "./plugin-places.ts";

export type DetailLevel = 1 | 2 | 3 | 4;

export type WhenBusy = "steer" | "followUp";

export type CallStatus = "pending" | "running" | "done" | "error" | "interrupted" | "cancelled";

export type MarkerKind =
	| "compacted"
	| "compaction"
	| "handoff"
	| "reset"
	| "branch"
	| "retry"
	| "error"
	| "stopped"
	| "custom";

export type MarkerSheetKind = "compaction" | "handoff";

export interface MarkerSheetTarget {
	readonly kind: MarkerSheetKind;
	readonly entryId?: string | number;
	readonly title?: string;
	readonly text?: string;
}

export interface MarkerOptions {
	readonly label?: string;
	readonly detail?: string;
	readonly attempt?: number;
	readonly maxAttempts?: number;
	readonly semantic?: "info" | "warning" | "negative";
	readonly entryId?: string | number;
	readonly summary?: string;
	readonly onOpen?: (target: MarkerSheetTarget, triggerEl: HTMLElement) => void;
}

export type LabelKind =
	| "command"
	| "search"
	| "read"
	| "edit"
	| "script"
	| "agent"
	| "file"
	| "tool";

export type SummaryPlace = "first" | "later";

export interface CallLabel {
	readonly kind: LabelKind;
	readonly verb: string;
	/** Optional template parameters for verb placement (Wave 19C call-words). */
	readonly verbParams?: readonly string[];
	readonly object?: string;
	readonly extra?: string;
}

export interface NestedCall {
	readonly toolCall: string;
	readonly name: string;
	readonly args?: string | Record<string, unknown>;
	readonly output?: string;
	readonly error?: string;
	readonly status: CallStatus;
	readonly images?: readonly TranscriptImage[];
	/** How long it took, once it ran. */
	readonly durationMs?: number;
	/** What the tool said beside its result: an edit's `diff`. */
	readonly details?: Readonly<Record<string, unknown>>;
}

export interface TranscriptImage {
	readonly src: string;
	readonly alt?: string;
	readonly mime?: string;
}

export interface ToolCall {
	readonly toolCall: string;
	readonly name: string;
	readonly args?: string | Record<string, unknown>;
	readonly output?: string;
	readonly error?: string;
	readonly status: CallStatus;
	readonly calls?: readonly NestedCall[];
	readonly images?: readonly TranscriptImage[];
	readonly kind?: "call" | "result";
	/** How long it took, once it ran. */
	readonly durationMs?: number;
	/** What the tool said beside its result: an edit's `diff`. */
	readonly details?: Readonly<Record<string, unknown>>;
}

export interface CallRef {
	readonly toolCall: string;
	readonly name: string;
	readonly kind: "call" | "result";
	readonly args?: string | Record<string, unknown>;
	readonly output?: string;
	readonly error?: string;
	readonly status?: CallStatus;
	readonly calls?: readonly NestedCall[];
	readonly images?: readonly TranscriptImage[];
	/** How long it took, once it ran. */
	readonly durationMs?: number;
	/** What the tool said beside its result: an edit's `diff`. */
	readonly details?: Readonly<Record<string, unknown>>;
}

export type SummaryPlace = "first" | "later";

export interface ToolCardSpec {
	readonly tool: string;
	readonly describe?: (call: ToolCall | NestedCall) => {
		readonly label?: CallLabel;
		readonly description?: string;
	};
	readonly failure?: (call: ToolCall | NestedCall) => string | undefined;
	/** What `count` calls did, in a finished run's line: "Ran 3 commands", "read a file" after another tool's words. */
	readonly summary?: (count: number, place: SummaryPlace) => string;
	readonly renderInput?: (el: HTMLElement, call: ToolCall | NestedCall) => void | (() => void);
	readonly renderDetail?: (el: HTMLElement, call: ToolCall | NestedCall) => void | (() => void);
	readonly renderResult?: (el: HTMLElement, call: ToolCall | NestedCall, inline: boolean) => void | (() => void);
}

export interface UsageCost {
	readonly input: number;
	readonly output: number;
	readonly cacheRead: number;
	readonly cacheWrite: number;
	readonly total: number;
}

export interface Usage {
	readonly input: number;
	readonly output: number;
	readonly cacheRead: number;
	readonly cacheWrite: number;
	readonly cost: UsageCost;
}

export interface UsageLedger {
	readonly models: Readonly<Record<string, Usage>>;
	readonly tools: Readonly<Record<string, Usage>>;
}

export interface MentionTarget {
	readonly id: string;
	readonly label: string;
	readonly type: string;
	readonly subject: string;
	readonly warning?: string;
}

export interface PathMentionLookup {
	follow(path: string, changed: () => void): () => void;
	found(path: string): MentionTarget | undefined;
}

export interface AnswerMentionsContext {
	readonly where: string;
	readonly labels: ReadonlyMap<string, MentionTarget>;
	readonly paths?: PathMentionLookup;
	readonly onOpenMention?: (target: MentionTarget) => void;
}

export interface AttachmentItem {
	readonly id: string;
	readonly name: string;
	readonly size: number;
	readonly mime?: string;
	readonly path?: string;
	readonly status: "uploading" | "ready" | "failed";
	readonly error?: string;
	readonly progress?: number;
}

export interface UploadFailure {
	readonly id?: string;
	readonly name: string;
	readonly why: string;
}

export interface UploadNoticeState {
	readonly failed: readonly UploadFailure[];
	readonly leftOut: readonly string[];
}

export interface QuotePayload {
	readonly messageId?: string;
	readonly text: string;
}

export interface TranscriptEntry {
	readonly id: string;
	readonly role: "user" | "assistant" | "tool" | "system";
	readonly text: string;
	readonly thinking?: string;
	readonly senderName?: string;
	readonly timestamp?: number;
	readonly answeredAt?: number;
	readonly error?: string;
	readonly stopReason?: string;
	readonly usage?: Usage;
	readonly calls?: readonly CallRef[];
	readonly images?: readonly TranscriptImage[];
	readonly kind?: string;
	readonly meta?: Record<string, unknown>;
}

export interface QueuedItem {
	readonly id: string;
	readonly text: string;
	readonly mode: WhenBusy;
	/** The text with the quote and files it brings along, as it will be saved. */
	readonly prompt?: string;
	readonly quote?: QuotePayload;
	readonly files?: readonly AttachmentItem[];
}

/** A waiting message as the shell knows it. It is sent when the agent's run ends, so it is a follow-up. */
export interface ShellQueuedMessage {
	readonly id: string;
	readonly text: string;
	readonly prompt?: string;
	readonly quote?: QuotePayload;
	readonly attachments?: ReadonlyArray<{ readonly id?: string; readonly name?: string; readonly path?: string; readonly mime?: string; readonly size?: number }>;
}

export function queuedItem({ id, text, prompt, quote, attachments }: ShellQueuedMessage): QueuedItem {
	return {
		id, text, prompt, quote, mode: "followUp",
		files: (attachments ?? []).map((file): AttachmentItem => ({
			id: file.id ?? "", name: file.name ?? "", size: file.size ?? 0, mime: file.mime, path: file.path, status: "ready",
		})),
	};
}

export type AnyRow =
	| { readonly kind: "edge"; readonly key: string }
	| { readonly kind: "gap"; readonly key: string; readonly count: number; readonly onLoad?: () => void }
	| { readonly kind: "user"; readonly key: string; readonly entry: TranscriptEntry }
	| { readonly kind: "answer"; readonly key: string; readonly entry: TranscriptEntry; readonly final: boolean; readonly alone: boolean }
	| { readonly kind: "activity"; readonly key: string; readonly steps: readonly StepItem[]; readonly state: "running" | "done" | "error"; readonly startedAt?: number; readonly endedAt?: number; readonly answeredAt?: number }
	| { readonly kind: "working"; readonly key: string; readonly state: "running" | "thinking"; readonly after?: boolean }
	| { readonly kind: "call"; readonly key: string; readonly call: CallRef }
	| { readonly kind: "step"; readonly key: string; readonly call: CallRef }
	| { readonly kind: "thought"; readonly key: string; readonly entry: TranscriptEntry; readonly open: boolean; readonly streaming?: boolean; readonly answeredAt?: number }
	| { readonly kind: "results"; readonly key: string; readonly calls: readonly CallRef[]; readonly placed: "inline" | "after" }
	| { readonly kind: "nested"; readonly key: string; readonly call: CallRef; readonly toolCall: string }
	| { readonly kind: "live-nested"; readonly key: string; readonly parent: string; readonly nested: NestedCall }
	| { readonly kind: "entry"; readonly key: string; readonly entry: TranscriptEntry }
	| {
			readonly kind: "marker";
			readonly key: string;
			readonly marks: MarkerKind;
			readonly active?: boolean;
			readonly label?: string;
			readonly detail?: string;
			readonly attempt?: number;
			readonly maxAttempts?: number;
			readonly semantic?: "info" | "warning" | "negative";
			readonly entryId?: string | number;
			readonly summary?: string;
			readonly onOpen?: (target: MarkerSheetTarget, triggerEl: HTMLElement) => void;
	  }
	| { readonly kind: "failed"; readonly key: string; readonly entry: TranscriptEntry }
	| { readonly kind: "streaming"; readonly key: string; readonly text: string; readonly alone: boolean }
	/** `noted` is false where the next message waits the same way and says so for both. */
	| { readonly kind: "queued"; readonly key: string; readonly item: QueuedItem; readonly noted?: boolean; readonly onEdit?: (item: QueuedItem) => void; readonly onCancel?: (item: QueuedItem) => void; readonly disabled?: boolean }
	| { readonly kind: "compacting"; readonly key: string }
	| { readonly kind: "run-failed"; readonly key: string; readonly message?: string };

export type StepItem =
	| { readonly kind: "call"; readonly id: string; readonly call: ToolCall }
	| { readonly kind: "thought"; readonly id: string; readonly text: string; readonly streaming?: boolean }
	| { readonly kind: "note"; readonly id: string; readonly text: string };

export interface StepsSpot {
	readonly conversation: string;
	readonly run: string;
	readonly step?: string;
	readonly steps?: readonly StepItem[];
}

export interface ComposerPartButton {
	readonly part: string;
	readonly slot: "controls" | "footer";
	readonly label: string;
	readonly render: (el: HTMLElement, props: ComposerButtonProps) => void | (() => void);
}

export interface ComposerButtonProps {
	readonly where: string;
	readonly insert: (value: string) => void;
	readonly focus: () => void;
}

export interface AttachHandler {
	readonly attach: (files: File[]) => void | Promise<void>;
	readonly accepts?: (file: File) => boolean;
}

export interface TranscriptContextValue {
	readonly session: string;
	readonly conversation: string;
	readonly detail: DetailLevel;
	readonly busy: boolean;
	readonly mentions?: AnswerMentionsContext;
	readonly toolCards?: ReadonlyMap<string, ToolCardSpec>;
	readonly entryRenderers?: ReadonlyMap<string, (el: HTMLElement, entry: TranscriptEntry) => void>;
	readonly showingRun?: string;
	readonly onOpenSteps?: (spot: StepsSpot) => void;
	readonly onOpenMarker?: (target: MarkerSheetTarget, triggerEl: HTMLElement) => void;
	readonly onEditQueued?: (item: QueuedItem) => void;
	readonly onCancelQueued?: (item: QueuedItem) => void;
	readonly onShown?: (answeredAt: number) => void;
	readonly onQuote?: (quote: QuotePayload) => void;
	readonly onCopy?: (text: string) => void;
}

/** `tool` is a place in the message's `toolCalls`; `failed` is an attempt that was tried again. */
export type TranscriptChatPart =
	| { readonly kind: "text" | "thinking" | "failed"; readonly text: string }
	| { readonly kind: "tool"; readonly tool: number };

export interface TranscriptChatMessage {
	readonly id: string;
	readonly entryId?: string;
	readonly kind?: "user" | "assistant" | "shell" | "notice" | "compaction" | "error" | "retry";
	readonly role: "user" | "assistant" | "system";
	readonly content: string;
	/** The session whose agent wrote a user message; none: a person. */
	readonly sender?: { readonly session?: string; readonly person?: string; readonly name: string };
	readonly harness?: string;
	readonly timestamp?: string | number;
	readonly streaming?: boolean;
	readonly stopped?: boolean;
	readonly error?: string;
	readonly thinking?: string;
	readonly tokens?: {
		readonly input?: number;
		readonly output?: number;
		readonly cacheRead?: number;
		readonly cacheWrite?: number;
	};
	/** The turn's requests together; `tokens` is what its last one measured. */
	readonly spent?: TranscriptChatMessage["tokens"];
	readonly cost?: number;
	/** The answer's stretches in the order they happened; the fields above hold the same without it. */
	readonly parts?: readonly TranscriptChatPart[];
	readonly retry?: {
		readonly attempt: number;
		readonly nextAt?: string;
		readonly message?: string;
	};
	readonly toolCalls?: readonly {
		readonly id?: string;
		readonly name: string;
		readonly input?: string;
		readonly output?: string;
		readonly args?: string;
		readonly result?: string;
		readonly status?: string;
		readonly startedAt?: string;
		readonly endedAt?: string;
		readonly durationMs?: number;
		readonly details?: Readonly<Record<string, unknown>>;
	}[];
}

export interface TranscriptShellStateLike {
	readonly activeSessionId?: string | null;
	readonly activeDurableId?: string | null;
	readonly activeRunId?: string | null;
	readonly activeModel?: string;
	readonly thinkingLevel?: string;
	readonly thinkingLevels?: readonly string[];
	readonly models?: readonly {
		readonly id: string;
		readonly contextWindow?: number;
		readonly name?: string;
		readonly provider?: string;
		readonly providerName?: string;
		readonly thinking?: boolean;
		readonly reasoning?: boolean;
	}[];
	readonly cwd?: string;
	readonly streaming?: boolean;
	readonly canSend?: boolean;
	readonly isOwner?: boolean;
	readonly loadingSession?: boolean;
	readonly compactionState?: "queued" | "running" | "idle";
	readonly contextUsage?: { readonly used: number; readonly window: number };
	readonly sessionTokens?: {
		readonly input?: number;
		readonly output?: number;
		readonly cacheRead?: number;
		readonly cacheWrite?: number;
	};
	readonly messages?: readonly TranscriptChatMessage[];
	readonly queued?: readonly ShellQueuedMessage[];
	/** How many messages waited when their run was stopped; `takeQueued()` gives them back. */
	readonly returned?: number;
}

export interface TranscriptShellLike {
	getState(): TranscriptShellStateLike;
	subscribe?(fn: (state: TranscriptShellStateLike) => void): () => void;
	sendPrompt?(
		prompt: string,
		opts?: {
			rejectOnFailure?: boolean;
			cwd?: string;
			model?: string;
			thinkingLevel?: string;
			attachments?: Array<{ id?: string; name?: string; path?: string; mime?: string }>;
			quote?: QuotePayload;
		},
	): Promise<void>;
	lendPluginPlace?(el: HTMLElement, place: ComposerPlace): () => void;
	steerRun?(
		runId: string,
		text: string,
		mode?: "steer" | "queue" | "interrupt",
		opts?: {
			thinkingLevel?: string;
			attachments?: Array<{ id?: string; name?: string; path?: string; mime?: string; size?: number }>;
			quote?: QuotePayload;
		},
	): Promise<void>;
	/** Takes a waiting message off the queue; empty when it was already gone. */
	takeQueued?(id?: string): Promise<ShellQueuedMessage[]>;
	stopRun?(runId?: string): Promise<void>;
	setModel?(modelId: string): void;
	apiFetch?<T = any>(path: string, opts?: RequestInit): Promise<T>;
	selectFile?(relPath: string): Promise<void>;
	uploadAttachment?(
		file: File,
		opts?: { onProgress?: (pct: number) => void; signal?: AbortSignal },
	): Promise<{ id: string; name: string; path: string; mime: string; size: number; createdAt?: string }>;
}

export const ATTACH_MAX = 25 * 1024 * 1024;
export const CODEMODE_TOOL = "codemode";
export const DETAIL_LEVELS: readonly DetailLevel[] = [1, 2, 3, 4];

function sentence(why: string): string {
	const trimmed = why.trim();
	if (!trimmed) return "unknown error.";
	return /[.!?]$/.test(trimmed) ? trimmed : `${trimmed}.`;
}

export function formatTokens(count: number): string {
	const abs = Math.abs(count);
	if (abs >= 1_000_000) {
		const v = count / 1_000_000;
		return `${v >= 10 ? Math.round(v) : v.toFixed(1).replace(/\.0$/, "")}M`;
	}
	if (abs >= 1_000) {
		const v = count / 1_000;
		return `${v >= 10 ? Math.round(v) : v.toFixed(1).replace(/\.0$/, "")}K`;
	}
	return String(Math.round(count));
}

export function formatPercent(rate: number): string {
	return `${Math.round(rate * 100)}%`;
}

export function formatWholeDollars(amount: number): string {
	if (amount > 0 && amount < 1) return "<$1";
	if (amount >= 1000) {
		const v = amount / 1000;
		return `$${v.toFixed(1).replace(/\.0$/, "")}K`;
	}
	return `$${Math.round(amount)}`;
}

/** Footer short cost: cents precision below $100 (switches to whole dollars when rounding to cents hits $100.00). */
export function formatCostFigure(amount: number): string {
	const value = Number.isFinite(amount) && amount > 0 ? amount : 0;
	if (value === 0) return "$0.00";
	if (value < 0.01) return "<$0.01";
	if (value < 99.995) return `$${value.toFixed(2)}`;
	if (value < 1_000) {
		const rounded = Math.round(value);
		return `$${rounded.toLocaleString("en-US")}`;
	}
	const k = value / 1_000;
	return `$${k.toFixed(1).replace(/\.0$/, "")}K`;
}

const EXACT_DOLLARS = new Intl.NumberFormat("en-US", { style: "currency", currency: "USD", maximumSignificantDigits: 2 });

export function formatExactDollars(amount: number): string {
	if (amount === 0) return "$0.00";
	if (amount >= 1) return `$${amount.toFixed(2)}`;
	return EXACT_DOLLARS.format(amount);
}

/** Returns true if an error represents an HTTP 401/403 authentication or authorization refusal. */
export function isAuthDeniedError(err: unknown): boolean {
	if (typeof err === "object" && err !== null) {
		const status = (err as { status?: unknown }).status;
		if (status === 401 || status === 403) return true;
	}
	const text = err instanceof Error ? err.message : typeof err === "string" ? err : "";
	return /\b(401|403|unauthorized|forbidden)\b/i.test(text);
}

/** A run's time, in whole seconds passed. */
export function formatElapsed(ms: number): string {
	const s = Math.max(0, Math.floor(ms / 1000));
	return s < 60 ? `${s}s` : `${Math.floor(s / 60)}m ${String(s % 60).padStart(2, "0")}s`;
}

/** A step's time: milliseconds, then tenths of a second, then seconds. */
export function formatStepTime(ms: number): string {
	if (ms < 1000) return `${Math.round(ms)}ms`;
	return ms < 10_000 ? `${(Math.floor(ms / 100) / 10).toFixed(1)}s` : formatElapsed(ms);
}

export function formatClock(ts: number): string {
	const d = new Date(ts);
	if (Number.isNaN(d.getTime())) return "";
	return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
}

export function formatFileSize(bytes: number): string {
	if (bytes < 1024) return `${bytes} B`;
	if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1).replace(/\.0$/, "")} KB`;
	return `${(bytes / (1024 * 1024)).toFixed(1).replace(/\.0$/, "")} MB`;
}

export function detailLevelLabel(level: DetailLevel): string {
	switch (level) {
		case 1:
			return "Answers only";
		case 2:
			return "Standard";
		case 3:
			return "With thinking";
		case 4:
			return "Every step";
	}
}

function formatConjunction(items: readonly string[]): string {
	if (typeof Intl !== "undefined" && typeof Intl.ListFormat === "function") {
		return new Intl.ListFormat("en", { type: "conjunction" }).format(items);
	}
	if (items.length <= 1) return items[0] ?? "";
	if (items.length === 2) return `${items[0]} and ${items[1]}`;
	return `${items.slice(0, -1).join(", ")}, and ${items[items.length - 1]}`;
}

export const msg = {
	plugin: "Transcript",
	sessionView: "Conversation",
	denied: "You can't read this conversation.",
	missing: "This conversation isn't here.",
	loading: "Loading…",
	loadingConversation: "Loading the conversation",
	earlier: "Earlier messages",
	loadingEarlier: "Loading earlier messages…",
	start: "Start of conversation",
	gap: "Load more",
	toEnd: "Scroll to the end",
	copyAnswer: "Copy answer",
	copied: "Copied",
	copy: "Copy",
	thought: "Thought",
	thinking: "Thinking…",
	note: "Note",
	compacted: "Context compacted",
	handoff: "Context handed off",
	viewSummaryLabel: "Context compacted, view summary",
	viewNoteLabel: "Context handed off, view note",
	compactionSummary: "Compaction summary",
	handoffNote: "Handoff note",
	summaryTab: (entry: string | number) => `Summary #${entry}`,
	handoffTab: (entry: string | number) => `Handoff #${entry}`,
	messageUnavailable: "This message is unavailable.",
	reset: "New context",
	branch: "Branched conversation",
	retrying: "Retrying…",
	markerError: "Error",
	customMarker: "Event",
	compacting: "Compacting context…",
	stopped: "Stopped",
	answerFailed: "The answer failed",
	runFailed: "The run ended without an answer",
	working: "Working…",
	statusRunning: "Running",
	statusParked: "Waiting",
	statusError: "Failed",
	statusInterrupted: "Interrupted",
	statusCancelled: "Cancelled",
	arguments: "Arguments",
	ranScript: "Ran a script",
	runningScript: "Running a script",
	script: "Script",
	output: "Output",
	stepsTitle: "Steps",
	stepsEmpty: "Press a run of the agent's work in the transcript to see its steps.",
	input: "Input",
	error: "Error",
	noOutput: "No output.",
	runningNow: "Running…",
	detail: "Transcript detail",
	message: "Message",
	placeholder: "Message PiG…",
	placeholderTo: (name: string) => `Message ${name}…`,
	restoresSubagent: "Sending restores this subagent",
	send: "Send",
	steer: "Steer",
	queue: "Queue",
	stop: "Stop",
	close: "Close",
	more: "More",
	quote: "Quote",
	quotedShort: "Quote:",
	attach: "Attach files",
	dropFiles: "Drop files to attach",
	retry: "Retry",
	noFigure: "–",
	you: "You",
	anAgent: "Agent",
	queuedSteer: "Queued (steer)",
	queuedFollowUp: "Queued (follow-up)",
	editQueued: "Edit",
	cancelQueued: "Cancel",
	queuedGone: "That message was no longer queued.",
	showMore: "Show more",
	showLess: "Show less",
	showAllLines: (count: number) => `Show all ${count} lines`,
	showEnd: (keep: "start" | "end", count: number) => `Show the ${keep === "end" ? "last" : "first"} ${count} lines`,
	pickModel: "Pick a model",
	stepsCount: (count: number) => (count === 1 ? "1 step" : `${count} steps`),
	failures: (count: number) => (count === 1 ? "1 failed" : `${count} failed`),
	scriptCalls: (count: number, failed: number) =>
		`${count === 1 ? "1 call" : `${count} calls`}${failed === 0 ? "" : `, ${failed} failed`}`,
	images: (count: number) => (count === 1 ? "Image" : "Images"),
	uploading: (name: string) => `Uploading ${name}`,
	uploadFailedTip: (why: string) => `Upload failed: ${why}`,
	uploadInterrupted: "the upload stopped when you left the conversation",
	otherRunBusy: "Another conversation is still running. Send this once it finishes, or stop it there.",
	uploadGone: (name: string) => `${name} can't be retried here anymore.`,
	uploadsFailed: (items: readonly string[]) => formatConjunction(items),
	didntUpload: (failed: readonly UploadFailure[]) =>
		failed.length === 1
			? `${failed[0]?.name ?? "File"} didn't upload: ${sentence(failed[0]?.why ?? "")}`
			: `${failed.length} files didn't upload: ${formatConjunction(failed.map((f) => `${f.name} (${f.why})`))}.`,
	didntUploadOne: (name: string, why: string) => `${name} didn't upload: ${sentence(why)}`,
	settledApproved: "Approved",
	settledAnswered: "Answered",
	answerAllow: "Allow",
	answerYes: "Yes",
	answerNo: "No",
	requestReply: "Request reply",
	requestStatusDeclined: "Declined",
	requestStatusExpired: "Expired",
	requestStatusClosed: "Closed",
	used: (tool: string, count: number, place: SummaryPlace = "later") => {
		const word = place === "first" ? "Used" : "used";
		return count === 1 ? `${word} ${tool} once` : `${word} ${tool} ${count} times`;
	},
	joined: (parts: readonly string[]) => formatConjunction(parts),
	leftOut: (names: readonly string[], limit: string) =>
		`${names.length === 1 ? "1 file wasn't" : `${names.length} files weren't`} attached: ${names
			.map((name) => `${name} is larger than ${limit}`)
			.join(", and ")}.`,
	contextSize: (size: number | null) => `/${size === null ? "–" : formatTokens(size)}`,
	contextFigureName: (used: number, size: number | null) =>
		size === null
			? `Context: ${formatTokens(used)} tokens`
			: `Context: ${formatTokens(used)} of ${formatTokens(size)} tokens used`,
	contextName: "Context",
	contextShare: (share: number) => `${formatPercent(share)} used`,
	contextUsed: "Used",
	contextFree: "Free",
	contextOf: (size: number) => `of ${formatTokens(size)}`,
	cacheFigure: (rate: number | null) => `CH ${rate === null ? "–" : formatPercent(rate)}`,
	cacheFigureName: (rate: number | null) =>
		rate === null ? "Cache hit rate: no request yet" : `Cache hit rate: ${formatPercent(rate)}`,
	cacheName: "Cache hit rate",
	cacheTitle: "Cache hit rate, last request",
	cacheRead: "From the cache",
	cacheWritten: "Written to it",
	cacheMissed: "Not cached",
	cacheConversation: "This conversation",
	costFigureName: (amount: number) => `Cost of this conversation: ${formatExactDollars(amount)}`,
	costName: "Cost",
	costTitle: "Cost, this conversation",
	costInput: "Input",
	costOutput: "Output",
	costCacheRead: "Cache reads",
	costCacheWrite: "Cache writes",
	costLast: "Last answer",
	modelRefused: (name: string, reason: string) => `${name} wasn't chosen: ${reason}`,
};

export function shortArgument(call: CallRef | ToolCall | NestedCall): string | undefined {
	const raw = call.args;
	if (!raw) return undefined;
	if (typeof raw === "string") {
		const trimmed = raw.trim();
		if (!trimmed) return undefined;
		if (trimmed.startsWith("{")) {
			try {
				const parsed = JSON.parse(trimmed) as Record<string, unknown>;
				return firstShortValue(parsed);
			} catch {
				return truncate(trimmed.split(/\r?\n/)[0] ?? trimmed, 60);
			}
		}
		return truncate(trimmed.split(/\r?\n/)[0] ?? trimmed, 60);
	}
	return firstShortValue(raw);
}

function firstShortValue(obj: Record<string, unknown>): string | undefined {
	for (const key of ["command", "cmd", "path", "file", "pattern", "query", "url", "name", "id"]) {
		const v = obj[key];
		if (typeof v === "string" && v.trim()) return truncate(v.trim().split(/\r?\n/)[0] ?? v.trim(), 60);
	}
	for (const v of Object.values(obj)) {
		if (typeof v === "string" && v.trim()) return truncate(v.trim().split(/\r?\n/)[0] ?? v.trim(), 60);
	}
	return undefined;
}

export function truncate(text: string, max: number): string {
	return text.length <= max ? text : `${text.slice(0, Math.max(0, max - 1))}…`;
}

export function safeUrl(url: string): string | null {
	if (typeof url !== "string") return null;
	if (/[\u0000-\u001f\u007f]/.test(url)) return null;
	const trimmed = url.trim();
	if (!trimmed) return null;
	if (trimmed.startsWith("//") || trimmed.startsWith("/\\") || trimmed.startsWith("\\") || trimmed.includes("/\\")) {
		return null;
	}
	if (trimmed.startsWith("/") || trimmed.startsWith("./") || trimmed.startsWith("../") || trimmed.startsWith("#")) {
		return trimmed;
	}
	if (!/^https?:\/\//i.test(trimmed)) return null;
	try {
		const parsed = new URL(trimmed);
		if (parsed.protocol === "http:" || parsed.protocol === "https:") {
			return trimmed;
		}
		return null;
	} catch {
		return null;
	}
}

export function copyText(text: string, onCopy?: (t: string) => void): void {
	if (onCopy) {
		onCopy(text);
		return;
	}
	const nav = (globalThis as { navigator?: { clipboard?: { writeText?: (s: string) => Promise<void> } } }).navigator;
	if (nav?.clipboard?.writeText) {
		void nav.clipboard.writeText(text).catch(() => {});
	}
}

export function pctBucket(ratio: number): string {
	const clamped = Math.max(0, Math.min(1, Number.isFinite(ratio) ? ratio : 0));
	const step = Math.round(clamped * 20) * 5;
	return String(step);
}
