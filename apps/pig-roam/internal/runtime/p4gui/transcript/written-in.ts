// Port of apps/p4/plugins/transcript/written-in.tsx
// Progressive streaming text reveals without re-rendering parent containers.
// Supports RAF/timer chunk progression, stream-end / user-initiated skip, and full dispose cleanup.

export interface RevealsTracker {
	writing(id: string, active: boolean): void;
	isWriting(id?: string): boolean;
	subscribe(fn: () => void): () => void;
}

export function createRevealsTracker(): RevealsTracker {
	const active = new Set<string>();
	const listeners = new Set<() => void>();
	const notify = () => {
		for (const fn of [...listeners]) fn();
	};
	return {
		writing(id, isActive) {
			const had = active.has(id);
			if (isActive) active.add(id);
			else active.delete(id);
			if (had !== active.has(id)) notify();
		},
		isWriting(id) {
			return id ? active.has(id) : active.size > 0;
		},
		subscribe(fn) {
			listeners.add(fn);
			return () => listeners.delete(fn);
		},
	};
}

export type RevealScheduler = (cb: () => void) => () => void;

export interface WrittenInOptions {
	readonly id: string;
	readonly content?: Node;
	readonly text?: string;
	readonly complete: boolean;
	readonly reveals: RevealsTracker;
	readonly chunkSize?: number;
	readonly intervalMs?: number;
	readonly schedule?: RevealScheduler;
	readonly skipOnUser?: boolean;
	readonly onComplete?: () => void;
}

export interface WrittenInHandle {
	readonly el: HTMLElement;
	readonly complete: () => void;
	readonly skip: () => void;
	readonly update: (text: string, complete?: boolean) => void;
	readonly isRevealing: () => boolean;
	readonly getShownText: () => string;
	readonly dispose: () => void;
}

function advanceCodePoints(text: string, from: number, count: number): number {
	let idx = from;
	let stepped = 0;
	while (idx < text.length && stepped < count) {
		const cp = text.codePointAt(idx);
		idx += cp !== undefined && cp > 0xffff ? 2 : 1;
		stepped++;
	}
	return idx;
}

function createDefaultScheduler(intervalMs?: number): RevealScheduler {
	const useTimer = intervalMs !== undefined && intervalMs >= 0;
	if (!useTimer) {
		const raf = (globalThis as { requestAnimationFrame?: (cb: FrameRequestCallback) => number }).requestAnimationFrame;
		const caf = (globalThis as { cancelAnimationFrame?: (id: number) => void }).cancelAnimationFrame;
		if (typeof raf === "function" && typeof caf === "function") {
			return (cb) => {
				const handle = raf(() => cb());
				return () => caf(handle);
			};
		}
	}
	const delay = Math.max(0, intervalMs ?? 16);
	return (cb) => {
		const handle = setTimeout(cb, delay);
		return () => clearTimeout(handle);
	};
}

function isInteractiveTarget(target: EventTarget | null): boolean {
	if (!target || typeof target !== "object") return false;
	const el = target as { tagName?: string; closest?: (sel: string) => unknown };
	const tag = el.tagName?.toUpperCase();
	if (tag === "A" || tag === "BUTTON" || tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT") {
		return true;
	}
	if (typeof el.closest === "function") {
		return Boolean(el.closest("a,button,input,textarea,select"));
	}
	return false;
}

export function mountWrittenIn(opts: WrittenInOptions): WrittenInHandle {
	const el = document.createElement("div");
	el.className = "pg-tr-reveal";
	el.dataset.revealId = opts.id;

	const chunkSize = Math.max(1, Math.floor(opts.chunkSize ?? 3));
	const schedule = opts.schedule ?? createDefaultScheduler(opts.intervalMs);
	const skipOnUser = opts.skipOnUser !== false;

	const isTextContent = opts.text !== undefined || opts.content?.nodeType === 3;
	let targetText = opts.text !== undefined ? opts.text : isTextContent ? (opts.content?.textContent ?? "") : "";
	let cursor = opts.complete ? targetText.length : 0;
	let revealing = !opts.complete;
	let disposed = false;
	let cancelPending: (() => void) | null = null;

	const textTarget: Node | null =
		opts.text !== undefined
			? (() => {
					const span = document.createElement("span");
					span.className = "pg-tr-reveal-text";
					span.dataset.revealText = "";
					el.appendChild(span);
					if (opts.content) el.appendChild(opts.content);
					return span;
				})()
			: opts.content
				? (() => {
						el.appendChild(opts.content);
						return opts.content.nodeType === 3 ? opts.content : null;
					})()
				: null;

	const stopSchedule = () => {
		if (cancelPending) {
			const cancel = cancelPending;
			cancelPending = null;
			cancel();
		}
	};

	const renderText = () => {
		if (!textTarget) return;
		textTarget.textContent = targetText.slice(0, cursor);
		el.dataset.revealProgress = `${cursor}/${targetText.length}`;
	};

	const syncRevealingAttr = (active: boolean) => {
		revealing = active;
		el.dataset.revealing = active ? "true" : "false";
		opts.reveals.writing(opts.id, active);
	};

	const finish = () => {
		if (disposed) return;
		stopSchedule();
		cursor = targetText.length;
		renderText();
		const wasRevealing = revealing;
		syncRevealingAttr(false);
		if (wasRevealing) opts.onComplete?.();
	};

	const tick = () => {
		cancelPending = null;
		if (disposed || !revealing) return;
		if (cursor >= targetText.length) {
			finish();
			return;
		}
		cursor = advanceCodePoints(targetText, cursor, chunkSize);
		renderText();
		if (cursor >= targetText.length) {
			finish();
			return;
		}
		cancelPending = schedule(tick);
	};

	const startStepping = () => {
		if (disposed || cancelPending !== null) return;
		if (!isTextContent) return;
		if (cursor >= targetText.length) {
			finish();
			return;
		}
		cancelPending = schedule(tick);
	};

	const onUserClick = (ev: Event) => {
		if (!revealing || disposed) return;
		if (isInteractiveTarget(ev.target)) return;
		finish();
	};

	const onUserKeyDown = (ev: Event) => {
		if (!revealing || disposed) return;
		const key = (ev as KeyboardEvent).key;
		if (key === "Escape" || key === "Enter" || key === " ") {
			finish();
		}
	};

	if (skipOnUser) {
		el.addEventListener("click", onUserClick);
		el.addEventListener("keydown", onUserKeyDown);
	}

	renderText();
	syncRevealingAttr(!opts.complete);
	if (!opts.complete) {
		if (isTextContent && targetText.length > 0) {
			startStepping();
		}
	}

	return {
		el,
		complete: finish,
		skip: finish,
		update(nextText, isComplete = false) {
			if (disposed) return;
			const prevTarget = targetText;
			targetText = nextText;
			if (!nextText.startsWith(prevTarget.slice(0, cursor))) {
				cursor = Math.min(cursor, targetText.length);
			}
			if (isComplete) {
				finish();
				return;
			}
			if (cursor < targetText.length) {
				renderText();
				syncRevealingAttr(true);
				startStepping();
			} else {
				renderText();
				syncRevealingAttr(false);
			}
		},
		isRevealing: () => revealing,
		getShownText: () => (textTarget ? (textTarget.textContent ?? "") : targetText),
		dispose() {
			if (disposed) return;
			disposed = true;
			stopSchedule();
			if (skipOnUser) {
				el.removeEventListener("click", onUserClick);
				el.removeEventListener("keydown", onUserKeyDown);
			}
			revealing = false;
			opts.reveals.writing(opts.id, false);
		},
	};
}
