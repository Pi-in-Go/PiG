// Port of apps/p4/plugins/transcript/rows/marker-row.tsx
// Renders context/run boundary markers: compaction/compacted, handoff, reset, branch, retry, error, stopped, and custom.

import { createIcon } from "../icon.ts";
import { type MarkerKind, type MarkerOptions, msg } from "../types.ts";

const MARKER_GLYPHS: Partial<Record<MarkerKind, string>> = {
	compacted: "⇄",
	compaction: "⇄",
	handoff: "↗",
	reset: "↺",
	branch: "⑂",
	retry: "↻",
	error: "⚠",
	custom: "•",
};

const START_PLACEMENTS = new Set<MarkerKind>(["stopped", "retry", "error"]);

function defaultMarkerText(marks: MarkerKind, active: boolean, opts?: MarkerOptions): string {
	if (opts?.label) return opts.label;
	switch (marks) {
		case "compacted":
		case "compaction":
			return active ? msg.compacting : msg.compacted;
		case "handoff":
			return msg.handoff;
		case "reset":
			return msg.reset;
		case "branch":
			return msg.branch;
		case "retry":
			if (opts?.attempt !== undefined) {
				return opts.maxAttempts !== undefined
					? `Retrying (attempt ${opts.attempt}/${opts.maxAttempts})…`
					: `Retrying (attempt ${opts.attempt})…`;
			}
			return msg.retrying;
		case "error":
			return msg.markerError;
		case "stopped":
			return msg.stopped;
		case "custom":
			return msg.customMarker;
	}
}

function markerSemantic(marks: MarkerKind, opts?: MarkerOptions): "info" | "warning" | "negative" | undefined {
	if (opts?.semantic) return opts.semantic;
	if (marks === "retry") return "warning";
	if (marks === "error") return "negative";
	return undefined;
}

export function renderMarkerRow(marks: MarkerKind, active = false, opts?: MarkerOptions): HTMLElement {
	const root = document.createElement("div");
	root.className = "pg-tr-marker";
	root.dataset.transcriptMarker = marks;
	root.dataset.placement = START_PLACEMENTS.has(marks) ? "start" : "center";
	root.dataset.active = active ? "true" : "false";

	const semantic = markerSemantic(marks, opts);
	if (semantic) root.dataset.semantic = semantic;

	const role = marks === "error" ? "alert" : active || marks === "retry" ? "status" : "separator";
	root.setAttribute("role", role);

	const label = document.createElement("span");
	label.className = "pg-tr-marker-label";
	let icon: Element;
	if (marks === "stopped") icon = createIcon("stopped");
	else {
		icon = document.createElement("span");
		icon.setAttribute("aria-hidden", "true");
		icon.textContent = MARKER_GLYPHS[marks] ?? "•";
	}
	const text = document.createElement("span");
	text.dataset.markerText = "";
	text.textContent = defaultMarkerText(marks, active, opts);
	label.appendChild(icon);

	const canOpen =
		!active &&
		(marks === "compacted" || marks === "compaction" || marks === "handoff") &&
		typeof opts?.onOpen === "function";

	if (canOpen && opts?.onOpen) {
		const kind = marks === "handoff" ? "handoff" : "compaction";
		const btn = document.createElement("button");
		btn.type = "button";
		btn.className = "pg-tr-marker-press";
		btn.dataset.markerOpen = kind;
		btn.setAttribute("aria-label", kind === "handoff" ? msg.viewNoteLabel : msg.viewSummaryLabel);
		btn.appendChild(text);
		const chevron = document.createElement("span");
		chevron.className = "pg-tr-marker-chevron";
		chevron.setAttribute("aria-hidden", "true");
		chevron.textContent = " ›";
		btn.appendChild(chevron);
		btn.addEventListener("click", () => {
			opts.onOpen?.(
				{
					kind,
					entryId: opts.entryId,
					text: opts.summary,
				},
				btn,
			);
		});
		label.appendChild(btn);
	} else {
		label.appendChild(text);
	}

	if (opts?.detail) {
		const detail = document.createElement("span");
		detail.className = "pg-tr-marker-detail";
		detail.dataset.markerDetail = "";
		detail.textContent = opts.detail;
		label.appendChild(detail);
	}

	root.appendChild(label);
	return root;
}
