// Port of apps/p4/plugins/transcript/session-view.tsx
// Full session screen wrapping transcript rows, live ShellState synchronization,
// subagent header/bar, read-mark tracking, error notice banner, attach drop zone, and interactive session composer.

import { createAttachDropZone } from "./attach-drop.ts";
import type { ComposerDrafts } from "./composer-drafts.ts";
import { createRunOwner, type RunOwner } from "./live.ts";
import { createMarkerSheet, type MarkerSheetHandle } from "./marker-sheet.ts";
import { createRowCache } from "./rows/row-view.ts";
import { setIcon } from "./icon.ts";
import { createSessionComposer, type SessionComposerHandle } from "./session-composer.ts";
import {
	type AnyRow,
	type AttachmentItem,
	type DetailLevel,
	isAuthDeniedError,
	type MarkerSheetTarget,
	msg,
	type QueuedItem,
	queuedItem,
	type QuotePayload,
	type StepItem,
	type TranscriptChatMessage,
	type TranscriptContextValue,
	type TranscriptShellLike,
	type TranscriptShellStateLike,
	type WhenBusy,
} from "./types.ts";

const CONVERSATION_SEGMENT = "~c";

export function parseSessionRoute(segments: readonly string[]): { conversation?: string; inner: string[] } | undefined {
	if (segments.length === 0) return { conversation: undefined, inner: [] };
	const [first, key, ...inner] = segments;
	if (first !== CONVERSATION_SEGMENT || !key) return undefined;
	return { conversation: key, inner };
}

export function formatSessionRoute(conversation?: string): string[] {
	return conversation ? [CONVERSATION_SEGMENT, conversation] : [];
}

function mapToolStatus(raw?: string): "pending" | "running" | "done" | "error" {
	switch ((raw ?? "").toLowerCase()) {
		case "running":
			return "running";
		case "pending":
			return "pending";
		case "error":
		case "err":
		case "failed":
			return "error";
		default:
			return "done";
	}
}

/** A message as rows are made of it: a thought, then calls, then text. */
interface Stretch extends TranscriptChatMessage {
	/** The message this is a stretch of. */
	readonly of?: TranscriptChatMessage;
	/** The answer goes on after this stretch. */
	readonly more?: boolean;
	readonly thought?: "writing" | "written";
	/** An attempt that failed and was tried again, by its reason. */
	readonly failed?: string;
}

const STRETCH_ORDER = { thinking: 0, tool: 1, text: 2, failed: 3 } as const;

/** One answer's stretches in the order they happened. */
function stretches(m: TranscriptChatMessage): readonly Stretch[] {
	// A failed answer's content ends in its error, which has a field of its own.
	const own = m.kind === "error" && m.error ? { ...m, kind: undefined, content: "" } : m;
	if (m.role !== "assistant" || !m.parts?.length) return [own];
	const out: Array<{ -readonly [K in keyof Stretch]: Stretch[K] }> = [];
	const base = {
		id: m.id, entryId: m.entryId, role: m.role, harness: m.harness, timestamp: m.timestamp, of: m, more: true, content: "",
	} as const;
	const open = () => out[out.push({ ...base, id: out.length ? `${m.id}.${out.length}` : m.id }) - 1]!;
	let at = Infinity;
	for (const [i, part] of m.parts.entries()) {
		if (part.kind !== "tool" && part.kind !== "failed" && !part.text.trim()) continue;
		const order = STRETCH_ORDER[part.kind];
		const stretch = order > at || (order === at && part.kind === "tool") ? out.at(-1)! : open();
		at = order;
		if (part.kind === "tool") {
			const call = m.toolCalls?.[part.tool];
			if (call) stretch.toolCalls = [...(stretch.toolCalls ?? []), call];
		} else if (part.kind === "thinking") {
			stretch.thinking = part.text;
			stretch.thought = m.streaming && i === m.parts.length - 1 ? "writing" : "written";
		} else if (part.kind === "failed") stretch.failed = part.text;
		else stretch.content = part.text;
	}
	const last = !out.length || out.at(-1)!.failed !== undefined ? open() : out.at(-1)!;
	Object.assign(last, { more: false, streaming: m.streaming, stopped: m.stopped, error: m.error });
	return out;
}

