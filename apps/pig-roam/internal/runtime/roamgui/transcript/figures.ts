// Port of apps/p4/plugins/transcript/figures.tsx
// Displays context meter, cache hit rate (CH), and conversation cost with accessible detail popovers.
// Uses native <meter> and CSS data-pct flex-grow buckets (zero inline style attributes).

import { sameData } from "./live.ts";
import {
	formatCostFigure,
	formatExactDollars,
	formatPercent,
	formatTokens,
	msg,
	pctBucket,
	type Usage,
	type UsageLedger,
} from "./types.ts";

export interface FiguresSnapshot {
	readonly context: number | undefined;
	readonly contextWindow: number | null;
	readonly last?: Usage;
	readonly lastCostUnavailable?: boolean;
	readonly spent?: Usage;
	/** Part of the cost is known only as a total, so the kinds of token would not add up to it. */
	readonly costUnpriced?: boolean;
	readonly loading?: boolean;
	readonly narrow?: boolean;
}

export function contextSemanticClass(share: number | undefined): "pg-tr-ctx-neutral" | "pg-tr-ctx-warning" | "pg-tr-ctx-negative" {
	if (share === undefined || share < 0.8) return "pg-tr-ctx-neutral";
	if (share < 0.95) return "pg-tr-ctx-warning";
	return "pg-tr-ctx-negative";
}

export function promptOf(usage: Usage): number {
	return usage.input + usage.cacheRead + usage.cacheWrite;
}

export function cacheHitRate(usage: Usage): number | undefined {
	const prompt = promptOf(usage);
	return prompt === 0 ? undefined : usage.cacheRead / prompt;
}

export function sumUsageLedger(ledger?: UsageLedger): Usage | undefined {
	if (!ledger) return undefined;
	const buckets = [...Object.values(ledger.models), ...Object.values(ledger.tools)];
	if (buckets.length === 0) return undefined;
	let input = 0;
	let output = 0;
	let cacheRead = 0;
	let cacheWrite = 0;
	let costInput = 0;
	let costOutput = 0;
	let costRead = 0;
	let costWrite = 0;
	let costTotal = 0;
	for (const u of buckets) {
		input += u.input;
		output += u.output;
		cacheRead += u.cacheRead;
		cacheWrite += u.cacheWrite;
		costInput += u.cost.input;
		costOutput += u.cost.output;
		costRead += u.cost.cacheRead;
		costWrite += u.cost.cacheWrite;
		costTotal += u.cost.total;
	}
	return {
		input,
		output,
		cacheRead,
		cacheWrite,
		cost: {
			input: costInput,
			output: costOutput,
			cacheRead: costRead,
			cacheWrite: costWrite,
			total: costTotal,
		},
	};
}

export interface ConversationFiguresHandle {
	readonly el: HTMLElement;
	readonly update: (snap: FiguresSnapshot) => void;
	readonly closeAll: () => void;
}

interface BarPart {
	readonly key: "used" | "read" | "written" | "input" | "output";
	readonly label: string;
	readonly value: number;
	readonly shown: string;
}

