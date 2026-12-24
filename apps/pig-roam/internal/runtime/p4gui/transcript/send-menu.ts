// Port of apps/p4/plugins/transcript/send-menu.tsx
// Send button paired with a Steer/Queue context menu (right-click, menu button, or keyboard).

import { setIcon } from "./icon.ts";
import { msg, type WhenBusy } from "./types.ts";

export interface SendMenuHandle {
	readonly el: HTMLElement;
	readonly sendBtn: HTMLButtonElement;
	readonly setDisabled: (disabled: boolean) => void;
	readonly setMode: (mode: WhenBusy) => void;
	readonly getMode: () => WhenBusy;
	readonly openMenu: () => void;
	readonly closeMenu: () => void;
}

export function createSendMenu(opts: {
	readonly initialMode?: WhenBusy;
	readonly disabled?: boolean;
	readonly onSendAs: (mode: WhenBusy) => void;
	readonly onFocusComposer?: () => void;
}): SendMenuHandle {
	const wrap = document.createElement("div");
	wrap.className = "pg-tr-menu-wrap";

	let mode: WhenBusy = opts.initialMode ?? "steer";
	let disabled = Boolean(opts.disabled);
	let menuOpen = false;

	const sendBtn = document.createElement("button");
	sendBtn.type = "button";
	sendBtn.className = "pg-tr-btn pg-tr-btn-primary";
	sendBtn.dataset.composerSend = "";
	sendBtn.disabled = disabled;

	const toggleBtn = document.createElement("button");
	toggleBtn.type = "button";
	toggleBtn.className = "pg-tr-btn";
	toggleBtn.dataset.composerSendMenuToggle = "";
	toggleBtn.setAttribute("aria-label", "Send mode");
	toggleBtn.setAttribute("aria-haspopup", "menu");
	toggleBtn.setAttribute("aria-expanded", "false");
	toggleBtn.textContent = "▾";
	toggleBtn.disabled = disabled;

	const popup = document.createElement("div");
	popup.className = "pg-tr-menu-popup";
	popup.dataset.composerSendMenu = "";
	popup.setAttribute("role", "menu");
	popup.hidden = true;

	const makeItem = (itemMode: WhenBusy, label: string, shortcut: string) => {
		const item = document.createElement("button");
		item.type = "button";
		item.className = "pg-tr-menu-item";
		item.setAttribute("role", "menuitem");
		item.dataset.composerSendAs = itemMode;
		const nameSpan = document.createElement("span");
		nameSpan.textContent = label;
		const keySpan = document.createElement("kbd");
		keySpan.textContent = shortcut;
		item.append(nameSpan, keySpan);
		item.addEventListener("click", () => {
			mode = itemMode;
			syncUI();
			closeMenu();
			opts.onSendAs(itemMode);
			opts.onFocusComposer?.();
		});
		return item;
	};

	const steerItem = makeItem("steer", msg.steer, "Enter");
	const queueItem = makeItem("followUp", msg.queue, "Alt+Enter");
	popup.append(steerItem, queueItem);

	const syncUI = () => {
		if (sendBtn.dataset.sendMode !== mode) {
			setIcon(sendBtn, mode === "followUp" ? "queue" : "send", mode === "followUp" ? msg.queue : msg.send);
		}
		sendBtn.dataset.sendMode = mode;
		sendBtn.disabled = disabled;
		toggleBtn.disabled = disabled;
		popup.hidden = !menuOpen;
		toggleBtn.setAttribute("aria-expanded", menuOpen ? "true" : "false");
	};

	const openMenu = () => {
		if (disabled) return;
		menuOpen = true;
		syncUI();
	};

	const closeMenu = () => {
		menuOpen = false;
		syncUI();
	};

	sendBtn.addEventListener("click", () => {
		if (disabled || menuOpen) return;
		opts.onSendAs(mode);
	});

	sendBtn.addEventListener("contextmenu", (ev) => {
		if (disabled) return;
		ev.preventDefault();
		openMenu();
	});

	toggleBtn.addEventListener("click", () => {
		if (disabled) return;
		menuOpen = !menuOpen;
		syncUI();
	});

	wrap.addEventListener("keydown", (ev) => {
		if (ev.key === "Escape" && menuOpen) {
			ev.preventDefault();
			ev.stopPropagation();
			closeMenu();
			sendBtn.focus();
		}
	});

	syncUI();
	wrap.append(sendBtn, toggleBtn, popup);

	return {
		el: wrap,
		sendBtn,
		setDisabled(next) {
			disabled = next;
			if (next) menuOpen = false;
			syncUI();
		},
		setMode(next) {
			mode = next;
			syncUI();
		},
		getMode: () => mode,
		openMenu,
		closeMenu,
	};
}
