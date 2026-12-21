// Port of apps/p4/plugins/transcript/session-composer.tsx
// Full interactive session composer with attachments, upload cleanup, upload notices, quote preview,
// send mode menu (Steer / Queue), Stop button, live ShellState sync, extension buttons, model picker, and figures bar.

import { createComposerButtons } from "./composer-buttons.ts";
import { createConversationFigures, type FiguresSnapshot } from "./figures.ts";
import { createSendMenu } from "./send-menu.ts";
import {
	ATTACH_MAX,
	type AttachmentItem,
	type ComposerPartButton,
	formatFileSize,
	isAuthDeniedError,
	msg,
	type QuotePayload,
	type TranscriptShellLike,
	type TranscriptShellStateLike,
	type UploadFailure,
	type WhenBusy,
} from "./types.ts";
import { createUploadNotices } from "./upload-notices.ts";

export interface SessionComposerOptions {
	readonly where?: string;
	readonly placeholder?: string;
	readonly streaming?: boolean;
	readonly modelLabel?: string;
	readonly archivedSubagent?: boolean;
	readonly narrow?: boolean;
	readonly locationLabel?: string;
	readonly figures?: FiguresSnapshot;
	readonly partButtons?: readonly ComposerPartButton[];
	readonly shell?: TranscriptShellLike;
	readonly onSend?: (payload: {
		text: string;
		mode: WhenBusy;
		attachments: readonly AttachmentItem[];
		quote?: QuotePayload;
	}) => void | Promise<void>;
	readonly onStop?: () => void | Promise<void>;
	readonly onUpload?: (file: File) => Promise<AttachmentItem>;
	readonly onPickModel?: () => void;
	readonly onAuthDenied?: (err: unknown) => void;
}

export interface SessionComposerHandle {
	readonly el: HTMLElement;
	readonly textarea: HTMLTextAreaElement;
	readonly attachFiles: (files: File[]) => Promise<void>;
	readonly setQuote: (quote: QuotePayload | undefined) => void;
	readonly setStreaming: (streaming: boolean) => void;
	readonly setActiveRunId: (runId: string | null) => void;
	readonly setModelLabel: (label: string) => void;
	readonly setModelRefused: (name: string, reason: string | null) => void;
	readonly setNotice: (message: string | null, semantic?: "info" | "warning" | "negative") => void;
	readonly setDisabled: (disabled: boolean) => void;
	readonly restoreDraft: (text: string) => void;
	readonly updateFigures: (snap: FiguresSnapshot) => void;
	readonly focus: () => void;
	readonly getValue: () => string;
	readonly getActiveRunId: () => string | null;
	readonly getAttachments: () => readonly AttachmentItem[];
	readonly dispose: () => void;
}

function figuresFromState(state: TranscriptShellStateLike, narrow?: boolean): FiguresSnapshot | undefined {
	if (!state.contextUsage && !state.sessionTokens) return undefined;
	const used = state.contextUsage?.used ?? 0;
	const windowSize = state.contextUsage?.window ?? null;
	const tok = state.sessionTokens;
	let totalCost = 0;
	if (state.messages) {
		for (const m of state.messages) {
			if (typeof m.cost === "number" && Number.isFinite(m.cost)) totalCost += m.cost;
		}
	}
	const usage = tok
		? {
				input: tok.input ?? 0,
				output: tok.output ?? 0,
				cacheRead: tok.cacheRead ?? 0,
				cacheWrite: tok.cacheWrite ?? 0,
				cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: totalCost },
			}
		: undefined;
	return {
		context: used,
		contextWindow: windowSize,
		last: usage,
		spent: usage,
		narrow,
	};
}