export function createConversationFigures(initial: FiguresSnapshot): ConversationFiguresHandle {
	const root = document.createElement("div");
	root.className = "pg-tr-figures";
	root.dataset.composerFigures = "";
	const closers: Array<() => void> = [];

	const closeAll = (except?: () => void) => {
		for (const fn of closers) {
			if (fn !== except) fn();
		}
	};

	const render = (snap: FiguresSnapshot) => {
		closers.length = 0;
		const { context, contextWindow, last, spent, loading, narrow } = snap;
		const rate = last ? (cacheHitRate(last) ?? null) : null;
		const cost = spent?.cost.total ?? 0;
		const share =
			context !== undefined && contextWindow !== null && contextWindow > 0
				? Math.min(context / contextWindow, 1)
				: undefined;
		const semantic = share === undefined || share < 0.8 ? "neutral" : share < 0.95 ? "warning" : "negative";
		const semanticClass = contextSemanticClass(share);

		// Context figure (neutral <80%, warning 80%..<95%, negative >=95% via semantic CSS classes)
		const meter = document.createElement("meter");
		meter.className = `pg-tr-meter ${semanticClass}`;
		meter.setAttribute("aria-hidden", "true");
		meter.setAttribute("min", "0");
		meter.setAttribute("max", "100");
		meter.setAttribute("value", String(Math.round((share ?? 0) * 100)));
		meter.dataset.semantic = semantic;

		const ctxLabel = document.createElement("span");
		if (loading) {
			ctxLabel.dataset.figureLoading = "";
			ctxLabel.textContent = "…";
		} else {
			ctxLabel.dataset.figureValue = "";
			const usedText = document.createElement("span");
			usedText.textContent = context === undefined ? msg.noFigure : formatTokens(context);
			const sizeText = document.createElement("span");
			sizeText.className = "pg-tr-ctx-size";
			sizeText.dataset.ctxSize = "";
			sizeText.textContent = msg.contextSize(contextWindow);
			if (narrow) sizeText.hidden = true;
			ctxLabel.append(usedText, sizeText);
		}

		const ctxTriggerBody = document.createElement("span");
		ctxTriggerBody.className = "pg-tr-figure-body";
		ctxTriggerBody.append(meter, ctxLabel);

		const ctxDetail = buildSection({
			title: msg.contextName,
			headline:
				share === undefined
					? context === undefined
						? msg.noFigure
						: formatTokens(context)
					: msg.contextShare(share),
			whole: contextWindow ?? context ?? 0,
			parts: [
				{
					key: "used",
					label: msg.contextUsed,
					value: context ?? 0,
					shown: context === undefined ? msg.noFigure : formatTokens(context),
				},
			],
			footLabel: msg.contextFree,
			footValue: contextWindow !== null && context !== undefined ? formatTokens(Math.max(contextWindow - context, 0)) : msg.noFigure,
			footNote: contextWindow === null ? undefined : msg.contextOf(contextWindow),
		});

		const buildCacheDetail = (heading: "title" | "part") => {
			const overallRate = spent ? cacheHitRate(spent) : undefined;
			return buildSection({
				title: msg.cacheTitle,
				headingTag: heading === "part" ? "h3" : "strong",
				headline: rate === null ? msg.noFigure : formatPercent(rate),
				whole: last ? promptOf(last) : 0,
				parts: [
					{ key: "read", label: msg.cacheRead, value: last?.cacheRead ?? 0, shown: formatTokens(last?.cacheRead ?? 0) },
					{
						key: "written",
						label: msg.cacheWritten,
						value: last?.cacheWrite ?? 0,
						shown: formatTokens(last?.cacheWrite ?? 0),
					},
					{ key: "input", label: msg.cacheMissed, value: last?.input ?? 0, shown: formatTokens(last?.input ?? 0) },
				],
				footLabel: msg.cacheConversation,
				footValue: overallRate === undefined ? msg.noFigure : formatPercent(overallRate),
			});
		};

		// Cache figure (hidden on narrow phone viewports and folded into Context popover)
		const cacheText = document.createElement("span");
		if (loading) {
			cacheText.dataset.figureLoading = "";
			cacheText.textContent = "…";
		} else {
			cacheText.dataset.figureValue = "";
			cacheText.textContent = msg.cacheFigure(rate);
		}
		const cacheFig = createFigureItem(
			"cache",
			loading ? msg.cacheName : msg.cacheFigureName(rate),
			cacheText,
			buildCacheDetail("title"),
			closers,
			closeAll,
		);
		if (narrow) cacheFig.hidden = true;
		const cacheTrigger = cacheFig.querySelector('[data-figure="cache"]') as HTMLElement | null;

		const ctxDetailsContainer = document.createElement("div");
		ctxDetailsContainer.className = "pg-tr-figure-sections";
		ctxDetailsContainer.appendChild(ctxDetail);

		const ctxFig = createFigureItem(
			"context",
			loading
				? msg.contextName
				: context === undefined
					? msg.contextName
					: msg.contextFigureName(context, contextWindow),
			ctxTriggerBody,
			ctxDetailsContainer,
			closers,
			closeAll,
			() => {
				const existing = ctxDetailsContainer.querySelector("[data-folded-cache]");
				if (existing) existing.remove();
				const cacheHidden =
					Boolean(narrow) ||
					cacheFig.hidden ||
					(typeof cacheTrigger?.checkVisibility === "function" && !cacheTrigger.checkVisibility());
				if (cacheHidden) {
					const folded = buildCacheDetail("part");
					folded.dataset.foldedCache = "";
					ctxDetailsContainer.appendChild(folded);
				}
			},
		);

		// Cost figure with cents precision below $100
		const costText = document.createElement("span");
		if (loading) {
			costText.dataset.figureLoading = "";
			costText.textContent = "…";
		} else {
			costText.dataset.figureValue = "";
			costText.textContent = formatCostFigure(cost);
		}
		const prices = spent?.cost;
		const part = (key: BarPart["key"], label: string, value = 0): BarPart => ({
			key, label, value: snap.costUnpriced ? 0 : value, shown: snap.costUnpriced ? msg.noFigure : formatExactDollars(value),
		});
		const costDetail = buildSection({
			title: msg.costTitle,
			headline: formatExactDollars(cost),
			whole: cost,
			parts: [
				part("input", msg.costInput, prices?.input),
				part("output", msg.costOutput, prices?.output),
				part("read", msg.costCacheRead, prices?.cacheRead),
				part("written", msg.costCacheWrite, prices?.cacheWrite),
			],
			footLabel: msg.costLast,
			footValue: last && !snap.lastCostUnavailable ? formatExactDollars(last.cost.total) : msg.noFigure,
		});

		const costFig = createFigureItem(
			"cost",
			loading ? msg.costName : msg.costFigureName(cost),
			costText,
			costDetail,
			closers,
			closeAll,
		);

		root.replaceChildren(ctxFig, cacheFig, costFig);
	};

	render(initial);
	let shown = initial;

	return {
		el: root,
		update(snap) {
			if (sameData(snap, shown)) return;
			shown = snap;
			// The figure whose detail is open, or that has the focus, stays so with the new numbers.
			const kindOf = (el: Element | undefined | null) => el?.closest("[data-figure-wrap]")?.getAttribute("data-figure-wrap");
			const open = kindOf(Array.from(root.querySelectorAll<HTMLElement>("[data-figure-detail]")).find((el) => !el.hidden));
			const focused = root.contains(document.activeElement) ? kindOf(document.activeElement) : undefined;
			render(snap);
			const button = (kind: string) => root.querySelector<HTMLElement>(`[data-figure="${kind}"]`);
			if (open) button(open)?.click();
			if (focused) button(focused)?.focus();
		},
		closeAll: () => closeAll(),
	};
}