export function chatMessagesToRows(
	chat: readonly TranscriptChatMessage[],
	opts?: {
		readonly compactionState?: "queued" | "running" | "idle";
		readonly streaming?: boolean;
		readonly detail?: DetailLevel;
	},
): AnyRow[] {
	const rows: AnyRow[] = [];
	const detail = opts?.detail ?? 2;
	const messages = chat.flatMap(stretches);
	let steps: StepItem[] = [];
	let run = "";
	let startedAt = Infinity;
	let endedAt = 0;
	const flushSteps = () => {
		if (!steps.length) return;
		const running = steps.some((s) => s.kind === "thought" ? s.streaming :
			s.kind === "call" && (s.call.status === "running" || s.call.status === "pending"));
		const failed = steps.some((s) => s.kind === "call" && s.call.status === "error");
		rows.push({
			kind: "activity", key: run, steps, state: running ? "running" : failed ? "error" : "done",
			...(startedAt < Infinity ? { startedAt } : {}), ...(endedAt > 0 ? { endedAt } : {}),
		});
		steps = [];
		startedAt = Infinity;
		endedAt = 0;
	};
	for (let i = 0; i < messages.length; i++) {
		const m = messages[i];
		// Durable timestamps are Unix milliseconds stringified by the shell; live timestamps are ISO.
		const ts = typeof m.timestamp === "number" ? m.timestamp :
			!m.timestamp ? NaN : /^\d+$/.test(m.timestamp) ? Number(m.timestamp) : Date.parse(m.timestamp);
		const validTs = Number.isFinite(ts) && ts > 0 ? ts : undefined;
		if (m.role !== "assistant" || m.kind === "retry" || m.kind === "error" || m.kind === "compaction") flushSteps();

		if (m.kind === "compaction") {
			rows.push({
				kind: "marker",
				key: `m-${m.id}`,
				marks: "compaction",
				active: Boolean(m.streaming),
				entryId: m.entryId,
				summary: m.content || undefined,
			});
			continue;
		}
		if (m.kind === "retry") {
			rows.push({
				kind: "marker",
				key: `m-${m.id}`,
				marks: "retry",
				active: true,
				attempt: m.retry?.attempt,
				detail: m.retry?.message || m.content || undefined,
			});
			continue;
		}
		if (m.kind === "error") {
			rows.push({
				kind: "marker",
				key: `m-${m.id}`,
				marks: "error",
				active: false,
				detail: m.content || undefined,
			});
			continue;
		}
		if (m.role === "user") {
			rows.push({
				kind: "user",
				key: `u-${m.id}`,
				entry: {
					id: m.id,
					role: "user",
					text: m.content,
					...(m.sender ? { senderName: m.sender.name } : {}),
					timestamp: validTs,
				},
			});
			continue;
		}
		if (m.role === "assistant") {
			const writing = Boolean(m.streaming && !m.stopped && !m.error);
			const thinking = m.thought ? m.thought === "writing" && writing : writing;
			if (m.thinking && detail >= 3) {
				flushSteps();
				rows.push({
					kind: "thought",
					key: `t-${m.id}`,
					entry: {
						id: `${m.id}-thought`, role: "assistant", text: "",
						thinking: m.thinking, timestamp: validTs,
					},
					open: detail === 4,
					streaming: thinking,
				});
			}
			if (!steps.length) run = `act-${m.id}`;
			if (m.thinking && detail <= 2) {
				steps.push({ kind: "thought", id: `${m.id}-thought`, text: m.thinking, streaming: thinking });
			}
			for (let idx = 0; idx < (m.toolCalls?.length ?? 0); idx++) {
				const tc = m.toolCalls![idx]!;
				const status = mapToolStatus(tc.status);
				const id = tc.id || `${m.id}-tc-${idx}`;
				const output = tc.output ?? tc.result;
				const began = Date.parse(tc.startedAt ?? "");
				const ended = Date.parse(tc.endedAt ?? "");
				if (began) startedAt = Math.min(startedAt, began);
				if (ended) endedAt = Math.max(endedAt, ended);
				const durationMs = tc.durationMs ?? (began && ended ? Math.max(0, ended - began) : undefined);
				const call = {
					toolCall: id, name: tc.name, args: tc.input ?? tc.args, status,
					output: status === "error" ? undefined : output,
					error: status === "error" ? output : undefined,
					...(durationMs === undefined ? {} : { durationMs }),
					...(tc.details === undefined ? {} : { details: tc.details }),
				};
				if (detail === 4) {
					rows.push({ kind: "step", key: `step-${m.id}-${idx}`, call: { ...call, kind: "call" } });
				} else {
					steps.push({ kind: "call", id, call });
				}
			}
			const next = messages[i + 1];
			const note = detail === 1 && m.content && !m.streaming && !m.error && !m.stopped &&
				next?.role === "assistant" && next.kind !== "error" && next.kind !== "retry";
			if (note) {
				steps.push({ kind: "note", id: `${m.id}-note`, text: m.content });
				continue;
			}
			if (m.content || m.failed !== undefined || m.error || m.stopped || (m.streaming && !m.of)) flushSteps();
			if (writing && m.content) {
				rows.push({
					kind: "streaming",
					key: `s-${m.id}`,
					text: m.content,
					alone: false,
				});
			} else if (m.content) {
				rows.push({
					kind: "answer",
					key: `a-${m.id}`,
					entry: {
						id: m.id,
						role: "assistant",
						text: m.content,
						timestamp: validTs,
						answeredAt: validTs,
					},
					final: !m.more,
					alone: false,
				});
			}
			if (m.failed !== undefined || m.error) {
				rows.push({
					kind: "failed",
					key: `fail-${m.id}`,
					entry: { id: m.id, role: "assistant", text: "", error: m.failed ?? m.error, timestamp: validTs },
				});
			}
			if (m.stopped && !m.error) rows.push({ kind: "marker", key: `end-${m.id}`, marks: "stopped" });
			continue;
		}
		rows.push({
			kind: "marker",
			key: `sys-${m.id}`,
			marks: "custom",
			label: m.content || msg.customMarker,
		});
	}

	const last = chat[chat.length - 1];
	const going = steps.length > 0;
	flushSteps();
	// Between two steps of a run its line still tells that the run goes on.
	const line = rows.at(-1);
	if (going && line?.kind === "activity" && opts?.streaming && last?.streaming && !last.stopped && !last.error) {
		rows[rows.length - 1] = { ...line, state: "running" };
	}
	if (last?.role === "assistant" && last.error && !opts?.streaming) {
		rows.push({ kind: "run-failed", key: `run-${last.id}`, message: last.error });
	}
	if (opts?.compactionState === "running" || opts?.compactionState === "queued") {
		rows.push({
			kind: "marker",
			key: "live-compaction",
			marks: "compaction",
			active: true,
			detail: opts.compactionState === "queued" ? "Queued" : undefined,
		});
	}

	// Sending mounts an empty assistant message before any text, thought or tool is available.
	const represented = last?.role === "assistant" && (last.stopped || last.error ||
		(last.streaming && (last.content || last.thinking || last.toolCalls?.length || last.parts?.length || last.kind === "error" || last.kind === "retry")));
	if (opts?.streaming && !represented) {
		rows.push({ kind: "working", key: "live-working", state: "running" });
	}
	return rows;
}

