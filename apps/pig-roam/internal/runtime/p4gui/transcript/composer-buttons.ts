// Port of apps/p4/plugins/transcript/composer-buttons.tsx
// Renders composer extension buttons for `controls` or `footer`, collapsing extras into a More popover on narrow screens.

import { type ComposerButtonProps, type ComposerPartButton, msg } from "./types.ts";

const PHONE_BUTTONS = 2;

export function createComposerButtons(opts: {
	readonly slot: "controls" | "footer";
	readonly buttons: readonly ComposerPartButton[];
	readonly where: string;
	readonly narrow?: boolean;
	readonly insert: (value: string) => void;
	readonly focus: () => void;
}): HTMLElement {
	const wrap = document.createElement("div");
	wrap.className = "pg-tr-composer-controls";
	wrap.dataset.composerButtonsSlot = opts.slot;

	const filtered = opts.buttons.filter((b) => b.slot === opts.slot);
	if (filtered.length === 0) return wrap;

	const buttonProps: ComposerButtonProps = {
		where: opts.where,
		insert: opts.insert,
		focus: opts.focus,
	};

	const keepFocus = (ev: Event) => {
		const target = ev.target as HTMLElement | null;
		if (target?.closest && target.closest("input, textarea, [contenteditable]")) return;
		ev.preventDefault();
	};

	const shown = opts.narrow ? filtered.slice(0, PHONE_BUTTONS) : filtered;
	const more = filtered.slice(shown.length);

	for (const part of shown) {
		const slotEl = document.createElement("span");
		slotEl.dataset.composerPart = part.part;
		slotEl.addEventListener("mousedown", keepFocus);
		part.render(slotEl, buttonProps);
		wrap.appendChild(slotEl);
	}

	if (more.length > 0) {
		const moreWrap = document.createElement("div");
		moreWrap.className = "pg-tr-menu-wrap";
		const moreBtn = document.createElement("button");
		moreBtn.type = "button";
		moreBtn.className = "pg-tr-btn";
		moreBtn.dataset.composerMore = "";
		moreBtn.setAttribute("aria-label", msg.more);
		moreBtn.setAttribute("aria-expanded", "false");
		moreBtn.textContent = "⋯";
		moreBtn.addEventListener("mousedown", keepFocus);

		const popup = document.createElement("div");
		popup.className = "pg-tr-menu-popup";
		popup.dataset.composerMorePopup = "";
		popup.setAttribute("role", "menu");
		popup.hidden = true;

		let open = false;
		const setOpen = (next: boolean) => {
			open = next;
			popup.hidden = !open;
			moreBtn.setAttribute("aria-expanded", open ? "true" : "false");
		};

		moreBtn.addEventListener("click", () => setOpen(!open));

		for (const part of more) {
			const row = document.createElement("div");
			row.className = "pg-tr-menu-item";
			row.dataset.composerMorePart = part.part;
			row.addEventListener("mousedown", keepFocus);
			row.addEventListener("click", () => setOpen(false));
			part.render(row, buttonProps);
			popup.appendChild(row);
		}

		moreWrap.addEventListener("keydown", (ev) => {
			if (ev.key !== "Escape" || !open) return;
			ev.preventDefault();
			ev.stopPropagation();
			setOpen(false);
			moreBtn.focus();
		});
		moreWrap.append(moreBtn, popup);
		wrap.appendChild(moreWrap);
	}

	return wrap;
}
