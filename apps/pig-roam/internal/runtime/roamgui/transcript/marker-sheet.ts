// Pure-DOM context marker summary/note sheet for @pig-roam/gui-transcript.
// Mirrors apps/p4/plugins/transcript/context-view.tsx + steps-sheet.tsx with strict CSP compliance.

import { createAnswerMarkdown, type MountedMarkdown } from "./answer-markdown.ts";
import { isAuthDeniedError, type MarkerSheetTarget, msg } from "./types.ts";

export interface MarkerSheetOptions {
	/** Optional async loader when the marker text is not already held in memory. */
	readonly loadText?: (target: MarkerSheetTarget) => Promise<string | undefined>;
	readonly onCopy?: (text: string) => void;
	readonly onClose?: () => void;
	readonly onAuthDenied?: (err: unknown) => void;
}

export interface MarkerSheetHandle {
	readonly el: HTMLElement;
	readonly open: (target: MarkerSheetTarget, triggerEl?: HTMLElement | null) => Promise<void>;
	readonly close: () => void;
	readonly isOpen: () => boolean;
	readonly getTarget: () => MarkerSheetTarget | null;
	readonly setError: (message: string, denied?: boolean) => void;
	readonly dispose: () => void;
}

function sheetTitle(target: MarkerSheetTarget): string {
	if (target.title) return target.title;
	return target.kind === "compaction" ? msg.compactionSummary : msg.handoffNote;
}

function entryBadgeText(target: MarkerSheetTarget): string | null {
	if (target.entryId === undefined || target.entryId === "") return null;
	return target.kind === "compaction" ? msg.summaryTab(target.entryId) : msg.handoffTab(target.entryId);
}

