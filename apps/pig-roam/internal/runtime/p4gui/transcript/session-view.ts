// Port of apps/p4/plugins/transcript/session-view.tsx
// Full session screen wrapping transcript rows, live ShellState synchronization,
// subagent header/bar, read-mark tracking, error notice banner, attach drop zone, and interactive session composer.

import { createAttachDropZone } from "./attach-drop.ts";
import type { ComposerDrafts } from "./composer-drafts.ts";
import { createRunOwner, type RunOwner } from "./live.ts";
import { createMarkerSheet, type MarkerSheetHandle } from "./marker-sheet.ts";
import { createRowCache } from "./rows/row-view.ts";
import { createSessionComposer, type SessionComposerHandle } from "./session-composer.ts";
import {
	type AnyRow,
	type AttachmentItem,
	type DetailLevel,
	isAuthDeniedError,
	type MarkerSheetTarget,
	msg,
	type QueuedItem,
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

export function chatMessagesToRows(
	messages: readonly TranscriptChatMessage[],
	opts?: {
		readonly compactionState?: "queued" | "running" | "idle";
		readonly streaming?: boolean;
		readonly detail?: DetailLevel;
	},
): AnyRow[] {
	const rows: AnyRow[] = [];
	const detail = opts?.detail ?? 2;
	let steps: StepItem[] = [];
	let run = "";
	const flushSteps = () => {
		if (!steps.length) return;
		const running = steps.some((s) => s.kind === "thought" ? s.streaming :
			s.kind === "call" && (s.call.status === "running" || s.call.status === "pending"));
		const failed = steps.some((s) => s.kind === "call" && s.call.status === "error");
		rows.push({ kind: "activity", key: run, steps, state: running ? "running" : failed ? "error" : "done" });
		steps = [];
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
					timestamp: validTs,
				},
			});
			continue;
		}
		if (m.role === "assistant") {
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
					streaming: Boolean(m.streaming),
				});
			}
			if (!steps.length) run = `act-${m.id}`;
			if (m.thinking && detail <= 2) {
				steps.push({ kind: "thought", id: `${m.id}-thought`, text: m.thinking, streaming: m.streaming });
			}
			for (let idx = 0; idx < (m.toolCalls?.length ?? 0); idx++) {
				const tc = m.toolCalls![idx]!;
				const status = mapToolStatus(tc.status);
				const id = tc.id || `${m.id}-tc-${idx}`;
				const output = tc.output ?? tc.result;
				const call = {
					toolCall: id, name: tc.name, args: tc.input ?? tc.args, status,
					output: status === "error" ? undefined : output,
					error: status === "error" ? output : undefined,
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
			if (m.content || m.streaming || m.error || m.stopped) flushSteps();
			if (m.streaming) {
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
					final: true,
					alone: false,
				});
			}
			if (m.error || m.stopped) {
				rows.push({ kind: "marker", key: `end-${m.id}`, marks: m.error ? "error" : "stopped", detail: m.error });
			}
			continue;
		}
		rows.push({
			kind: "marker",
			key: `sys-${m.id}`,
			marks: "custom",
			label: m.content || msg.customMarker,
		});
	}

	flushSteps();
	if (opts?.compactionState === "running" || opts?.compactionState === "queued") {
		rows.push({
			kind: "marker",
			key: "live-compaction",
			marks: "compaction",
			active: true,
			detail: opts.compactionState === "queued" ? "Queued" : undefined,
		});
	}

	const last = messages[messages.length - 1];
	const alreadyStreaming = last?.role === "assistant" && Boolean(last.streaming);
	if (opts?.streaming && !alreadyStreaming) {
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
	let queuedItems: QueuedItem[] = opts.queued ? [...opts.queued] : [];
	let pendingQueueIds = new Set<string>();
	let pinnedToEnd = true;
	/** Where the list was last known to be scrolled to. */
	let lastTop = 0;
	let lastMarkedRead: number | undefined;
	let newestAnswer: number | undefined;
	let disposed = false;
	const rowCache = createRowCache();
	let emptyEl: HTMLElement | undefined;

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
	toEndBtn.className = "pg-tr-btn pg-tr-to-end";
	toEndBtn.dataset.transcriptToEnd = "";
	toEndBtn.textContent = msg.toEnd;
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
		lastTop = listEl.scrollTop;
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
	};
	listEl.addEventListener("scroll", () => {
		readScroll();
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

	const canSend = opts.canSend ?? initialState?.canSend !== false;
	const composer = canSend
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
			const result = handler ? await handler(item) : undefined;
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
							(item): AnyRow => ({
								kind: "queued",
								key: `q-${item.id}`,
								item,
								disabled: pendingQueueIds.has(item.id),
							}),
						),
					]
				: currentRows;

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
		const ctx: TranscriptContextValue = {
			session: activeSessionId,
			conversation: opts.subagentTitle ? opts.conversation : activeSessionId,
			detail,
			busy,
			toolCards: opts.toolCards,
			entryRenderers: opts.entryRenderers,
			onOpenSteps: opts.onOpenSteps,
			onOpenMarker: (target, triggerEl) => {
				void markerSheet.open(target, triggerEl);
			},
			onEditQueued: (item) => {
				void withdrawQueued(item, "edit");
			},
			onCancelQueued: (item) => {
				void withdrawQueued(item, "cancel");
			},
			onQuote: composer ? (q) => composer.setQuote(q) : undefined,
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
			toEndBtn.hidden = true;
			queuedItems = [];
			pendingQueueIds = new Set();
			markerSheet.close();
			showError(null);
			errorBanner.dataset.semantic = "warning";
			shellEl.dataset.transcriptSession = activeSessionId;
		}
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
		} else if (changed) {
			renderRows();
		}
	};

	renderRows();

	shellEl.append(errorBanner, subagentBar, listWrap);
	if (composer) shellEl.appendChild(composer.el);
	shellEl.appendChild(markerSheet.el);

	const dropZone = createAttachDropZone({
		content: shellEl,
		getAttach: () => (composer ? (files) => { void composer.attachFiles(files); } : undefined),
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
			unsub?.();
			markerSheet.dispose();
			rowCache.clear();
			composer?.dispose();
		},
	};
}