export interface SessionViewOptions {
	readonly session: string;
	readonly conversation: string;
	readonly subagentTitle?: string;
	readonly subagentLocation?: string;
	readonly canSend?: boolean;
	readonly detail?: DetailLevel;
	readonly busy?: boolean;
	readonly narrow?: boolean;
	readonly rows?: readonly AnyRow[];
	readonly queued?: readonly QueuedItem[];
	readonly modelLabel?: string;
	readonly emptyText?: string;
	readonly error?: string;
	readonly shell?: TranscriptShellLike;
	readonly drafts?: ComposerDrafts;
	readonly ownsRun?: RunOwner;
	readonly onShown?: (answeredAt: number) => void;
	readonly onOpenSteps?: TranscriptContextValue["onOpenSteps"];
	readonly loadMarkerText?: (target: MarkerSheetTarget) => Promise<string | undefined>;
	readonly onEditQueued?: (item: QueuedItem) => void | "gone" | Promise<void | "gone">;
	readonly onCancelQueued?: (item: QueuedItem) => void | "gone" | Promise<void | "gone">;
	readonly onSend?: (payload: {
		text: string;
		mode: WhenBusy;
		attachments: readonly AttachmentItem[];
		quote?: QuotePayload;
	}) => void | Promise<void>;
	readonly onStop?: () => void | Promise<void>;
	readonly onUpload?: (file: File, signal?: AbortSignal) => Promise<AttachmentItem>;
	readonly onPickModel?: () => void;
	readonly onBackToMain?: () => void;
	readonly toolCards?: TranscriptContextValue["toolCards"];
	readonly entryRenderers?: TranscriptContextValue["entryRenderers"];
}

