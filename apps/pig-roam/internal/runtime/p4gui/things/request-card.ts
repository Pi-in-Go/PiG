// Pure DOM port of apps/p4/plugins/things/request-card.tsx (Wave 19C: 771b30b26, e2e2288af, fd83addcb, 6893f6b06).
// Shows live request settlement lines with "Approved" handling for granted roles/elevations,
// preserves last shown read during rereads, and formats choice/answer labels consistently.
// Strict CSP: zero HTML string sinks, zero inline styling attributes.

import { el } from "./types.ts";

export type RequestOutcomeKind = "resolved" | "declined" | "expired" | "closed" | "withdrawn";

export interface RequestSettlementAnswer {
  readonly kind: "text" | "choice";
  readonly text?: string;
  readonly label?: boolean | string;
}

export interface RequestSettlement {
  readonly kind: RequestOutcomeKind;
  readonly by?: { readonly person?: string; readonly name: string };
  readonly answer?: RequestSettlementAnswer;
}

export interface RequestCardViewState {
  readonly type: string;
  readonly description?: string;
  readonly outcome?: { readonly kind: RequestOutcomeKind };
  readonly youDeclined?: boolean;
  readonly youAnswered?: boolean;
  readonly canAnswer?: boolean;
}

export type RequestChipStatus =
  | "open"
  | "readOnly"
  | "answered"
  | "declined"
  | "settled"
  | "expired"
  | "closed";

const ROLE_OR_ELEVATION_TYPES = new Set([
  "ask-role",
  "ask-elevation",
  "pi.things.ask-role",
  "pi.things.ask-elevation",
]);

/** Default form choice label: undefined -> Allow, boolean -> Yes/No, else custom label. */
export function choiceWords(label: boolean | string | undefined): string {
  if (label === undefined) return "Allow";
  if (typeof label === "boolean") return label ? "Yes" : "No";
  return label;
}

/** Settlement answer label: raw text or choice button wording. */
export function answerWords(answer: RequestSettlementAnswer): string {
  return answer.kind === "text" ? (answer.text ?? "") : choiceWords(answer.label);
}

/**
 * Computes request card/sheet chip status.
 * While a reread is in flight (`fresh === undefined`), retains the last shown `canAnswer` state.
 */
export function requestSheetStatus(opts: {
  readonly view: RequestCardViewState | undefined;
  readonly shown: RequestCardViewState | undefined;
  readonly canAnswer: boolean;
}): RequestChipStatus {
  const { view: fresh, shown: view, canAnswer } = opts;
  const outcome = view?.outcome?.kind;
  if (outcome === "expired" || outcome === "closed" || outcome === "withdrawn" || outcome === "declined") {
    return outcome === "withdrawn" ? "closed" : outcome;
  }
  if (view?.youDeclined) return "declined";
  if (view?.youAnswered) return "answered";
  if (outcome === "resolved") return "settled";
  return canAnswer || (fresh === undefined && view?.canAnswer === true) ? "open" : "readOnly";
}

/**
 * Who settled a request and how, rendered under its summary:
 * - "Declined by Ada"
 * - "Ada answered: Yes"
 * - "Answered by Ada"
 * Granted roles/elevations show "Approved" in their own decision line instead of duplicating here.
 */
export function formatSettledLine(type: string, settled: RequestSettlement): string | null {
  const grant = ROLE_OR_ELEVATION_TYPES.has(type) && settled.kind === "resolved";
  if (grant) return "Approved";
  if (!settled.by) return null;
  const { name } = settled.by;
  if (settled.kind === "declined") return `Declined by ${name}`;
  if (settled.kind !== "resolved") return null;
  if (!settled.answer) return `Answered by ${name}`;
  return `${name} answered: ${answerWords(settled.answer)}`;
}

export function RequestSettledLine(props: {
  readonly type: string;
  readonly settled: RequestSettlement;
  /** Suppress line for granted roles/elevations when the caller already draws its own decision line. */
  readonly suppressGranted?: boolean;
}): HTMLElement | null {
  const isGrant = ROLE_OR_ELEVATION_TYPES.has(props.type) && props.settled.kind === "resolved";
  if (isGrant && props.suppressGranted) return null;
  const words = formatSettledLine(props.type, props.settled);
  if (!words) return null;
  return el("span", {
    className: "pt-request-settled",
    text: words,
    data: {
      "data-request-settled": "",
      ...(isGrant ? { "data-request-approved": "true" } : {}),
    },
  });
}

export function RequestCardView(props: {
  readonly view?: RequestCardViewState;
  readonly shown?: RequestCardViewState;
  readonly settled?: RequestSettlement;
  readonly canAnswer?: boolean;
  readonly suppressGrantedLine?: boolean;
  readonly onAnswer?: (choice: boolean | string | undefined) => void;
  readonly choices?: readonly (boolean | string | undefined)[];
}): HTMLElement {
  const displayed = props.shown ?? props.view;
  const status = requestSheetStatus({
    view: props.view,
    shown: displayed,
    canAnswer: Boolean(props.canAnswer),
  });
  const card = el("div", {
    className: "pt-request-card",
    data: { "data-request-status": status },
  });

  if (displayed?.description) {
    card.appendChild(el("div", { className: "pt-request-desc", text: displayed.description }));
  }
  if (displayed && props.settled) {
    const settledEl = RequestSettledLine({
      type: displayed.type,
      settled: props.settled,
      suppressGranted: props.suppressGrantedLine,
    });
    if (settledEl) card.appendChild(settledEl);
  }
  if (props.choices && props.choices.length > 0 && props.onAnswer) {
    const actions = el("div", { className: "pt-request-actions" });
    const interactive = Boolean(props.canAnswer && props.view !== undefined);
    for (const c of props.choices) {
      const btn = el("button", {
        className: "pt-btn",
        type: "button",
        text: choiceWords(c),
        disabled: !interactive,
        data: { "data-request-choice": String(c ?? "allow") },
      });
      btn.addEventListener("click", () => {
        if (interactive) props.onAnswer?.(c);
      });
      actions.appendChild(btn);
    }
    card.appendChild(actions);
  }
  return card;
}