function createFigureItem(
	kind: "context" | "cache" | "cost",
	ariaLabel: string,
	content: HTMLElement,
	detail: HTMLElement,
	closers: Array<() => void>,
	closeAll: (except?: () => void) => void,
	onBeforeOpen?: () => void,
): HTMLElement {
	const wrap = document.createElement("div");
	wrap.className = "pg-tr-figure-wrap";
	wrap.dataset.figureWrap = kind;

	const btn = document.createElement("button");
	btn.type = "button";
	btn.className = "pg-tr-figure-btn";
	btn.dataset.figure = kind;
	btn.setAttribute("aria-label", ariaLabel);
	btn.setAttribute("aria-expanded", "false");
	btn.appendChild(content);

	const popover = document.createElement("div");
	popover.className = "pg-tr-figure-popover";
	popover.dataset.figureDetail = kind;
	popover.setAttribute("role", "dialog");
	popover.hidden = true;
	popover.appendChild(detail);

	const close = () => {
		popover.hidden = true;
		btn.setAttribute("aria-expanded", "false");
	};
	closers.push(close);

	btn.addEventListener("click", () => {
		const willOpen = popover.hidden;
		closeAll(willOpen ? close : undefined);
		if (willOpen) onBeforeOpen?.();
		popover.hidden = !willOpen;
		btn.setAttribute("aria-expanded", willOpen ? "true" : "false");
	});
	btn.addEventListener("keydown", (ev) => {
		if (ev.key === "Escape") close();
	});
	popover.addEventListener("keydown", (ev) => {
		if (ev.key === "Escape") {
			close();
			btn.focus();
		}
	});

	wrap.append(btn, popover);
	return wrap;
}

function buildSection(opts: {
	readonly title: string;
	readonly headingTag?: "strong" | "h3";
	readonly headline: string;
	readonly whole: number;
	readonly parts: readonly BarPart[];
	readonly footLabel: string;
	readonly footValue: string;
	readonly footNote?: string;
}): HTMLElement {
	const sec = document.createElement("section");
	sec.className = "pg-tr-figure-section";
	const head = document.createElement("header");
	head.className = "pg-tr-figure-head";
	const title = document.createElement(opts.headingTag ?? "strong");
	title.className = opts.headingTag === "h3" ? "pg-tr-figure-heading" : "pg-tr-figure-title";
	title.textContent = opts.title;
	const headline = document.createElement("span");
	headline.className = "pg-tr-figure-headline";
	headline.dataset.figureHeadline = "";
	headline.textContent = opts.headline;
	head.append(title, headline);

	const bar = document.createElement("div");
	bar.className = "pg-tr-bar";
	bar.setAttribute("aria-hidden", "true");
	if (opts.whole > 0) {
		for (const part of opts.parts) {
			if (part.value <= 0) continue;
			const seg = document.createElement("span");
			seg.className = "pg-tr-bar-part";
			seg.dataset.part = part.key;
			seg.dataset.pct = pctBucket(part.value / opts.whole);
			bar.appendChild(seg);
		}
	}

	const dl = document.createElement("dl");
	dl.className = "pg-tr-dl";
	for (const part of opts.parts) {
		const row = document.createElement("div");
		row.className = "pg-tr-dl-row";
		row.dataset.part = part.key;
		const dt = document.createElement("dt");
		dt.textContent = part.label;
		const dd = document.createElement("dd");
		dd.textContent = part.shown;
		row.append(dt, dd);
		dl.appendChild(row);
	}
	const foot = document.createElement("div");
	foot.className = "pg-tr-dl-row";
	const fdt = document.createElement("dt");
	fdt.textContent = opts.footLabel;
	const fdd = document.createElement("dd");
	fdd.textContent = opts.footValue;
	if (opts.footNote) {
		const note = document.createElement("span");
		note.className = "pg-tr-figure-of";
		note.textContent = ` ${opts.footNote}`;
		fdd.append(note);
	}
	foot.append(fdt, fdd);
	dl.appendChild(foot);

	sec.append(head, bar, dl);
	return sec;
}
