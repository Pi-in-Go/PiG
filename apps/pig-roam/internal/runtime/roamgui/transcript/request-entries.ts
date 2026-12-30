// Port of apps/p4/plugins/transcript/request-entries.tsx (Wave 19C: fd83addcb, 6893f6b06, 771b30b26, e2e2288af).
// Renders settled request entries in the transcript with own-answer attribution and "Approved"
// wording for granted roles and elevations. Strict CSP: pure DOM only, zero HTML string sinks.

import { msg } from "./types.ts";

export type RequestSettlementKind = "resolved" | "declined" | "expired" | "closed" | "withdrawn";

export interface RequestSettlementAnswer {
	readonly kind: "text" | "choice";
	readonly text?: string;
	readonly label?: boolean | string;
}

export interface RequestSettlementBy {
	readonly person?: string;
	readonly name: string;
}

export interface RequestSettlement {
	readonly kind: RequestSettlementKind;
	readonly by?: RequestSettlementBy;
	readonly answer?: RequestSettlementAnswer;
}

export interface SettlementEntryInput {
	/** Request type name (e.g. "ask-role", "ask-elevation", "question"). */
	readonly type?: string;
	/** Request prompt/description shown as footer context. */
	readonly description?: string;
	/** Live settlement read from server; undefined falls back to stored entry. */
	readonly settled?: RequestSettlement;
	/** Checked answer text stored on the entry itself when live read lacks a result. */
	readonly storedAnswer?: string;
	/** Fallback label for stored/loading reply card. */
	readonly storedLabel?: string;
	/** Whether the attributed responder is the current reader ("You"). */
	readonly isOwnAnswer?: boolean;
	/** Optional ISO timestamp for message attribution. */
	readonly sentAt?: string;
}

const ROLE_OR_ELEVATION_TYPES = new Set([
	"ask-role",
	"ask-elevation",
	"pi.things.ask-role",
	"pi.things.ask-elevation",
]);

export function isGrantedRoleOrElevation(type: string | undefined, settled: RequestSettlement | undefined): boolean {
	return Boolean(type && settled?.kind === "resolved" && ROLE_OR_ELEVATION_TYPES.has(type));
}

/** A settlement's words: what was answered (a choice's label, the text written), else how it ended. */
export function settledWords(settled: RequestSettlement): string {
	if (settled.kind !== "resolved") {
		switch (settled.kind) {
			case "declined":
				return msg.requestStatusDeclined;
			case "expired":
				return msg.requestStatusExpired;
			case "closed":
			case "withdrawn":
				return msg.requestStatusClosed;
		}
	}
	const { answer } = settled;
	if (!answer) return msg.settledAnswered;
	if (answer.kind === "text") return answer.text ?? msg.settledAnswered;
	if (answer.label === undefined) return msg.answerAllow;
	if (typeof answer.label === "boolean") return answer.label ? msg.answerYes : msg.answerNo;
	return answer.label;
}

function createReplyCard(label: string, answer?: string): HTMLElement {
	const card = document.createElement("div");
	card.className = "pg-tr-reply-card";
	card.dataset.requestReply = "";

	const labelEl = document.createElement("span");
	labelEl.className = "pg-tr-reply-label";
	labelEl.textContent = label;
	card.appendChild(labelEl);

	if (answer) {
		const ansEl = document.createElement("span");
		ansEl.className = "pg-tr-reply-answer";
		ansEl.textContent = answer;
		card.appendChild(ansEl);
	}
	return card;
}

/**
 * Renders a request's settlement entry:
 * - A granted role or elevation reads `"Approved"` (`771b30b26`).
 * - A single person's answer or decline renders as an attributed user message with
 *   the request description as footer (`fd83addcb`, `6893f6b06`).
 * - Expired, closed, or multi-person answers render as a compact reply card.
 * - Loading / unavailable live reads fall back cleanly to the stored entry wording.
 */
export function createSettlementEntry(input: SettlementEntryInput): HTMLElement {
	const { type, description, settled, storedAnswer, storedLabel, isOwnAnswer, sentAt } = input;
	if (!settled) {
		return createReplyCard(storedLabel ?? msg.requestReply, storedAnswer);
	}

	const granted = isGrantedRoleOrElevation(type, settled);
	const words = granted
		? msg.settledApproved
		: settled.kind === "resolved" && settled.answer === undefined && storedAnswer !== undefined
			? storedAnswer
			: settledWords(settled);

	if (!settled.by) {
		const card = createReplyCard(words, description);
		card.dataset.requestSettledKind = settled.kind;
		if (granted) card.dataset.requestGranted = "true";
		return card;
	}

	const msgEl = document.createElement("article");
	msgEl.className = "pg-tr-settlement-message";
	msgEl.dataset.requestSettledKind = settled.kind;
	msgEl.dataset.requestSettledBy = settled.by.person ?? settled.by.name;
	if (isOwnAnswer) msgEl.dataset.requestOwnAnswer = "true";
	if (granted) msgEl.dataset.requestGranted = "true";

	const header = document.createElement("header");
	header.className = "pg-tr-settlement-head";
	const sender = document.createElement("span");
	sender.className = "pg-tr-settlement-sender";
	sender.textContent = isOwnAnswer ? `${settled.by.name} (You)` : settled.by.name;
	header.appendChild(sender);
	if (sentAt) {
		const time = document.createElement("time");
		time.className = "pg-tr-settlement-time";
		time.dateTime = sentAt;
		time.textContent = sentAt;
		header.appendChild(time);
	}

	const body = document.createElement("div");
	body.className = "pg-tr-settlement-body";
	body.textContent = words;

	msgEl.append(header, body);
	if (description) {
		const footer = document.createElement("footer");
		footer.className = "pg-tr-settlement-footer";
		footer.textContent = description;
		msgEl.appendChild(footer);
	}
	return msgEl;
}
