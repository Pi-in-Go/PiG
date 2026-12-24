// SPDX-License-Identifier: MIT
// Unsent messages per conversation, held for as long as the page is open (upstream apps/p4/plugins/transcript/draft.ts
// keeps them in page state). A composer takes its conversation's draft when it shows it and puts it back when it stops,
// so a closed pane, a switched conversation or a send refused later never loses what was written.

import type { AttachmentItem, QuotePayload, UploadFailure } from "./types.ts";

/** A sent message the server refused: `send` orders it among the others. */
export interface RefusedSend {
	readonly send: number;
	readonly text: string;
	readonly quote?: QuotePayload;
	readonly files: readonly AttachmentItem[];
}

export interface FailedUpload {
	readonly file: File;
	readonly failure: UploadFailure;
}

export interface ComposerDraft {
	readonly text: string;
	readonly quote?: QuotePayload;
	readonly files: readonly AttachmentItem[];
	readonly failed: readonly FailedUpload[];
	/** The refused texts `text` still starts with, in the order they were sent. */
	readonly returned: readonly { readonly send: number; readonly text: string }[];
}

/** A mounted composer: which conversation it shows, and how a refused send comes back into its field. */
export interface DraftOwner {
	readonly session: () => string | null;
	readonly refused: (refusal: RefusedSend, err: unknown) => void;
	/** Puts what is in its field into the store, for a page that is about to load again. */
	readonly keep?: () => void;
}

export interface ComposerDrafts {
	readonly take: (session: string | null) => ComposerDraft | undefined;
	readonly keep: (session: string | null, draft: ComposerDraft) => void;
	readonly nextSend: () => number;
	/** Returns a refused send to the composer showing `session`, or to its stored draft. */
	readonly refuse: (session: string | null, refusal: RefusedSend, err: unknown, from: DraftOwner) => void;
	readonly mount: (owner: DraftOwner) => () => void;
	/** Every draft, also those in a field, as text that `restore` reads in the page after this one. A file that did not
	 * upload stays behind. */
	readonly pack: () => string;
	readonly restore: (packed: string) => void;
}

const EMPTY: ComposerDraft = { text: "", files: [], failed: [], returned: [] };

const joined = (...texts: readonly string[]) => texts.filter(Boolean).join("\n");

/** `draft` with a refused send back at its start, among the refused sends still whole there. */
export function putBack(draft: ComposerDraft, refusal: RefusedSend): ComposerDraft {
	const start = joined(...draft.returned.map((each) => each.text));
	const whole = start !== "" && (draft.text === start || draft.text.startsWith(`${start}\n`));
	const rest = whole ? draft.text.slice(start.length + 1) : draft.text;
	const returned = [...(whole ? draft.returned : []), { send: refusal.send, text: refusal.text }]
		.filter((each) => each.text !== "")
		.sort((a, b) => a.send - b.send);
	return {
		...draft,
		text: joined(...returned.map((each) => each.text), rest),
		quote: draft.quote ?? refusal.quote,
		files: [...refusal.files, ...draft.files],
		returned,
	};
}

export function createComposerDrafts(): ComposerDrafts {
	const stored = new Map<string | null, ComposerDraft>();
	const owners = new Set<DraftOwner>();
	let sends = 0;
	const keep = (session: string | null, draft: ComposerDraft) => {
		if (!draft.text && !draft.quote && !draft.files.length && !draft.failed.length) return;
		const other = stored.get(session);
		stored.set(session, other === undefined ? draft : {
			text: joined(other.text, draft.text),
			quote: draft.quote ?? other.quote,
			files: [...other.files, ...draft.files],
			failed: [...other.failed, ...draft.failed],
			returned: other.returned,
		});
	};
	return {
		take(session) {
			const draft = stored.get(session);
			stored.delete(session);
			return draft;
		},
		keep,
		nextSend: () => ++sends,
		refuse(session, refusal, err, from) {
			const owner = [from, ...owners].find((each) => owners.has(each) && each.session() === session);
			if (owner) owner.refused(refusal, err);
			else stored.set(session, putBack(stored.get(session) ?? EMPTY, refusal));
		},
		mount(owner) {
			owners.add(owner);
			return () => owners.delete(owner);
		},
		pack() {
			for (const owner of owners) owner.keep?.();
			return JSON.stringify([...stored].map(([session, draft]) => [session, { ...draft, files: draft.files.filter((file) => file.status === "ready"), failed: [] }]));
		},
		restore(packed) {
			try {
				for (const [session, draft] of JSON.parse(packed)) keep(session, { ...EMPTY, ...draft });
			} catch {
				// Not a draft of this page's.
			}
		},
	};
}