/** Creates an accessible, CSP-strict summary/note sheet rendered cleanly via DOM nodes. */
export function createMarkerSheet(opts: MarkerSheetOptions = {}): MarkerSheetHandle {
	const backdrop = document.createElement("div");
	backdrop.className = "pg-tr-marker-sheet-backdrop";
	backdrop.dataset.markerSheetBackdrop = "";
	backdrop.hidden = true;

	const sheet = document.createElement("section");
	sheet.className = "pg-tr-marker-sheet";
	sheet.dataset.transcriptContextSheet = "";
	sheet.setAttribute("role", "dialog");
	sheet.setAttribute("aria-modal", "true");
	sheet.setAttribute("aria-label", msg.compactionSummary);
	sheet.tabIndex = -1;

	const header = document.createElement("header");
	header.className = "pg-tr-marker-sheet-head";

	const titleWrap = document.createElement("div");
	titleWrap.className = "pg-tr-marker-sheet-title-wrap";

	const titleEl = document.createElement("h2");
	titleEl.className = "pg-tr-marker-sheet-title";
	titleEl.dataset.markerSheetTitle = "";

	const badgeEl = document.createElement("span");
	badgeEl.className = "pg-tr-marker-sheet-badge";
	badgeEl.dataset.markerSheetBadge = "";
	badgeEl.hidden = true;

	titleWrap.append(titleEl, badgeEl);

	const closeBtn = document.createElement("button");
	closeBtn.type = "button";
	closeBtn.className = "pg-tr-btn";
	closeBtn.dataset.markerSheetClose = "";
	closeBtn.setAttribute("aria-label", msg.close);
	closeBtn.textContent = msg.close;

	header.append(titleWrap, closeBtn);

	const body = document.createElement("div");
	body.className = "pg-tr-marker-sheet-body";
	body.dataset.markerSheetBody = "";

	sheet.append(header, body);
	backdrop.appendChild(sheet);

	let currentTarget: MarkerSheetTarget | null = null;
	let returnFocusEl: HTMLElement | null = null;
	let mountedMd: MountedMarkdown | null = null;
	let requestEpoch = 0;
	let disposed = false;

	const clearMarkdown = () => {
		if (mountedMd) {
			mountedMd.dispose();
			mountedMd = null;
		}
	};

	const renderStatus = (text: string) => {
		clearMarkdown();
		const el = document.createElement("div");
		el.className = "pg-tr-marker-sheet-status";
		el.dataset.markerSheetStatus = "";
		el.textContent = text;
		body.replaceChildren(el);
	};

	const renderError = (message: string, denied: boolean, allowRetry: boolean) => {
		clearMarkdown();
		const wrap = document.createElement("div");
		wrap.className = "pg-tr-marker-sheet-status";

		const alert = document.createElement("div");
		alert.className = "pg-tr-notice";
		alert.dataset.semantic = denied ? "negative" : "warning";
		alert.dataset.markerSheetError = "";
		alert.setAttribute("role", "alert");
		alert.textContent = message;
		wrap.appendChild(alert);

		if (allowRetry && !denied && currentTarget && opts.loadText) {
			const retryBtn = document.createElement("button");
			retryBtn.type = "button";
			retryBtn.className = "pg-tr-btn";
			retryBtn.dataset.markerSheetRetry = "";
			retryBtn.textContent = msg.retry;
			retryBtn.addEventListener("click", () => {
				if (currentTarget) void loadContent(currentTarget);
			});
			wrap.appendChild(retryBtn);
		}
		body.replaceChildren(wrap);
	};

	const renderArticle = (target: MarkerSheetTarget, text: string) => {
		clearMarkdown();
		const article = document.createElement("article");
		article.className = "pg-tr-marker-sheet-article";
		if (target.entryId !== undefined) {
			article.dataset.transcriptContext = String(target.entryId);
		}
		article.setAttribute("aria-label", sheetTitle(target));
		mountedMd = createAnswerMarkdown({
			text,
			writing: false,
			onCopy: opts.onCopy,
		});
		article.appendChild(mountedMd.el);
		body.replaceChildren(article);
	};

	const loadContent = async (target: MarkerSheetTarget) => {
		const epoch = ++requestEpoch;
		if (target.text !== undefined) {
			if (target.text.trim()) renderArticle(target, target.text);
			else renderStatus(msg.messageUnavailable);
			return;
		}
		if (!opts.loadText) {
			renderStatus(msg.messageUnavailable);
			return;
		}
		renderStatus(msg.loading);
		try {
			const text = await opts.loadText(target);
			if (disposed || epoch !== requestEpoch) return;
			if (!text || !text.trim()) {
				renderStatus(msg.messageUnavailable);
				return;
			}
			renderArticle(target, text);
		} catch (err) {
			if (disposed || epoch !== requestEpoch) return;
			if (isAuthDeniedError(err)) {
				renderError(msg.denied, true, false);
				opts.onAuthDenied?.(err);
				return;
			}
			const why = err instanceof Error ? err.message : String(err);
			renderError(why || msg.messageUnavailable, false, true);
		}
	};

	const close = () => {
		if (backdrop.hidden) return;
		requestEpoch++;
		backdrop.hidden = true;
		currentTarget = null;
		clearMarkdown();
		body.replaceChildren();
		const targetFocus = returnFocusEl;
		returnFocusEl = null;
		if (targetFocus && typeof targetFocus.focus === "function") {
			targetFocus.focus();
		}
		opts.onClose?.();
	};

	closeBtn.addEventListener("click", close);
	backdrop.addEventListener("click", (ev) => {
		if (ev.target === backdrop) close();
	});
	backdrop.addEventListener("keydown", (ev) => {
		if (ev.key === "Escape") {
			ev.preventDefault();
			close();
		}
	});

	return {
		el: backdrop,
		async open(target, triggerEl) {
			if (disposed) return;
			currentTarget = target;
			if (triggerEl !== undefined) returnFocusEl = triggerEl;
			const title = sheetTitle(target);
			titleEl.textContent = title;
			sheet.setAttribute("aria-label", title);
			sheet.dataset.markerKind = target.kind;
			const badge = entryBadgeText(target);
			if (badge) {
				badgeEl.textContent = badge;
				badgeEl.hidden = false;
			} else {
				badgeEl.textContent = "";
				badgeEl.hidden = true;
			}
			backdrop.hidden = false;
			// The sheet is modal at once: Escape has to work while its text is still loading.
			closeBtn.focus();
			await loadContent(target);
		},
		close,
		isOpen: () => !backdrop.hidden,
		getTarget: () => currentTarget,
		setError(message, denied = false) {
			requestEpoch++;
			renderError(message, denied, false);
		},
		dispose() {
			if (disposed) return;
			disposed = true;
			requestEpoch++;
			clearMarkdown();
			body.replaceChildren();
			backdrop.hidden = true;
		},
	};
}
