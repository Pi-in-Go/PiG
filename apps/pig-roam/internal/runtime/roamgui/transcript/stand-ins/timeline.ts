// Port of apps/p4/plugins/transcript/stand-ins/timeline.tsx
// Accessible multi-open accordion timeline for the Steps view.

import { createIcon } from "../icon.ts";

export type TimelineStatus = "done" | "running" | "failed";

export interface TimelineRootHandle {
	readonly el: HTMLElement;
	readonly addItem: (item: TimelineItemOptions) => TimelineItemHandle;
	readonly getOpenIds: () => string[];
}

export interface TimelineItemOptions {
	readonly id: string;
	readonly status: TimelineStatus;
	readonly icon: Node;
	readonly title: Node;
	readonly description?: string;
	/** What stays at the end of the title's line: how it failed, how long it took. */
	readonly end?: Node;
	readonly defaultOpen?: boolean;
	readonly panelContent: Node;
}

export interface TimelineItemHandle {
	readonly el: HTMLElement;
	/** Replaces what the item shows; whether it is open stays as it is. */
	readonly update: (item: Omit<TimelineItemOptions, "id" | "defaultOpen">) => void;
	readonly trigger: HTMLButtonElement;
	readonly panel: HTMLElement;
	readonly isOpen: () => boolean;
	readonly setOpen: (open: boolean) => void;
}

let nextItemId = 0;

export function createTimelineRoot(): TimelineRootHandle {
	const root = document.createElement("div");
	root.className = "pg-tr-timeline";
	root.dataset.timelineRoot = "";
	const openIds = new Set<string>();
	const items: TimelineItemHandle[] = [];

	return {
		el: root,
		getOpenIds() {
			return [...openIds];
		},
		addItem(opts) {
			const item = createTimelineItem(opts, (isOpen) => {
				if (isOpen) openIds.add(opts.id);
				else openIds.delete(opts.id);
			});
			if (opts.defaultOpen) openIds.add(opts.id);
			items.push(item);
			item.trigger.addEventListener("keydown", (ev) => {
				const idx = items.indexOf(item);
				let next: number;
				switch (ev.key) {
					case "ArrowDown": next = (idx + 1) % items.length; break;
					case "ArrowUp": next = (idx + items.length - 1) % items.length; break;
					case "Home": next = 0; break;
					case "End": next = items.length - 1; break;
					default: return;
				}
				ev.preventDefault();
				items[next]!.trigger.focus();
			});
			root.appendChild(item.el);
			return item;
		},
	};
}

export function createTimelineItem(
	opts: TimelineItemOptions,
	onToggle?: (open: boolean) => void,
): TimelineItemHandle {
	const el = document.createElement("div");
	el.className = "pg-tr-tl-item";
	el.dataset.timelineItem = opts.id;

	const header = document.createElement("div");
	header.className = "pg-tr-tl-header";

	const iconWrap = document.createElement("span");
	iconWrap.className = "pg-tr-tl-icon";
	iconWrap.setAttribute("aria-hidden", "true");

	let open = Boolean(opts.defaultOpen);
	// A call can appear in multiple panes and its ID need not be a valid IDREF.
	const id = ++nextItemId;
	const panelId = `pg-tr-tl-panel-${id}`;

	const trigger = document.createElement("button");
	trigger.type = "button";
	trigger.className = "pg-tr-tl-trigger";
	trigger.id = `pg-tr-tl-trigger-${id}`;
	trigger.setAttribute("aria-expanded", open ? "true" : "false");
	trigger.setAttribute("aria-controls", panelId);

	const words = document.createElement("span");
	words.className = "pg-tr-tl-words";
	const title = document.createElement("span");
	title.className = "pg-tr-tl-title";
	words.appendChild(title);
	const desc = document.createElement("span");
	desc.className = "pg-tr-tl-desc";

	const chevron = document.createElement("span");
	chevron.className = "pg-tr-tl-chevron";
	chevron.append(createIcon("down"));
	const end = document.createElement("span");
	end.className = "pg-tr-tl-end";
	trigger.append(words, end, chevron);

	header.append(iconWrap, trigger);

	const panel = document.createElement("div");
	panel.id = panelId;
	panel.setAttribute("role", "region");
	panel.setAttribute("aria-labelledby", trigger.id);
	panel.className = "pg-tr-tl-panel";
	panel.hidden = !open;

	const update: TimelineItemHandle["update"] = (item) => {
		el.dataset.status = item.status;
		iconWrap.replaceChildren(item.icon);
		title.replaceChildren(item.title);
		if (item.description) {
			desc.textContent = item.description;
			words.appendChild(desc);
		} else {
			desc.remove();
		}
		end.replaceChildren(...(item.end ? [item.end] : []));
		if (panel.childNodes[0] !== item.panelContent) panel.replaceChildren(item.panelContent);
	};
	update(opts);

	const setOpen = (next: boolean) => {
		if (open === next) return;
		open = next;
		trigger.setAttribute("aria-expanded", open ? "true" : "false");
		panel.hidden = !open;
		onToggle?.(open);
	};

	trigger.addEventListener("click", () => setOpen(!open));

	el.append(header, panel);
	return {
		el,
		trigger,
		panel,
		update,
		isOpen: () => open,
		setOpen,
	};
}

export function createTimelineSection(label: string, content: Node): HTMLElement {
	const sec = document.createElement("section");
	sec.className = "pg-tr-tl-section";
	const lbl = document.createElement("span");
	lbl.className = "pg-tr-tl-label";
	lbl.textContent = label;
	sec.append(lbl, content);
	return sec;
}
