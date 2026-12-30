// Port of apps/p4/src/api/v1/web/sentence.ts (Wave 19C: c2c90d0e2, 3e5ae49c7).
// Places widgets/DOM nodes inside a translated sentence in the order the reader's language chooses:
// pass `slot(index)` as the message parameter for each widget, then split with `sentenceParts` or render with `Sentence`.

/** A piece of a sentence cut at its slots: its own words, or the slot standing for the part at `index`. */
export type SentencePart =
	| { readonly kind: "text"; readonly text: string }
	| { readonly kind: "slot"; readonly index: number };

/** A slot in a text, its index captured: a split by it alternates words and indices. */
const SLOT = /\uE000(\d+)\uE001/;

/** The value a message gets for the part at `index`: private-use characters around it, which no message holds. */
export function slot(index: number): string {
	return `\uE000${index}\uE001`;
}

/** `text` (a message rendered with `slot(index)` values) cut at its slots, in order; no empty words. */
export function sentenceParts(text: string): readonly SentencePart[] {
	return text.split(SLOT).flatMap((piece, at): SentencePart[] => {
		if (at % 2 === 1) return [{ kind: "slot", index: Number(piece) }];
		return piece === "" ? [] : [{ kind: "text", text: piece }];
	});
}

/**
 * Pure-DOM equivalent of upstream `Sentence`: fills a container (DocumentFragment in browsers,
 * inline span fallback in minimal mock DOMs) with `text`'s words and each slot's corresponding
 * DOM node (or text string) in the exact order placed by the language.
 */
export function renderSentence(text: string, slots: readonly (Node | string)[]): DocumentFragment | HTMLSpanElement {
	const frag: DocumentFragment | HTMLSpanElement =
		typeof document.createDocumentFragment === "function"
			? document.createDocumentFragment()
			: document.createElement("span");
	const seen = new Set<number>();
	for (const part of sentenceParts(text)) {
		if (part.kind === "text") {
			frag.appendChild(document.createTextNode(part.text));
			continue;
		}
		const item = slots[part.index];
		if (item === undefined) continue;
		if (typeof item === "string") {
			frag.appendChild(document.createTextNode(item));
		} else {
			// A language referencing the same slot twice clones the subsequent copy so the first stays mounted.
			if (!seen.has(part.index)) {
				frag.appendChild(item);
			} else if (typeof item.cloneNode === "function") {
				frag.appendChild(item.cloneNode(true));
			} else if ("tagName" in item && typeof (item as Element).tagName === "string") {
				const elItem = item as HTMLElement;
				const dup = document.createElement(elItem.tagName.toLowerCase());
				if (elItem.className) dup.className = elItem.className;
				dup.textContent = elItem.textContent ?? "";
				frag.appendChild(dup);
			} else {
				frag.appendChild(document.createTextNode(item.textContent ?? ""));
			}
		}
		seen.add(part.index);
	}
	return frag;
}
