// SPDX-License-Identifier: MIT

const PATHS = {
	copy: "M9 9h11v11H9zM5 15H4V4h11v1",
	check: "M20 6 9 17l-5-5",
	quote: "M9 14 4 9l5-5M4 9h11a5 5 0 0 1 5 5v5",
	add: "M12 5v14M5 12h14",
	send: "M12 19V5m-6 6 6-6 6 6",
	end: "M12 5v14m-6-6 6 6 6-6",
	queue: "M4 6h16M4 12h10M4 18h7",
	stop: "M7 7h10v10H7z",
	chevron: "m9 6 6 6-6 6",
	down: "m6 9 6 6 6-6",
	command: "M3 5h18v14H3zM7 10l2.5 2L7 14M12 15h4",
	search: "M10.5 4a6.5 6.5 0 1 0 0 13 6.5 6.5 0 0 0 0-13m5 11.5L21 21",
	file: "M14 3H6v18h12V7zv4h4",
	edit: "M4 20h4L20 8l-4-4L4 16zM13.5 6.5l4 4",
	script: "m8 7-5 5 5 5m8-10 5 5-5 5",
	agent: "M5 9h14v10H5zM12 5v4M9.5 13v2M14.5 13v2M2.5 13v3M21.5 13v3",
	tool: "M14.5 6.5a4 4 0 0 1 5-3l-2.7 2.7 1 1 2.7-2.7a4 4 0 0 1-5.3 5.2L7 18a2 2 0 0 1-3-3l8.300-8.200a4 4 0 0 1 2.200-.300",
	thought: "m11 5 1.700 4.800L17.500 11.500l-4.800 1.700L11 18l-1.700-4.800L4.500 11.500l4.800-1.700zM18.500 3v4M16.500 5h4M18.500 17v4M16.500 19h4",
	note: "M4 4h16v13H8l-4 4z",
	close: "M6 6l12 12M18 6 6 18",
	stopped: "M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18M9.500 9.500h5v5h-5z",
	alert: "M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18M12 7.500v5M12 16v.1",
} as const;

export type IconName = keyof typeof PATHS;

export function createIcon(name: IconName): SVGSVGElement {
	const ns = "http://www.w3.org/2000/svg";
	const svg = document.createElementNS(ns, "svg");
	for (const [key, value] of Object.entries({
		class: "pg-tr-icon", viewBox: "0 0 24 24", width: "16", height: "16", fill: "none", stroke: "currentColor",
		"stroke-width": "1.75", "stroke-linecap": "round", "stroke-linejoin": "round", "aria-hidden": "true",
	})) svg.setAttribute(key, value);
	const path = document.createElementNS(ns, "path");
	path.setAttribute("d", PATHS[name]);
	svg.appendChild(path);
	return svg;
}

/** Shows an icon in a button, its label for assistive technology and as the tooltip. */
export function setIcon(button: HTMLButtonElement, name: IconName, label: string): void {
	button.classList.add("pg-tr-icon-btn");
	button.setAttribute("aria-label", label);
	button.title = label;
	button.replaceChildren(createIcon(name));
}