export function createSessionComposer(opts: SessionComposerOptions): SessionComposerHandle {
	const root = document.createElement("div");
	root.className = "pg-tr-composer";
	root.dataset.sessionComposer = "";

	const initialState = opts.shell?.getState();
	let activeSessionId: string | null =
		initialState?.activeSessionId ?? initialState?.activeDurableId ?? opts.where ?? null;
	let activeRunId: string | null = initialState?.activeRunId ?? null;
	let activeModel = initialState?.activeModel || "";
	let activeCwd = initialState?.cwd;
	let streaming = opts.streaming ?? Boolean(initialState?.streaming);
	let quote: QuotePayload | undefined;
	let attachments: AttachmentItem[] = [];
	let failedUploads: Array<{ file: File; failure: UploadFailure }> = [];
	let leftOutNames: string[] = [];
	let removedIds = new Set<string>();
	let uploadEpoch = 0;
	let disabled = false;
	let disposed = false;

	// Status notices (archived subagent restore / model refusal)
	const statusNotices = document.createElement("div");
	if (opts.archivedSubagent) {
		const n = document.createElement("div");
		n.className = "pg-tr-notice";
		n.dataset.notice = "info";
		n.textContent = msg.restoresSubagent;
		statusNotices.appendChild(n);
	}

	const modelRefusal = document.createElement("div");
	modelRefusal.className = "pg-tr-notice";
	modelRefusal.dataset.semantic = "warning";
	modelRefusal.setAttribute("role", "alert");
	modelRefusal.hidden = true;

	const textarea = document.createElement("textarea");
	textarea.className = "pg-tr-textarea";
	textarea.setAttribute("aria-label", msg.message);
	textarea.setAttribute("placeholder", opts.placeholder ?? msg.placeholder);

	const focusComposer = () => textarea.focus();

	const uploadNotices = createUploadNotices({
		onRetry: () => {
			const retryFiles = failedUploads.map((f) => f.file);
			failedUploads = [];
			syncUploadNotices();
			if (retryFiles.length > 0) void attachFiles(retryFiles);
		},
		onDismissFailed: () => {
			failedUploads = [];
			syncUploadNotices();
		},
		onDismissLeftOut: () => {
			leftOutNames = [];
			syncUploadNotices();
		},
		onFocusComposer: focusComposer,
	});

	const syncUploadNotices = () => {
		uploadNotices.update({
			failed: failedUploads.map((f) => f.failure),
			leftOut: leftOutNames,
		});
	};

	const quoteWrap = document.createElement("div");
	quoteWrap.className = "pg-tr-quote-preview";
	quoteWrap.dataset.composerQuote = "";
	quoteWrap.hidden = true;
	const quoteTextEl = document.createElement("span");
	const quoteClearBtn = document.createElement("button");
	quoteClearBtn.type = "button";
	quoteClearBtn.className = "pg-tr-btn";
	quoteClearBtn.setAttribute("aria-label", msg.close);
	quoteClearBtn.textContent = "×";
	quoteClearBtn.addEventListener("click", () => setQuote(undefined));
	quoteWrap.append(quoteTextEl, quoteClearBtn);

	const fileChipsWrap = document.createElement("div");
	fileChipsWrap.className = "pg-tr-file-chips";
	fileChipsWrap.dataset.composerFiles = "";

	const renderFileChips = () => {
		fileChipsWrap.replaceChildren(
			...attachments.map((att) => {
				const chip = document.createElement("span");
				chip.className = "pg-tr-file-chip";
				chip.dataset.attachmentId = att.id;
				chip.dataset.status = att.status;
				const label = document.createElement("span");
				label.textContent =
					att.status === "uploading"
						? msg.uploading(att.name)
						: `${att.name} (${formatFileSize(att.size)})`;
				if (att.status === "failed" && att.error) {
					chip.setAttribute("title", msg.uploadFailedTip(att.error));
				}
				const rm = document.createElement("button");
				rm.type = "button";
				rm.className = "pg-tr-btn";
				rm.setAttribute("aria-label", `Remove ${att.name}`);
				rm.textContent = "×";
				rm.addEventListener("click", () => {
					removedIds.add(att.id);
					attachments = attachments.filter((a) => a.id !== att.id);
					failedUploads = failedUploads.filter((f) => f.failure.id !== att.id);
					renderFileChips();
					syncUploadNotices();
					syncSendDisabled();
				});
				chip.append(label, rm);
				return chip;
			}),
		);
	};

	const setQuote = (next: QuotePayload | undefined) => {
		quote = next;
		if (!next) {
			quoteWrap.hidden = true;
			quoteTextEl.textContent = "";
		} else {
			quoteWrap.hidden = false;
			quoteTextEl.textContent = `${msg.quotedShort} ${next.text}`;
		}
	};

	const resetSessionAttachments = () => {
		uploadEpoch++;
		attachments = [];
		failedUploads = [];
		leftOutNames = [];
		removedIds = new Set<string>();
		setQuote(undefined);
		renderFileChips();
		syncUploadNotices();
		syncSendDisabled();
	};

	const resolveUploader = (): ((file: File) => Promise<AttachmentItem>) | undefined => {
		if (opts.onUpload) return opts.onUpload;
		if (opts.shell?.uploadAttachment) {
			const uploadFn = opts.shell.uploadAttachment.bind(opts.shell);
			return async (file: File) => {
				const res = await uploadFn(file);
				return {
					id: res.id,
					name: res.name,
					size: res.size,
					mime: res.mime,
					path: res.path,
					status: "ready",
				};
			};
		}
		return undefined;
	};

	const attachFiles = async (files: File[]) => {
		if (disposed) return;
		const valid: File[] = [];
		const tooLarge: string[] = [];
		for (const file of files) {
			if (file.size > ATTACH_MAX) tooLarge.push(file.name);
			else valid.push(file);
		}
		if (tooLarge.length > 0) {
			leftOutNames = [...leftOutNames, ...tooLarge];
			syncUploadNotices();
		}
		const uploader = resolveUploader();
		const myEpoch = uploadEpoch;
		for (const file of valid) {
			if (disposed || myEpoch !== uploadEpoch) return;
			const tempId = `att-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
			if (!uploader) {
				attachments = [
					...attachments,
					{ id: tempId, name: file.name, size: file.size, mime: file.type, status: "ready" },
				];
				renderFileChips();
				syncSendDisabled();
				continue;
			}
			attachments = [
				...attachments,
				{ id: tempId, name: file.name, size: file.size, mime: file.type, status: "uploading" },
			];
			renderFileChips();
			try {
				const uploaded = await uploader(file);
				if (disposed || myEpoch !== uploadEpoch || removedIds.has(tempId)) {
					continue;
				}
				attachments = attachments.map((a) => (a.id === tempId ? { ...uploaded, status: "ready" } : a));
			} catch (err) {
				if (disposed || myEpoch !== uploadEpoch || removedIds.has(tempId)) {
					continue;
				}
				const why = err instanceof Error ? err.message : String(err);
				attachments = attachments.map((a) =>
					a.id === tempId ? { ...a, status: "failed", error: why } : a,
				);
				failedUploads.push({ file, failure: { id: tempId, name: file.name, why } });
				syncUploadNotices();
			}
			renderFileChips();
			syncSendDisabled();
		}
	};

	const sendMenu = createSendMenu({
		disabled: true,
		onSendAs: (mode) => {
			void submit(mode);
		},
		onFocusComposer: focusComposer,
	});

	const stopBtn = document.createElement("button");
	stopBtn.type = "button";
	stopBtn.className = "pg-tr-btn";
	stopBtn.dataset.composerStop = "";
	stopBtn.textContent = msg.stop;
	stopBtn.hidden = !streaming;
	stopBtn.addEventListener("click", () => {
		const run = async () => {
			if (opts.onStop) {
				await opts.onStop();
				return;
			}
			if (opts.shell?.stopRun) {
				await opts.shell.stopRun(activeRunId ?? undefined);
			}
		};
		void run().catch((err) => {
			if (isAuthDeniedError(err)) failAuthClosed(err);
			else setNotice(err instanceof Error ? err.message : String(err), "warning");
		});
	});

	const setNotice = (message: string | null, semantic: "info" | "warning" | "negative" = "warning") => {
		if (!message) {
			modelRefusal.hidden = true;
			modelRefusal.textContent = "";
			return;
		}
		modelRefusal.dataset.semantic = semantic;
		modelRefusal.textContent = message;
		modelRefusal.hidden = false;
	};

	const setDisabled = (next: boolean) => {
		disabled = next;
		textarea.disabled = next;
		attachBtn.disabled = next;
		modelBtn.disabled = next;
		stopBtn.disabled = next;
		if (next) sendMenu.setDisabled(true);
		else syncSendDisabled();
	};

	const failAuthClosed = (err: unknown) => {
		setDisabled(true);
		setNotice(msg.denied, "negative");
		opts.onAuthDenied?.(err);
	};

	const syncSendDisabled = () => {
		if (disabled) {
			sendMenu.setDisabled(true);
			return;
		}
		const hasContent = textarea.value.trim().length > 0 || attachments.some((a) => a.status === "ready");
		sendMenu.setDisabled(!hasContent);
	};

	const dispatchSend = async (payload: {
		text: string;
		mode: WhenBusy;
		attachments: readonly AttachmentItem[];
		quote?: QuotePayload;
	}) => {
		try {
			if (opts.onSend) {
				await opts.onSend(payload);
				return;
			}
			if (!opts.shell) return;
			const live = opts.shell.getState();
			const runId = live.activeRunId ?? activeRunId;
			const isBusy = Boolean(live.streaming ?? streaming);
			if (isBusy && runId && opts.shell.steerRun) {
				await opts.shell.steerRun(runId, payload.text, payload.mode === "followUp" ? "queue" : "steer");
				return;
			}
			if (opts.shell.sendPrompt) {
				await opts.shell.sendPrompt(payload.text, {
					cwd: live.cwd ?? activeCwd,
					model: live.activeModel ?? (activeModel || undefined),
					attachments: payload.attachments.map((a) => ({
						id: a.id,
						name: a.name,
						path: a.path,
						mime: a.mime,
					})),
					quote: payload.quote,
				});
			}
		} catch (err) {
			if (isAuthDeniedError(err)) {
				failAuthClosed(err);
				return;
			}
			setNotice(err instanceof Error ? err.message : String(err), "warning");
		}
	};

	const submit = async (mode: WhenBusy) => {
		if (disposed || disabled) return;
		const text = textarea.value.trim();
		const ready = attachments.filter((a) => a.status === "ready");
		if (!text && ready.length === 0) return;
		const sentQuote = quote;
		textarea.value = "";
		attachments = attachments.filter((a) => a.status === "uploading");
		setQuote(undefined);
		renderFileChips();
		syncSendDisabled();
		await dispatchSend({ text, mode, attachments: ready, quote: sentQuote });
	};

	textarea.addEventListener("input", syncSendDisabled);
	textarea.addEventListener("keydown", (ev) => {
		if (ev.key === "Enter" && !ev.shiftKey) {
			ev.preventDefault();
			const mode: WhenBusy = ev.altKey ? "followUp" : sendMenu.getMode();
			void submit(mode);
		}
	});

	// Hidden file input triggered by Attach button
	const fileInput = document.createElement("input");
	fileInput.type = "file";
	fileInput.hidden = true;
	fileInput.setAttribute("multiple", "multiple");
	fileInput.addEventListener("change", () => {
		const files = fileInput.files ? Array.from(fileInput.files) : [];
		if (files.length > 0) void attachFiles(files);
		fileInput.value = "";
	});

	const attachBtn = document.createElement("button");
	attachBtn.type = "button";
	attachBtn.className = "pg-tr-btn";
	attachBtn.dataset.composerAttach = "";
	attachBtn.setAttribute("aria-label", msg.attach);
	attachBtn.textContent = "📎";
	attachBtn.addEventListener("click", () => fileInput.click());

	const insertText = (val: string) => {
		const prev = textarea.value;
		textarea.value = prev ? `${prev} ${val}` : val;
		syncSendDisabled();
	};

	const controlsExt = createComposerButtons({
		slot: "controls",
		buttons: opts.partButtons ?? [],
		where: opts.where ?? activeSessionId ?? "session",
		narrow: opts.narrow,
		insert: insertText,
		focus: focusComposer,
	});

	const inputRow = document.createElement("div");
	inputRow.className = "pg-tr-composer-input-row";
	inputRow.append(textarea, controlsExt, stopBtn, sendMenu.el);

	const box = document.createElement("div");
	box.className = "pg-tr-composer-box";
	box.append(quoteWrap, fileChipsWrap, inputRow);

	// Footer (ComposerFooterView layout): pickers at start, location + figures at end
	const footerLeft = document.createElement("div");
	footerLeft.className = "pg-tr-composer-controls pg-tr-composer-pickers";
	const modelBtn = document.createElement("button");
	modelBtn.type = "button";
	modelBtn.className = "pg-tr-btn";
	modelBtn.dataset.composerModelPicker = "";
	modelBtn.textContent = opts.modelLabel ?? (activeModel || msg.pickModel);
	modelBtn.addEventListener("click", () => opts.onPickModel?.());

	const footerExt = createComposerButtons({
		slot: "footer",
		buttons: opts.partButtons ?? [],
		where: opts.where ?? activeSessionId ?? "session",
		narrow: opts.narrow,
		insert: insertText,
		focus: focusComposer,
	});

	footerLeft.append(attachBtn, fileInput, modelBtn, footerExt);

	const initialFigures: FiguresSnapshot =
		opts.figures ??
		(initialState ? figuresFromState(initialState, opts.narrow) : undefined) ?? {
			context: 0,
			contextWindow: 128000,
			narrow: opts.narrow,
		};
	const figures = createConversationFigures(initialFigures);

	const footerDetails = document.createElement("div");
	footerDetails.className = "pg-tr-composer-details";
	if (opts.locationLabel) {
		const locEl = document.createElement("span");
		locEl.className = "pg-tr-composer-location";
		locEl.textContent = opts.locationLabel;
		footerDetails.appendChild(locEl);
	}
	footerDetails.appendChild(figures.el);

	const footer = document.createElement("div");
	footer.className = "pg-tr-composer-footer";
	footer.dataset.composerFooter = "";
	footer.append(footerLeft, footerDetails);

	root.append(statusNotices, modelRefusal, uploadNotices.el, box, footer);

	const syncFromState = (state: TranscriptShellStateLike) => {
		if (disposed) return;
		const nextSession = state.activeSessionId ?? state.activeDurableId ?? null;
		if (nextSession !== null && activeSessionId !== null && nextSession !== activeSessionId) {
			resetSessionAttachments();
		}
		if (nextSession !== null) activeSessionId = nextSession;
		activeRunId = state.activeRunId ?? null;
		activeCwd = state.cwd;
		streaming = Boolean(state.streaming);
		stopBtn.hidden = !streaming;
		root.dataset.streaming = streaming ? "true" : "false";
		if (activeRunId) root.dataset.activeRunId = activeRunId;
		else delete root.dataset.activeRunId;
		if (state.activeModel !== undefined && state.activeModel !== activeModel) {
			activeModel = state.activeModel;
			modelBtn.textContent = activeModel || msg.pickModel;
		}
		const snap = figuresFromState(state, opts.narrow);
		if (snap) figures.update(snap);
	};

	const unsub = opts.shell?.subscribe ? opts.shell.subscribe(syncFromState) : undefined;
	if (initialState) syncFromState(initialState);

	return {
		el: root,
		textarea,
		attachFiles,
		setQuote,
		setStreaming(next) {
			streaming = next;
			stopBtn.hidden = !streaming;
			root.dataset.streaming = streaming ? "true" : "false";
		},
		setActiveRunId(runId) {
			activeRunId = runId;
			if (runId) root.dataset.activeRunId = runId;
			else delete root.dataset.activeRunId;
		},
		setModelLabel(label) {
			activeModel = label;
			modelBtn.textContent = label;
		},
		setModelRefused(name, reason) {
			if (!reason) {
				setNotice(null);
			} else {
				setNotice(msg.modelRefused(name, reason), "warning");
			}
		},
		setNotice,
		setDisabled,
		restoreDraft(text) {
			const trimmed = text.trim();
			if (!trimmed) return;
			const existing = textarea.value;
			textarea.value = existing ? `${trimmed}\n${existing}` : trimmed;
			syncSendDisabled();
			if (typeof textarea.focus === "function") textarea.focus();
		},
		updateFigures(snap) {
			figures.update(snap);
		},
		focus: focusComposer,
		getValue: () => textarea.value,
		getActiveRunId: () => activeRunId,
		getAttachments: () => attachments,
		dispose() {
			if (disposed) return;
			disposed = true;
			uploadEpoch++;
			unsub?.();
			attachments = [];
			failedUploads = [];
			removedIds.clear();
		},
	};
}