export interface SessionViewHandle {
	readonly el: HTMLElement;
	readonly listEl: HTMLElement;
	readonly composer: SessionComposerHandle | null;
	readonly markerSheet: MarkerSheetHandle;
	readonly setRows: (rows: readonly AnyRow[]) => void;
	readonly setQueued: (items: readonly QueuedItem[]) => void;
	readonly getQueued: () => readonly QueuedItem[];
	readonly setBusy: (busy: boolean) => void;
	readonly setError: (error: string | null) => void;
	readonly setDetail: (detail: DetailLevel) => void;
	/** Marks the line of the run whose steps are open beside the chat (`run`: one of its steps). */
	readonly setShowingRun: (run: string | undefined) => void;
	readonly scrollToEnd: () => void;
	/** Puts the list back where it was; a list taken out of the page and back loses its scroll position. */
	readonly restoreScroll: () => void;
	readonly openMarker: (target: MarkerSheetTarget, triggerEl?: HTMLElement | null) => Promise<void>;
	readonly getLastMarkedRead: () => number | undefined;
	readonly getActiveSessionId: () => string;
	readonly getActiveRunId: () => string | null;
	readonly dispose: () => void;
}

export function createSessionView(opts: SessionViewOptions): SessionViewHandle {
	const initialState = opts.shell?.getState();
	const sessionId = (state?: TranscriptShellStateLike) => state?.activeSessionId ?? state?.activeDurableId ??
		(state?.activeSessionId === null || state?.activeDurableId === null ? "default" : opts.session);
	let activeSessionId = sessionId(initialState);
	let activeRunId: string | null = initialState?.activeRunId ?? null;
	const ownsRun = opts.ownsRun ?? createRunOwner();
	const runHere = ownsRun(initialState);
	let busy = opts.busy ?? runHere;
	let detail: DetailLevel = opts.detail ?? 2;
	let useLiveMessages = opts.rows === undefined && opts.shell !== undefined;
	let messages = initialState?.loadingSession ? undefined : initialState?.messages;
	let compactionState = initialState?.compactionState;
	const liveRows = () => messages ? chatMessagesToRows(messages, { compactionState, streaming: busy, detail }) : [];
	let currentRows: readonly AnyRow[] = opts.rows ?? liveRows();
	let queuedItems: QueuedItem[] = opts.queued ? [...opts.queued] : (initialState?.queued ?? []).map(queuedItem);
	let shellQueue = initialState?.queued;
	let pendingQueueIds = new Set<string>();
	let pinnedToEnd = true;
	/** Where the list was last known to be scrolled to. */
	let lastTop = 0;
	/** The size the list was last seen at, and the row a reader who scrolled up has at its top: a new width keeps it there. */
	let seenWidth = 0;
	let seenHeight = 0;
	let held: { readonly row: Element; readonly above: number } | undefined;
	/** Where the page itself last moved the list to its end. */
	let pinnedAt: number | undefined;
	let lastMarkedRead: number | undefined;
	let newestAnswer: number | undefined;
	let disposed = false;
	const rowCache = createRowCache();
	let emptyEl: HTMLElement | undefined;
	let showingRun: string | undefined;

	const shellEl = document.createElement("div");
	shellEl.className = "pg-tr-session";
	shellEl.dataset.transcriptSession = activeSessionId;
	shellEl.dataset.streaming = busy ? "true" : "false";
	if (activeRunId) shellEl.dataset.activeRunId = activeRunId;

	// Error banner (e.g. read-mark write refusal)
	const errorBanner = document.createElement("div");
	errorBanner.className = "pg-tr-notice";
	errorBanner.dataset.notice = "warning";
	errorBanner.dataset.semantic = "warning";
	errorBanner.setAttribute("role", "alert");
	errorBanner.hidden = !opts.error;
	errorBanner.textContent = opts.error ?? "";

	// Optional subagent breadcrumb header
	const subagentBar = document.createElement("div");
	subagentBar.className = "pg-tr-subagent-bar";
	subagentBar.hidden = !opts.subagentTitle;
	if (opts.subagentTitle) {
		subagentBar.dataset.transcriptSubagent = opts.conversation;
		const left = document.createElement("strong");
		left.textContent = opts.subagentTitle;
		subagentBar.appendChild(left);
		if (opts.subagentLocation) {
			const loc = document.createElement("span");
			loc.textContent = opts.subagentLocation;
			subagentBar.appendChild(loc);
		}
		if (opts.onBackToMain) {
			const back = document.createElement("button");
			back.type = "button";
			back.className = "pg-tr-btn";
			back.textContent = "Back to main";
			back.addEventListener("click", () => opts.onBackToMain?.());
			subagentBar.appendChild(back);
		}
	}

	// Plain-DOM scroll-anchored list container with top/bottom fade overlays (zero virtual-list fixed-height glitches)
	const listWrap = document.createElement("div");
	listWrap.className = "pg-tr-list-wrap";

	const fadeTop = document.createElement("div");
	fadeTop.className = "pg-tr-fade-top";
	fadeTop.setAttribute("aria-hidden", "true");

	const listEl = document.createElement("div");
	listEl.className = "pg-tr-list";
	listEl.dataset.transcriptList = "";
	listEl.setAttribute("role", "log");
	listEl.setAttribute("aria-live", "polite");

	const fadeBottom = document.createElement("div");
	fadeBottom.className = "pg-tr-fade-bottom pg-tr-share-fade";
	fadeBottom.setAttribute("aria-hidden", "true");

	const toEndBtn = document.createElement("button");
	toEndBtn.type = "button";
	toEndBtn.className = "pg-tr-btn pg-tr-icon-btn pg-tr-to-end";
	toEndBtn.dataset.transcriptToEnd = "";
	setIcon(toEndBtn, "end", msg.toEnd);
	toEndBtn.hidden = true;

	const isNearBottom = (): boolean => {
		const sh = typeof listEl.scrollHeight === "number" ? listEl.scrollHeight : 0;
		const ch = typeof listEl.clientHeight === "number" ? listEl.clientHeight : 0;
		const st = typeof listEl.scrollTop === "number" ? listEl.scrollTop : 0;
		if (sh <= ch) return true;
		return sh - st - ch <= 48;
	};

	const markShown = () => {
		if (opts.subagentTitle || !pinnedToEnd || newestAnswer === undefined) return;
		if (lastMarkedRead === undefined || newestAnswer > lastMarkedRead) {
			lastMarkedRead = newestAnswer;
			opts.onShown?.(newestAnswer);
		}
	};

	const pinToEnd = () => {
		if (typeof listEl.scrollHeight !== "number") return;
		listEl.scrollTop = listEl.scrollHeight;
		lastTop = pinnedAt = listEl.scrollTop;
	};

	const scrollToEnd = () => {
		pinnedToEnd = true;
		toEndBtn.hidden = true;
		markShown();
		pinToEnd();
	};

	const readScroll = () => {
		pinnedToEnd = isNearBottom();
		toEndBtn.hidden = pinnedToEnd;
		lastTop = listEl.scrollTop;
		held = pinnedToEnd ? undefined : rowAtTop();
	};

	/** The first row that reaches below the list's top, and the share of it that stands above. */
	const rowAtTop = (): typeof held => {
		if (typeof listEl.getBoundingClientRect !== "function") return undefined;
		const { top } = listEl.getBoundingClientRect();
		const rows = listEl.children;
		let low = 0;
		let high = rows.length - 1;
		while (low < high) {
			const middle = (low + high) >> 1;
			if (rows[middle].getBoundingClientRect().bottom > top) high = middle;
			else low = middle + 1;
		}
		const row = rows[low];
		if (!row) return undefined;
		const box = row.getBoundingClientRect();
		return { row, above: box.height ? (top - box.top) / box.height : 0 };
	};

	// A new size wraps the rows anew: the end stays in view for who follows it, and the row being read for who does not.
	const fitted = () => {
		const { clientWidth, clientHeight } = listEl;
		if (!clientHeight || (clientWidth === seenWidth && clientHeight === seenHeight)) return false;
		const wrapped = clientWidth !== seenWidth;
		seenWidth = clientWidth;
		seenHeight = clientHeight;
		if (pinnedToEnd) pinToEnd();
		else if (wrapped && held?.row.parentNode === listEl) {
			const box = held.row.getBoundingClientRect();
			listEl.scrollTop += box.top + held.above * box.height - listEl.getBoundingClientRect().top;
			lastTop = listEl.scrollTop;
		}
		return true;
	};
	const sizes = typeof ResizeObserver === "function" ? new ResizeObserver(() => { fitted(); }) : undefined;
	sizes?.observe(listEl);

	listEl.addEventListener("scroll", () => {
		// A browser that moves the list for its new size says so as a scroll, which is not the reader's.
		if (sizes && fitted()) return;
		// The event of the page's own move can come after the room changed again. Only a move up is the reader's.
		if (pinnedToEnd && pinnedAt !== undefined && listEl.scrollTop >= pinnedAt - 1) {
			if (!isNearBottom()) pinToEnd();
		} else readScroll();
		markShown();
	});
	toEndBtn.addEventListener("click", scrollToEnd);

	listWrap.append(listEl, fadeTop, fadeBottom, toEndBtn);

	const showError = (err: string | null) => {
		if (!err) {
			errorBanner.hidden = true;
			errorBanner.textContent = "";
			return;
		}
		errorBanner.textContent = err;
		errorBanner.hidden = false;
	};

	const failAuthClosed = () => {
		queuedItems = [];
		pendingQueueIds.clear();
		composer?.deny();
		errorBanner.dataset.semantic = "negative";
		showError(msg.denied);
		renderRows();
	};

	const markerSheet = createMarkerSheet({
		loadText: opts.loadMarkerText,
		onAuthDenied: failAuthClosed,
	});

	// Whether the reader may send is the chat's: it can change with the next one, or while this one is open.
	let canSend = opts.canSend ?? initialState?.canSend !== false;
	const composer = opts.canSend !== false
		? createSessionComposer({
				where: activeSessionId,
				streaming: busy,
				narrow: opts.narrow,
				modelLabel: opts.modelLabel ?? (initialState?.activeModel || msg.pickModel),
				shell: opts.shell,
				drafts: opts.drafts,
				ownsRun,
				onSend: opts.onSend,
				onStop: opts.onStop,
				onUpload: opts.onUpload,
				onPickModel: opts.onPickModel,
				onAuthDenied: failAuthClosed,
			})
		: null;

	const withdrawQueued = async (item: QueuedItem, kind: "edit" | "cancel") => {
		if (disposed || pendingQueueIds.has(item.id)) return;
		const pending = pendingQueueIds;
		pending.add(item.id);
		renderRows();
		try {
			const handler = kind === "edit" ? opts.onEditQueued : opts.onCancelQueued;
			let result: void | "gone";
			if (handler) result = await handler(item);
			else if (opts.shell?.takeQueued) {
				const session = activeSessionId;
				const taken = await opts.shell.takeQueued(item.id);
				// It is this page's now, also when the reader has gone to another conversation.
				if (taken.length) composer?.giveBack(session, taken.map(queuedItem));
				if (disposed || pending !== pendingQueueIds) return;
				queuedItems = queuedItems.filter((q) => q.id !== item.id);
				if (!taken.length) composer?.setNotice(msg.queuedGone, "warning");
				return;
			}
			if (disposed || pending !== pendingQueueIds) return;
			if (result === "gone") {
				queuedItems = queuedItems.filter((q) => q.id !== item.id);
				composer?.setNotice(msg.queuedGone, "warning");
				return;
			}
			queuedItems = queuedItems.filter((q) => q.id !== item.id);
			// Restore text into composer so Edit/Cancel never loses written content.
			composer?.restoreDraft(item.text);
		} catch (err) {
			if (disposed || pending !== pendingQueueIds) return;
			if (isAuthDeniedError(err)) {
				failAuthClosed();
				return;
			}
			const why = err instanceof Error ? err.message : String(err);
			composer?.setNotice(why, "warning");
		} finally {
			if (pending === pendingQueueIds) {
				pending.delete(item.id);
				renderRows();
			}
		}
	};

	const renderRows = () => {
		if (disposed) return;
		// The reader may have scrolled up since the last frame, before its "scroll" event was sent.
		if (pinnedToEnd && listEl.scrollTop < lastTop - 1) readScroll();
		const allRows: readonly AnyRow[] =
			queuedItems.length > 0
				? [
						...currentRows,
						...queuedItems.map(
							(item, i): AnyRow => ({
								kind: "queued",
								key: `q-${item.id}`,
								item,
								noted: queuedItems[i + 1]?.mode !== item.mode,
								disabled: !canSend || pendingQueueIds.has(item.id),
							}),
						),
					]
				: [...currentRows];

		newestAnswer = undefined;
		if (allRows.length === 0) {
			rowCache.clear();
			if (emptyEl) return;
			const empty = document.createElement("div");
			empty.className = "pg-tr-empty";
			empty.dataset.transcriptEmpty = "";
			empty.dataset.transcriptEdge = "";
			empty.textContent = opts.emptyText ?? msg.start;
			listEl.replaceChildren(empty);
			emptyEl = empty;
			return;
		}
		emptyEl?.remove();
		emptyEl = undefined;
		// The agent's whole history is here, so what stands above it is its start.
		allRows.unshift({ kind: "edge", key: "edge" });
		const ctx: TranscriptContextValue = {
			session: activeSessionId,
			conversation: opts.subagentTitle ? opts.conversation : activeSessionId,
			detail,
			busy,
			toolCards: opts.toolCards,
			entryRenderers: opts.entryRenderers,
			onOpenSteps: opts.onOpenSteps,
			showingRun,
			onOpenMarker: (target, triggerEl) => {
				void markerSheet.open(target, triggerEl);
			},
			onEditQueued: (item) => {
				void withdrawQueued(item, "edit");
			},
			onCancelQueued: (item) => {
				void withdrawQueued(item, "cancel");
			},
			onQuote: composer && canSend ? (q) => {
				composer.setQuote(q);
				composer.focus();
			} : undefined,
		};
		for (const row of allRows) {
			const ts = row.kind === "answer" ? row.entry.answeredAt : row.kind === "thought" ? row.answeredAt : undefined;
			if (ts !== undefined && (newestAnswer === undefined || ts > newestAnswer)) newestAnswer = ts;
		}
		rowCache.sync(listEl, allRows, ctx);
		markShown();
		if (pinnedToEnd) pinToEnd();
	};

	const syncFromState = (state: TranscriptShellStateLike) => {
		if (disposed) return;
		const nextSession = sessionId(state);
		const changed = nextSession !== activeSessionId;
		const nextMessages = state.loadingSession ? undefined : state.messages;
		const nextBusy = ownsRun(state);
		const nextCompaction = state.streaming && !nextBusy ? undefined : state.compactionState;
		const refresh = changed || messages !== nextMessages || compactionState !== nextCompaction || busy !== nextBusy;
		if (changed) {
			rowCache.clear();
			activeSessionId = nextSession;
			lastMarkedRead = newestAnswer = undefined;
			pinnedToEnd = true;
			lastTop = 0;
			pinnedAt = undefined;
			toEndBtn.hidden = true;
			queuedItems = [];
			shellQueue = undefined;
			pendingQueueIds = new Set();
			markerSheet.close();
			showError(null);
			errorBanner.dataset.semantic = "warning";
			shellEl.dataset.transcriptSession = activeSessionId;
		}
		const mayNow = opts.canSend ?? state.canSend !== false;
		const mayChanged = mayNow !== canSend;
		canSend = mayNow;
		if (composer) composer.el.hidden = !canSend;
		const queueMoved = state.queued !== undefined && state.queued !== shellQueue;
		if (queueMoved) queuedItems = (shellQueue = state.queued!).map(queuedItem);
		activeRunId = state.streaming && !nextBusy ? null : state.activeRunId ?? null;
		if (activeRunId) shellEl.dataset.activeRunId = activeRunId;
		else delete shellEl.dataset.activeRunId;
		busy = nextBusy;
		shellEl.dataset.streaming = busy ? "true" : "false";
		if (composer) {
			composer.setStreaming(busy);
			composer.setActiveRunId(activeRunId);
		}
		if (useLiveMessages && refresh) {
			messages = nextMessages;
			compactionState = nextCompaction;
			currentRows = liveRows();
			renderRows();
		} else if (changed || queueMoved || mayChanged) {
			renderRows();
		}
	};

	renderRows();

	shellEl.append(errorBanner, subagentBar, listWrap);
	if (composer) {
		composer.el.hidden = !canSend;
		shellEl.appendChild(composer.el);
	}
	shellEl.appendChild(markerSheet.el);

	const dropZone = createAttachDropZone({
		content: shellEl,
		getAttach: () => (composer && canSend ? (files) => { void composer.attachFiles(files); } : undefined),
	});

	const unsub = opts.shell?.subscribe ? opts.shell.subscribe(syncFromState) : undefined;

	return {
		el: dropZone.el,
		listEl,
		composer,
		markerSheet,
		setRows(next) {
			useLiveMessages = false;
			currentRows = next;
			renderRows();
		},
		setQueued(items) {
			queuedItems = [...items];
			renderRows();
		},
		getQueued: () => queuedItems,
		setBusy(next) {
			busy = next;
			shellEl.dataset.streaming = busy ? "true" : "false";
			composer?.setStreaming(busy);
		},
		setError: showError,
		setDetail(next) {
			if (detail === next) return;
			detail = next;
			if (useLiveMessages) currentRows = liveRows();
			renderRows();
		},
		setShowingRun(next) {
			showingRun = next;
			rowCache.setShowingRun(next);
		},
		scrollToEnd,
		restoreScroll() {
			if (pinnedToEnd) pinToEnd();
			else listEl.scrollTop = lastTop;
		},
		openMarker: (target, triggerEl) => markerSheet.open(target, triggerEl),
		getLastMarkedRead: () => lastMarkedRead,
		getActiveSessionId: () => activeSessionId,
		getActiveRunId: () => activeRunId,
		dispose() {
			if (disposed) return;
			disposed = true;
			sizes?.disconnect();
			unsub?.();
			markerSheet.dispose();
			rowCache.clear();
			composer?.dispose();
		},
	};
}
