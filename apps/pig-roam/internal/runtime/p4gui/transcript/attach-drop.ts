// Port of apps/p4/plugins/transcript/attach-drop.tsx
// File drag-and-drop zone wrapping the session view with a dashed scrim overlay.

import { msg } from "./types.ts";

export interface AttachDropHandle {
	readonly el: HTMLElement;
	readonly isOver: () => boolean;
}

export function createAttachDropZone(opts: {
	readonly content: Node;
	readonly getAttach: () => ((files: File[]) => void) | undefined;
}): AttachDropHandle {
	const zone = document.createElement("div");
	zone.className = "pg-tr-drop-zone";
	zone.dataset.attachDrop = "";

	const scrim = document.createElement("div");
	scrim.className = "pg-tr-drop-scrim";
	scrim.dataset.attachDropScrim = "";
	scrim.setAttribute("aria-hidden", "true");

	const outline = document.createElement("div");
	outline.className = "pg-tr-drop-outline";
	const icon = document.createElement("span");
	icon.textContent = "↑";
	const label = document.createElement("span");
	label.textContent = msg.dropFiles;
	outline.append(icon, label);
	scrim.appendChild(outline);

	let over = false;
	const setOver = (next: boolean) => {
		over = next;
		if (next) scrim.dataset.shown = "true";
		else delete scrim.dataset.shown;
	};

	const hasFiles = (ev: Event): boolean => {
		const dt = (ev as DragEvent).dataTransfer;
		if (!dt || !opts.getAttach()) return false;
		const types = dt.types;
		if (!types) return false;
		return Array.from(types).includes("Files");
	};

	zone.addEventListener("dragover", (ev) => {
		if (!hasFiles(ev)) return;
		ev.preventDefault();
		const dt = (ev as DragEvent).dataTransfer;
		if (dt) dt.dropEffect = "copy";
		setOver(true);
	});

	zone.addEventListener("dragleave", (ev) => {
		const related = (ev as MouseEvent).relatedTarget as Node | null;
		if (related && zone.contains && zone.contains(related)) return;
		setOver(false);
	});

	zone.addEventListener("drop", (ev) => {
		setOver(false);
		if (ev.defaultPrevented || !hasFiles(ev)) return;
		ev.preventDefault();
		const dt = (ev as DragEvent).dataTransfer;
		const attach = opts.getAttach();
		if (attach && dt?.files) {
			attach(Array.from(dt.files));
		}
	});

	zone.append(opts.content, scrim);

	return {
		el: zone,
		isOver: () => over,
	};
}
