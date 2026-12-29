// Port of apps/p4/plugins/transcript/detail-picker.tsx
// Accessible selector for transcript detail levels (1: Answers only .. 4: Every step).

import { DETAIL_LEVELS, type DetailLevel, detailLevelLabel, msg } from "./types.ts";

export interface DetailPickerOptions {
	readonly value: DetailLevel;
	readonly onChange: (next: DetailLevel) => void | Promise<void>;
	readonly disabled?: boolean;
}

export interface DetailPickerHandle {
	readonly el: HTMLElement;
	readonly getValue: () => DetailLevel;
	readonly setValue: (next: DetailLevel) => void;
	readonly setError: (message: string | null) => void;
}

export function createDetailPicker(opts: DetailPickerOptions): DetailPickerHandle {
	const root = document.createElement("div");
	root.className = "pg-tr-detail-picker";
	let current: DetailLevel = opts.value;
	let pending = Boolean(opts.disabled);
	let open = false;

	const trigger = document.createElement("button");
	trigger.type = "button";
	trigger.className = "pg-tr-btn";
	trigger.dataset.preferenceChoice = "transcript.detail";
	trigger.setAttribute("aria-label", msg.detail);
	trigger.setAttribute("aria-haspopup", "listbox");
	trigger.setAttribute("aria-expanded", "false");
	trigger.disabled = pending;

	const list = document.createElement("div");
	list.className = "pg-tr-detail-list";
	list.dataset.preferencePopup = "transcript.detail";
	list.setAttribute("role", "listbox");
	list.hidden = true;

	const errorLine = document.createElement("div");
	errorLine.className = "pg-tr-error-line";
	errorLine.setAttribute("role", "alert");
	errorLine.hidden = true;

	const optionEls: HTMLButtonElement[] = [];

	const syncUI = () => {
		trigger.textContent = `${detailLevelLabel(current)} ▾`;
		trigger.disabled = pending;
		trigger.setAttribute("aria-expanded", open ? "true" : "false");
		list.hidden = !open;
		for (let i = 0; i < optionEls.length; i++) {
			const lvl = DETAIL_LEVELS[i]!;
			optionEls[i]!.setAttribute("aria-selected", lvl === current ? "true" : "false");
			optionEls[i]!.disabled = pending;
		}
	};

	const setError = (message: string | null) => {
		if (!message) {
			errorLine.textContent = "";
			errorLine.hidden = true;
		} else {
			errorLine.textContent = message;
			errorLine.hidden = false;
		}
	};

	const selectLevel = async (next: DetailLevel) => {
		open = false;
		if (next === current) {
			syncUI();
			return;
		}
		const prev = current;
		current = next;
		pending = true;
		setError(null);
		syncUI();
		try {
			await opts.onChange(next);
		} catch (err) {
			current = prev;
			setError(err instanceof Error ? err.message : String(err));
		} finally {
			pending = false;
			syncUI();
			trigger.focus();
		}
	};

	for (const level of DETAIL_LEVELS) {
		const opt = document.createElement("button");
		opt.type = "button";
		opt.className = "pg-tr-detail-option";
		opt.setAttribute("role", "option");
		opt.dataset.preferenceOption = String(level);
		opt.textContent = `${level} · ${detailLevelLabel(level)}`;
		opt.addEventListener("click", () => {
			void selectLevel(level);
		});
		optionEls.push(opt);
		list.appendChild(opt);
	}

	trigger.addEventListener("click", () => {
		if (pending) return;
		open = !open;
		syncUI();
	});

	trigger.addEventListener("keydown", (ev) => {
		if (ev.key === "Escape" && open) {
			open = false;
			syncUI();
		} else if (ev.key === "ArrowDown" && !open) {
			ev.preventDefault();
			open = true;
			syncUI();
			optionEls[0]?.focus();
		}
	});

	list.addEventListener("keydown", (ev) => {
		if (ev.key === "Escape") {
			open = false;
			syncUI();
			trigger.focus();
		}
	});

	syncUI();
	root.append(trigger, list, errorLine);

	return {
		el: root,
		getValue: () => current,
		setValue(next) {
			current = next;
			syncUI();
		},
		setError,
	};
}
