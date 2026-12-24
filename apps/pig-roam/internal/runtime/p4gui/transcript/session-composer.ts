// Port of apps/p4/plugins/transcript/session-composer.tsx
// Full interactive session composer with attachments, upload cleanup, upload notices, quote preview,
// send mode menu (Steer / Queue), Stop button, live ShellState sync, extension buttons, model picker, and figures bar.

import { THINKING_LEVELS as PROVIDER_THINKING_LEVELS } from "../auth_providers/types.ts";
import { createComposerPlaces } from "./plugin-places.ts";
import { conversationFigures } from "./conversation-figures.ts";
import { setIcon } from "./icon.ts";
import { createComposerButtons } from "./composer-buttons.ts";
import { type ComposerDrafts, createComposerDrafts, type DraftOwner, type FailedUpload, putBack } from "./composer-drafts.ts";
import { createConversationFigures, type FiguresSnapshot } from "./figures.ts";
import { createRunOwner, type RunOwner } from "./live.ts";
import { createSendMenu } from "./send-menu.ts";
import {
	ATTACH_MAX,
	type AttachmentItem,
	type ComposerPartButton,
	formatFileSize,
	isAuthDeniedError,
	msg,
	type QueuedItem,
	queuedItem,
	type QuotePayload,
	type TranscriptShellLike,
	type TranscriptShellStateLike,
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
	/** Where drafts go while no composer shows them; without it they last as long as this composer. */
	readonly drafts?: ComposerDrafts;
	/** Knows whose run is live; without it the composer takes a run it is mounted in for its own conversation's. */
	readonly ownsRun?: RunOwner;
	readonly onSend?: (payload: {
		text: string;
		mode: WhenBusy;
		attachments: readonly AttachmentItem[];
		quote?: QuotePayload;
		thinkingLevel?: string;
	}) => void | Promise<void>;
	readonly onStop?: () => void | Promise<void>;
	readonly onUpload?: (file: File, signal?: AbortSignal) => Promise<AttachmentItem>;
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
	/** Closes the composer because this conversation refused the reader; another conversation opens it again. */
	readonly deny: () => void;
	readonly restoreDraft: (text: string) => void;
	/** Puts messages that will not be sent back where they were written, before what is there. */
	readonly giveBack: (session: string | null, items: readonly QueuedItem[]) => void;
	readonly updateFigures: (snap: FiguresSnapshot) => void;
	readonly focus: () => void;
	readonly getValue: () => string;
	readonly getActiveRunId: () => string | null;
	readonly getAttachments: () => readonly AttachmentItem[];
	readonly dispose: () => void;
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
	let failedUploads: FailedUpload[] = [];
	let leftOutNames: string[] = [];
	// Drafts stay in the page, never in browser storage or another conversation.
	const drafts = opts.drafts ?? createComposerDrafts();
	let returned: ReturnType<typeof putBack>["returned"] = [];
	/** The uploads under way; aborting one also lets the next file start. */
	const uploads = new Map<AttachmentItem, AbortController>();
	const uploadFiles = new WeakMap<AttachmentItem, File>();
	let uploadEpoch = 0;
	const ownsRun = opts.ownsRun ?? createRunOwner();
	/** The shell is busy with another conversation's run, which a message written here must not steer. */
	let foreignRun = false;
	/** The stop asked for the live run, and where it was asked. It outlives a look at another conversation. */
	/** Ends the waits for a run that is over but not yet on the page. */
	const waits = new Set<() => void>();
	/** The conversation whose returned messages were asked for. */
	let askedReturned: { readonly session: string | null } | undefined;
	let stopping: { readonly session: string | null } | undefined;
	let disabled = false;
	let manuallyDisabled = false;
	let denied = false;
	let unavailable = false;
	/** Somebody invited: the model is the chat's. */
	let invited = false;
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
	textarea.setAttribute("data-message", "");
	textarea.setAttribute("aria-label", msg.message);
	textarea.setAttribute("placeholder", opts.placeholder ?? msg.placeholder);

	const focusComposer = () => textarea.focus();

	const uploadNotices = createUploadNotices({
		onRetry: () => {
			const retryFiles = failedUploads.map((f) => f.file);
			if (disabled) return;
			clearFailed();
			if (retryFiles.length > 0) void attachFiles(retryFiles);
		},
		onDismissFailed: () => clearFailed(),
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
					attachments = attachments.filter((a) => a !== att);
					failedUploads = failedUploads.filter((f) => f.failure.id !== att.id);
					uploads.get(att)?.abort();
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

	const clearFailed = () => {
		attachments = attachments.filter((a) => a.status !== "failed");
		failedUploads = [];
		renderFileChips();
		syncUploadNotices();
		syncSendDisabled();
	};

	const cancelUploads = () => {
		uploadEpoch++;
		for (const upload of uploads.values()) upload.abort();
		uploads.clear();
	};

	/** Hands the draft to the store. A file still uploading goes back as a failed one, which Retry sends again. */
	const keepDraft = () => {
		const failed = [...failedUploads];
		const files = attachments.map((item): AttachmentItem => {
			const file = uploadFiles.get(item);
			if (item.status !== "uploading" || !file) return item;
			failed.push({ file, failure: { id: item.id, name: item.name, why: msg.uploadInterrupted } });
			return { ...item, status: "failed", error: msg.uploadInterrupted };
		});
		cancelUploads();
		drafts.keep(activeSessionId, { text: textarea.value, quote, files, failed, returned });
	};

	const showDraft = () => {
		const saved = drafts.take(activeSessionId);
		textarea.value = saved?.text ?? "";
		attachments = [...(saved?.files ?? [])];
		failedUploads = [...(saved?.failed ?? [])];
		returned = saved?.returned ?? [];
		leftOutNames = [];
		setQuote(saved?.quote);
		renderFileChips();
		syncUploadNotices();
		syncSendDisabled();
	};

	const switchSession = (next: string | null) => {
		keepDraft();
		activeSessionId = next;
		denied = false;
		closeModelMenu();
		closeThinkingMenu();
		setNotice(null);
		showDraft();
		places.show(next);
		syncDisabled();
	};

	const resolveUploader = (): ((file: File, signal: AbortSignal) => Promise<AttachmentItem>) | undefined => {
		if (opts.onUpload) return opts.onUpload;
		if (opts.shell?.uploadAttachment) {
			const uploadFn = opts.shell.uploadAttachment.bind(opts.shell);
			return async (file, signal) => {
				const res = await uploadFn(file, { signal });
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
		if (disposed || disabled) return;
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
		if (!valid.length) return;
		const uploader = resolveUploader();
		if (!uploader) {
			setNotice("File uploads are unavailable in this shell.");
			return;
		}
		const myEpoch = uploadEpoch;
		const batch = valid.map((file): AttachmentItem => ({
			id: `att-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`,
			name: file.name, size: file.size, mime: file.type, status: "uploading",
		}));
		batch.forEach((item, i) => uploadFiles.set(item, valid[i]!));
		attachments = [...attachments, ...batch];
		renderFileChips();
		syncSendDisabled();
		for (const [index, item] of batch.entries()) {
			if (disposed || myEpoch !== uploadEpoch) return;
			if (!attachments.includes(item)) continue;
			const file = valid[index]!;
			const abort = new AbortController();
			uploads.set(item, abort);
			try {
				// An uploader that ignores the signal must not hold up the files after a removed one.
				await new Promise<void>((resolve, reject) => {
					abort.signal.addEventListener("abort", () => reject(abort.signal.reason), { once: true });
					uploader(file, abort.signal).then((uploaded) => {
						// A removed or left file is not in the list any more, so its late answer changes nothing.
						if (!disposed && attachments.includes(item)) {
							attachments = attachments.map((a) => (a === item ? { ...uploaded, status: "ready" } : a));
							renderFileChips();
							syncSendDisabled();
						}
						resolve();
					}, reject);
				});
			} catch (err) {
				if (disposed || myEpoch !== uploadEpoch) return;
				if (!attachments.includes(item)) continue;
				if (isAuthDeniedError(err)) {
					attachments = attachments.filter((a) => a.status !== "uploading");
					renderFileChips();
					failAuthClosed(err);
					return;
				}
				const why = err instanceof Error ? err.message : String(err);
				attachments = attachments.map((a) => a === item ? { ...a, status: "failed", error: why } : a);
				failedUploads.push({ file, failure: { id: item.id, name: file.name, why } });
				syncUploadNotices();
			} finally {
				uploads.delete(item);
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
	setIcon(stopBtn, "stop", msg.stop);
	const canStop = Boolean(opts.onStop || opts.shell?.stopRun);
	const syncStop = () => {
		stopBtn.hidden = !streaming;
		stopBtn.disabled = disabled || !canStop || stopping !== undefined;
	};
	syncStop();
	if (!canStop) {
		stopBtn.title = "Stop is unavailable in this shell";
	}
	stopBtn.addEventListener("click", () => {
		if (stopBtn.disabled) return;
		const mine = { session: activeSessionId };
		stopping = mine;
		syncStop();
		const run = async () => {
			if (opts.onStop) {
				await opts.onStop();
				return;
			}
			if (opts.shell?.stopRun) {
				await opts.shell.stopRun(activeRunId ?? undefined);
			}
		};
		void run()
			.catch((err) => {
				if (disposed || activeSessionId !== mine.session) return;
				if (isAuthDeniedError(err)) failAuthClosed(err);
				else setNotice(err instanceof Error ? err.message : String(err), "warning");
			})
			.finally(() => {
				if (disposed || stopping !== mine) return;
				stopping = undefined;
				syncStop();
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

	const syncDisabled = () => {
		disabled = manuallyDisabled || unavailable || denied;
		textarea.disabled = disabled;
		attachBtn.disabled = disabled;
		modelBtn.disabled = disabled || !canPickModel || invited;
		syncStop();
		if (disabled) closeModelMenu();
		syncSendDisabled();
	};

	const setDisabled = (next: boolean) => {
		manuallyDisabled = next;
		syncDisabled();
	};

	const deny = () => {
		denied = true;
		syncDisabled();
		setNotice(msg.denied, "negative");
	};

	const failAuthClosed = (err: unknown) => {
		deny();
		opts.onAuthDenied?.(err);
	};

	const syncSendDisabled = () => {
		const hasContent = textarea.value.trim().length > 0 || (opts.onSend && attachments.length > 0);
		root.dataset.empty = String(!hasContent);
		sendMenu.setDisabled(disabled || !hasContent || attachments.some((a) => a.status !== "ready"));
	};

	/**
	 * Waits until the page sees that `run` is over: null then, the id of the run that followed it, or undefined when the
	 * reader left the conversation.
	 */
	const runOver = (session: string | null, run: string) => new Promise<string | null | undefined>((resolve) => {
		let unsubscribe: (() => void) | undefined;
		const look = () => {
			const state = opts.shell?.getState();
			const now = disposed || activeSessionId !== session ? undefined
				: !state?.streaming ? null : state.activeRunId && state.activeRunId !== run ? state.activeRunId : run;
			if (now === run) return;
			waits.delete(look);
			unsubscribe?.();
			resolve(now);
		};
		waits.add(look);
		unsubscribe = opts.shell?.subscribe?.(look);
		look();
		if (!waits.has(look)) unsubscribe?.();
	});

	const submit = async (mode: WhenBusy) => {
		if (disposed || disabled || attachments.some((a) => a.status !== "ready")) return;
		const original = textarea.value;
		const text = original.trim();
		if (!text && (!opts.onSend || !attachments.length)) {
			if (attachments.length) setNotice("Add a message to send these files.");
			return;
		}
		// The page may take the words for itself (chrome_shell/egg.ts); then nothing is sent.
		if (!attachments.length && !dispatchEvent(new CustomEvent("pig-roam:typed", { detail: text, cancelable: true }))) {
			textarea.value = "";
			syncSendDisabled();
			return;
		}
		const shell = opts.shell;
		const live = shell?.getState();
		if (live?.canSend === false || live?.loadingSession) return;
		if (foreignRun && live?.streaming) {
			setNotice(msg.otherRunBusy);
			return;
		}
		const isBusy = live?.streaming ?? streaming;
		const runId = live?.activeRunId ?? activeRunId;
		if (!opts.onSend) {
			// A shell that keeps no queue steers with text alone.
			if (isBusy && (attachments.length || quote) && !shell?.takeQueued) {
				setNotice("Wait for the current run to finish before sending files or quotes.");
				return;
			}
			if (isBusy && !runId) {
				setNotice("The run is starting. Try sending again when it is ready.");
				return;
			}
			if (isBusy ? !shell?.steerRun : !shell?.sendPrompt) {
				setNotice("Sending is unavailable in this shell.");
				return;
			}
		}
		// sendPrompt resolves at the end of the stream. Leave the field free for steering.
		const session = activeSessionId;
		const sentQuote = quote;
		const ready = attachments;
		const number = drafts.nextSend();
		returned = [];
		textarea.value = "";
		attachments = [];
		setQuote(undefined);
		setNotice(null);
		renderFileChips();
		syncSendDisabled();
		try {
			const thinkingLevel = supportsThinking() && activeThinkingLevel ? activeThinkingLevel : undefined;
			if (opts.onSend) {
				await opts.onSend({
					text,
					mode,
					attachments: ready,
					quote: sentQuote,
					...(thinkingLevel ? { thinkingLevel } : {}),
				});
				return;
			}
			const brings = ready.length || sentQuote || thinkingLevel
				? {
					...(ready.length ? { attachments: ready.map(({ id, name, path, mime, size }) => ({ id, name, path, mime, size })) } : {}),
					...(sentQuote ? { quote: sentQuote } : {}),
					...(thinkingLevel ? { thinkingLevel } : {}),
				} : undefined;
			for (let run = isBusy ? runId : null; run;) {
				try {
					await shell!.steerRun!(run, text, mode === "followUp" ? "queue" : "steer", brings);
					return;
				} catch (err) {
					// The run ended while this was on its way. It took nothing, so the message goes out when the page knows too.
					if ((err as { status?: number } | null)?.status !== 404) throw err;
					const next = await runOver(session, run);
					if (next === undefined || (next === null && !shell!.sendPrompt)) throw err;
					run = next;
				}
			}
			await shell!.sendPrompt!(text, {
				rejectOnFailure: true,
				cwd: live?.cwd ?? activeCwd,
				model: live?.activeModel ?? (activeModel || undefined),
				...(thinkingLevel ? { thinkingLevel } : {}),
				attachments: ready.map(({ id, name, path, mime }) => ({ id, name, path, mime })),
				quote: sentQuote,
			});
		} catch (err) {
			drafts.refuse(session, { send: number, text: original, quote: sentQuote, files: ready }, err, owner);
		}
	};

	const owner: DraftOwner = {
		session: () => activeSessionId,
		keep: () => keepDraft(),
		refused(refusal, err) {
			const draft = putBack({ text: textarea.value, quote, files: attachments, failed: failedUploads, returned }, refusal);
			textarea.value = draft.text;
			attachments = [...draft.files];
			returned = draft.returned;
			setQuote(draft.quote);
			renderFileChips();
			syncSendDisabled();
			if (err === undefined) return;
			if (isAuthDeniedError(err)) failAuthClosed(err);
			else setNotice(err instanceof Error ? err.message : String(err));
		},
	};

	const giveBack = (session: string | null, items: readonly QueuedItem[]) => {
		for (const { text, quote, files } of items) {
			drafts.refuse(session, { send: drafts.nextSend(), text, quote, files: files ?? [] }, undefined, owner);
		}
	};

	/** What waited behind a stopped run was not sent, so it comes back to be sent, changed or left. */
	const takeReturned = (state: TranscriptShellStateLike) => {
		if (!state.returned) {
			askedReturned = undefined;
			return;
		}
		if (!opts.shell?.takeQueued || state.loadingSession || state.canSend === false || askedReturned?.session === activeSessionId) return;
		const asked = askedReturned = { session: activeSessionId };
		void opts.shell.takeQueued().then((items) => giveBack(asked.session, items.map(queuedItem)), (err) => {
			if (!disposed && activeSessionId === asked.session) setNotice(err instanceof Error ? err.message : String(err));
		});
	};

	textarea.addEventListener("input", syncSendDisabled);
	textarea.addEventListener("keydown", (ev) => {
		if (ev.key === "Enter" && !ev.shiftKey && !ev.isComposing) {
			ev.preventDefault();
			const mode: WhenBusy = ev.altKey ? "followUp" : sendMenu.getMode();
			void submit(mode);
		}
	});
	textarea.addEventListener("paste", (ev) => {
		const dt = ev.clipboardData;
		if (!dt) return;
		const images: File[] = [];
		const items = dt.items ? Array.from(dt.items) : [];
		for (const item of items) {
			if (item.kind === "file" && item.type.startsWith("image/")) {
				const raw = item.getAsFile();
				if (raw) images.push(raw);
			}
		}
		if (!images.length && dt.files) {
			for (const file of Array.from(dt.files)) {
				if (file.type.startsWith("image/")) images.push(file);
			}
		}
		if (!images.length) return;
		const hasText = Boolean(dt.getData("text/plain"));
		if (!hasText) ev.preventDefault();
		const stamp = Date.now();
		const normalized = images.map((file, idx) => {
			if (file.name && file.name.trim()) return file;
			const ext = (file.type.split("/")[1] || "png").replace(/[^a-z0-9]/gi, "") || "png";
			return new File([file], `pasted-image-${stamp}${images.length > 1 ? `-${idx + 1}` : ""}.${ext}`, {
				type: file.type || "image/png",
			});
		});
		void attachFiles(normalized);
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
	setIcon(attachBtn, "add", msg.attach);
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

	const places = createComposerPlaces({
		lend: opts.shell?.lendPluginPlace?.bind(opts.shell),
		workspace: () => activeCwd ?? "",
		insert: insertText,
		focus: focusComposer,
	});

	const inputRow = document.createElement("div");
	inputRow.className = "pg-tr-composer-input-row";
	inputRow.append(attachBtn, controlsExt, places.el.controls, stopBtn, sendMenu.el);

	const box = document.createElement("div");
	box.className = "pg-tr-composer-box";
	box.setAttribute("data-composer-field", "");
	box.append(quoteWrap, fileChipsWrap, textarea, inputRow);

	// Footer (ComposerFooterView layout): pickers at start, location + figures at end
	const footerLeft = document.createElement("div");
	footerLeft.className = "pg-tr-composer-controls pg-tr-composer-pickers";
	const modelWrap = document.createElement("div");
	modelWrap.className = "pg-tr-menu-wrap";
	const modelBtn = document.createElement("button");
	modelBtn.type = "button";
	modelBtn.className = "pg-tr-btn";
	modelBtn.dataset.composerModelPicker = "";
	// A model as upstream's picker words it: its name, and quietly whose it is.
	const showModel = (picked?: { id: string; name?: string }) => {
		if (!activeModel) return modelBtn.replaceChildren(document.createTextNode(msg.pickModel));
		const known: { name?: string; provider?: string; providerName?: string } | undefined = opts.shell?.getState()?.models?.find((m) => m.id === activeModel) ?? picked;
		const cut = activeModel.indexOf("/");
		const provider = known?.provider || (cut > 0 ? activeModel.slice(0, cut) : "");
		const rest = provider && activeModel.startsWith(`${provider}/`) ? activeModel.slice(provider.length + 1) : activeModel;
		const name = document.createElement("span");
		name.textContent = known?.name && known.name !== activeModel ? known.name : rest;
		const whose = document.createElement("span");
		whose.className = "pg-tr-model-provider";
		whose.textContent = ` (${known?.providerName || provider})`;
		modelBtn.replaceChildren(name, ...(provider ? [whose] : []));
	};
	if (opts.modelLabel !== undefined && opts.modelLabel !== activeModel) modelBtn.textContent = opts.modelLabel;
	else showModel();
	const canPickModel = Boolean(
		opts.onPickModel ||
			opts.shell?.setModel ||
			opts.shell?.apiFetch ||
			(opts.shell?.getState()?.models?.length ?? 0) > 0,
	);
	if (!canPickModel) {
		modelBtn.disabled = true;
		modelBtn.title = "Model picker unavailable";
	}
	const modelMenu = document.createElement("div");
	modelMenu.className = "pg-tr-menu-popup";
	modelMenu.dataset.composerModelMenu = "";
	modelMenu.setAttribute("role", "listbox");
	modelMenu.hidden = true;
	let modelMenuOpen = false;
	const closeModelMenu = () => {
		modelMenuOpen = false;
		modelMenu.hidden = true;
		modelBtn.setAttribute("aria-expanded", "false");
	};
	modelWrap.addEventListener("keydown", (ev) => {
		if (ev.key === "Escape" && modelMenuOpen) {
			ev.preventDefault();
			ev.stopPropagation();
			closeModelMenu();
			modelBtn.focus();
		}
	});
	const renderModelOptions = (models: ReadonlyArray<{ id: string; name?: string }>) => {
		if (models.length === 0) {
			const empty = document.createElement("div");
			empty.className = "pg-tr-menu-item";
			empty.textContent = "No models available";
			modelMenu.replaceChildren(empty);
			return;
		}
		modelMenu.replaceChildren(
			...models.map((m) => {
				const item = document.createElement("button");
				item.type = "button";
				item.className = "pg-tr-menu-item";
				item.setAttribute("role", "option");
				item.setAttribute("aria-selected", m.id === activeModel ? "true" : "false");
				item.dataset.composerModelOption = m.id;
				item.textContent = m.name || m.id;
				item.addEventListener("click", () => {
					activeModel = m.id;
					showModel(m);
					syncThinkingVisibility();
					opts.shell?.setModel?.(m.id);
					closeModelMenu();
				});
				return item;
			}),
		);
	};
	modelBtn.addEventListener("click", () => {
		if (disabled || !canPickModel) return;
		if (opts.onPickModel) {
			opts.onPickModel();
			return;
		}
		if (modelMenuOpen) {
			closeModelMenu();
			return;
		}
		modelMenuOpen = true;
		modelBtn.setAttribute("aria-expanded", "true");
		modelMenu.hidden = false;
		const cached = opts.shell?.getState()?.models;
		if (Array.isArray(cached) && cached.length > 0) {
			renderModelOptions(cached);
			return;
		}
		if (opts.shell?.apiFetch) {
			const loadingEl = document.createElement("div");
			loadingEl.className = "pg-tr-menu-item";
			loadingEl.textContent = msg.loading;
			modelMenu.replaceChildren(loadingEl);
			const session = activeSessionId;
			void opts.shell
				.apiFetch<{ models?: Array<{ id: string; name?: string }> }>("/api/models")
				.then((res) => {
					if (disposed || !modelMenuOpen) return;
					const list = Array.isArray(res?.models) ? res.models : [];
					renderModelOptions(list);
				})
				.catch((err) => {
					if (disposed || session !== activeSessionId) return;
					closeModelMenu();
					if (isAuthDeniedError(err)) failAuthClosed(err);
					else setNotice(err instanceof Error ? err.message : String(err), "warning");
				});
			return;
		}
		renderModelOptions([]);
	});
	modelWrap.append(modelBtn, modelMenu);

	const THINKING_STORAGE_KEY = "pig-roam.composer.thinkingLevel";
	const THINKING_LABELS: Record<string, string> = {
		"": "Default",
		off: "Off",
		minimal: "Minimal",
		low: "Low",
		medium: "Medium",
		high: "High",
		xhigh: "X-High",
		max: "Max",
	};
	const thinkingOptions = (): ReadonlyArray<{ value: string; label: string }> => {
		const raw = opts.shell?.getState()?.thinkingLevels;
		const levels = Array.isArray(raw) && raw.length > 0 ? raw : PROVIDER_THINKING_LEVELS;
		return [
			{ value: "", label: THINKING_LABELS[""]! },
			...levels.map((v) => ({ value: v, label: THINKING_LABELS[v] ?? v })),
		];
	};
	// Matches p4gui/auth_providers/model_picker.ts levelsShown(chosen): hide when the active model explicitly disables reasoning.
	const supportsThinking = (): boolean => {
		if (!activeModel) return true;
		const known = opts.shell?.getState()?.models?.find((m) => m.id === activeModel);
		if (!known) return true;
		if (known.thinking === false || known.reasoning === false) return false;
		return true;
	};
	let activeThinkingLevel = "";
	try {
		const saved = typeof localStorage !== "undefined" ? localStorage.getItem(THINKING_STORAGE_KEY) : null;
		if (saved && thinkingOptions().some((l) => l.value === saved)) activeThinkingLevel = saved;
	} catch {
		// ignore storage errors in restricted contexts
	}

	const thinkingWrap = document.createElement("div");
	thinkingWrap.className = "pg-tr-menu-wrap";
	thinkingWrap.dataset.composerThinkingWrap = "";
	const thinkingBtn = document.createElement("button");
	thinkingBtn.type = "button";
	thinkingBtn.className = "pg-tr-btn";
	thinkingBtn.dataset.composerThinkingPicker = "";
	thinkingBtn.setAttribute("aria-haspopup", "listbox");
	thinkingBtn.setAttribute("aria-expanded", "false");
	const showThinking = () => {
		const options = thinkingOptions();
		const found = options.find((l) => l.value === activeThinkingLevel) ?? options[0]!;
		thinkingBtn.textContent = `Thinking: ${found.label}`;
	};
	showThinking();

	const thinkingMenu = document.createElement("div");
	thinkingMenu.className = "pg-tr-menu-popup";
	thinkingMenu.dataset.composerThinkingMenu = "";
	thinkingMenu.setAttribute("role", "listbox");
	thinkingMenu.hidden = true;
	let thinkingMenuOpen = false;
	const closeThinkingMenu = () => {
		thinkingMenuOpen = false;
		thinkingMenu.hidden = true;
		thinkingBtn.setAttribute("aria-expanded", "false");
	};
	const syncThinkingVisibility = () => {
		const shown = supportsThinking();
		thinkingWrap.hidden = !shown;
		if (!shown && thinkingMenuOpen) closeThinkingMenu();
		showThinking();
	};
	syncThinkingVisibility();
	thinkingWrap.addEventListener("keydown", (ev) => {
		if (ev.key === "Escape" && thinkingMenuOpen) {
			ev.preventDefault();
			closeThinkingMenu();
			thinkingBtn.focus();
		}
	});
	thinkingBtn.addEventListener("click", () => {
		if (thinkingMenuOpen) {
			closeThinkingMenu();
			return;
		}
		closeModelMenu();
		thinkingMenuOpen = true;
		thinkingMenu.hidden = false;
		thinkingBtn.setAttribute("aria-expanded", "true");
		thinkingMenu.replaceChildren(
			...thinkingOptions().map((lvl) => {
				const item = document.createElement("button");
				item.type = "button";
				item.className = "pg-tr-menu-item";
				item.setAttribute("role", "option");
				item.setAttribute("aria-selected", lvl.value === activeThinkingLevel ? "true" : "false");
				item.dataset.thinkingLevel = lvl.value;
				item.textContent = lvl.label;
				item.addEventListener("click", () => {
					activeThinkingLevel = lvl.value;
					try {
						if (typeof localStorage !== "undefined") {
							if (activeThinkingLevel) localStorage.setItem(THINKING_STORAGE_KEY, activeThinkingLevel);
							else localStorage.removeItem(THINKING_STORAGE_KEY);
						}
					} catch {
						// ignore
					}
					showThinking();
					closeThinkingMenu();
					focusComposer();
				});
				return item;
			}),
		);
	});
	thinkingWrap.append(thinkingBtn, thinkingMenu);

	const footerExt = createComposerButtons({
		slot: "footer",
		buttons: opts.partButtons ?? [],
		where: opts.where ?? activeSessionId ?? "session",
		narrow: opts.narrow,
		insert: insertText,
		focus: focusComposer,
	});

	footerLeft.append(fileInput, modelWrap, thinkingWrap, footerExt, places.el.footer);

	const initialFigures: FiguresSnapshot =
		opts.figures ??
		initialState ? conversationFigures(initialState, opts.narrow) : {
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

	root.append(statusNotices, modelRefusal, uploadNotices.el, box, footer, places.el.below);

	const syncFromState = (state: TranscriptShellStateLike) => {
		if (disposed) return;
		const nextSession = state.activeSessionId ?? state.activeDurableId ??
			(state.activeSessionId === null || state.activeDurableId === null ? null : opts.where ?? null);
		if (nextSession !== activeSessionId) switchSession(nextSession);
		const blocked = state.canSend === false || Boolean(state.loadingSession);
		if (unavailable !== blocked || invited !== (state.isOwner === false)) {
			unavailable = blocked;
			invited = state.isOwner === false;
			syncDisabled();
		}
		streaming = ownsRun(state);
		foreignRun = Boolean(state.streaming) && !streaming;
		if (!state.streaming) stopping = undefined;
		activeRunId = foreignRun ? null : state.activeRunId ?? null;
		activeCwd = state.cwd;
		syncStop();
		root.dataset.streaming = streaming ? "true" : "false";
		if (activeRunId) root.dataset.activeRunId = activeRunId;
		else delete root.dataset.activeRunId;
		if (state.activeModel !== undefined && state.activeModel !== activeModel) {
			activeModel = state.activeModel;
			showModel();
		}
		syncThinkingVisibility();
		figures.update(conversationFigures(state, opts.narrow));
		takeReturned(state);
	};

	showDraft();
	const unmount = drafts.mount(owner);
	const unsub = opts.shell?.subscribe ? opts.shell.subscribe(syncFromState) : undefined;
	if (initialState) syncFromState(initialState);
	places.show(activeSessionId);

	return {
		el: root,
		textarea,
		attachFiles,
		setQuote,
		setStreaming(next) {
			streaming = next;
			syncStop();
			root.dataset.streaming = streaming ? "true" : "false";
		},
		setActiveRunId(runId) {
			activeRunId = runId;
			if (runId) root.dataset.activeRunId = runId;
			else delete root.dataset.activeRunId;
		},
		setModelLabel(label) {
			activeModel = label;
			showModel();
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
		deny,
		restoreDraft(text) {
			const trimmed = text.trim();
			if (!trimmed) return;
			const existing = textarea.value;
			textarea.value = existing ? `${trimmed}\n${existing}` : trimmed;
			syncSendDisabled();
			if (typeof textarea.focus === "function") textarea.focus();
		},
		giveBack(session, items) {
			giveBack(session, items);
			if (session === activeSessionId) focusComposer();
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
			keepDraft();
			disposed = true;
			places.dispose();
			unmount();
			unsub?.();
			for (const look of [...waits]) look();
			attachments = [];
			failedUploads = [];
		},
	};
}
