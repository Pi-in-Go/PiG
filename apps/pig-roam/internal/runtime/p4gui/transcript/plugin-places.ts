// SPDX-License-Identifier: MIT
//
// The places of a composer that Pi Roam's own plugins draw into: beside its buttons, in its footer, and under it.

export type ComposerSlot = "controls" | "footer" | "below";

/** What a plugin's part is told of the composer it stands in. */
export interface ComposerPlace {
	readonly kind: "composer";
	readonly slot: ComposerSlot;
	readonly workspace: string;
	readonly session?: string;
	readonly insert: (text: string) => void;
	readonly focus: () => void;
}

export interface ComposerPlacesOptions {
	/** Lends an element until the returned end; without it the places stay empty. */
	readonly lend?: (el: HTMLElement, place: ComposerPlace) => () => void;
	readonly workspace: () => string;
	readonly insert: (text: string) => void;
	readonly focus: () => void;
}

export interface ComposerPlaces {
	readonly el: Readonly<Record<ComposerSlot, HTMLElement>>;
	/** Lends the places again, for the conversation the composer now writes to. */
	readonly show: (session: string | null) => void;
	readonly dispose: () => void;
}

const SLOTS: readonly ComposerSlot[] = ["controls", "footer", "below"];

export function createComposerPlaces(opts: ComposerPlacesOptions): ComposerPlaces {
	const place = (slot: ComposerSlot) => {
		const el = document.createElement("div");
		el.className = `pg-tr-plugin-place pg-tr-plugin-${slot}`;
		return el;
	};
	const el = { controls: place("controls"), footer: place("footer"), below: place("below") };
	let ends: Array<() => void> = [];
	const dispose = () => {
		for (const end of ends.splice(0)) end();
	};
	return {
		el,
		show(session) {
			dispose();
			if (!opts.lend) return;
			for (const slot of SLOTS) {
				ends.push(opts.lend(el[slot], {
					kind: "composer", slot, workspace: opts.workspace(), insert: opts.insert, focus: opts.focus,
					...(session === null ? {} : { session }),
				}));
			}
		},
		dispose,
	};
}
