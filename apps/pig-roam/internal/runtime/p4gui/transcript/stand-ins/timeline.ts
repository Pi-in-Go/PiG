// Port of apps/p4/plugins/transcript/stand-ins/timeline.tsx
// Accessible multi-open accordion timeline for the Steps view.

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
	readonly defaultOpen?: boolean;
	readonly panelContent: Node;
}

export interface TimelineItemHandle {
	readonly el: HTMLElement;
	readonly trigger: HTMLButtonElement;
	readonly panel: HTMLElement;
	readonly isOpen: () => boolean;
	readonly setOpen: (open: boolean) => void;
}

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
				if (ev.key === "ArrowDown" && idx >= 0 && idx < items.length - 1) {
					ev.preventDefault();
					items[idx + 1]?.trigger.focus();
				} else if (ev.key === "ArrowUp" && idx > 0) {
					ev.preventDefault();
					items[idx - 1]?.trigger.focus();
				}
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
	el.dataset.status = opts.status;

	const header = document.createElement("div");
	header.className = "pg-tr-tl-header";

	const iconWrap = document.createElement("span");
	iconWrap.className = "pg-tr-tl-icon";
	iconWrap.setAttribute("aria-hidden", "true");
	iconWrap.appendChild(opts.icon);

	let open = Boolean(opts.defaultOpen);
	const panelId = `pg-tr-tl-panel-${opts.id}`;

	const trigger = document.createElement("button");
	trigger.type = "button";
	trigger.className = "pg-tr-tl-trigger";
	trigger.setAttribute("aria-expanded", open ? "true" : "false");
	trigger.setAttribute("aria-controls", panelId);

	const words = document.createElement("span");
	words.className = "pg-tr-tl-words";
	const title = document.createElement("span");
	title.className = "pg-tr-tl-title";
	title.appendChild(opts.title);
	words.appendChild(title);

	if (opts.description) {
		const desc = document.createElement("span");
		desc.className = "pg-tr-tl-desc";
		desc.textContent = opts.description;
		words.appendChild(desc);
	}

	const chevron = document.createElement("span");
	chevron.setAttribute("aria-hidden", "true");
	chevron.textContent = open ? "▾" : "▸";
	trigger.append(words, chevron);

	header.append(iconWrap, trigger);

	const panel = document.createElement("div");
	panel.id = panelId;
	panel.className = "pg-tr-tl-panel";
	panel.hidden = !open;
	panel.appendChild(opts.panelContent);

	const setOpen = (next: boolean) => {
		open = next;
		trigger.setAttribute("aria-expanded", open ? "true" : "false");
		chevron.textContent = open ? "▾" : "▸";
		panel.hidden = !open;
		onToggle?.(open);
	};

	trigger.addEventListener("click", () => setOpen(!open));

	el.append(header, panel);
	return {
		el,
		trigger,
		panel,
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
