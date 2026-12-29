// "Show me around" interactive guided tour stage renderer (CSP-strict pure DOM).

import { visitor } from "./api_client.ts";
import { onboardingMessages } from "./messages.ts";
import {
  TOUR_STEPS,
  createTourState,
  goToStep,
  handleTourKey,
  nextStep,
  prevStep,
  restartTour,
  skipTour,
  type TourState,
  type TourStepSpec,
} from "./tour_steps.ts";
import { btn, el, replaceAll, type ShellLike } from "./types.ts";

export interface TourStageOptions {
  initialStep?: number;
  onOpenChecklist?: () => void;
  onStepChange?: (state: TourState) => void;
}

/** Reusable "Show me around" trigger button matching PiG Roam branding. */
export function renderShowAroundChip(onStart: () => void): HTMLButtonElement {
  const chip = btn(onboardingMessages.showAround, "onb-show-around-chip", onStart);
  chip.setAttribute("data-onboarding-show-around", "true");
  return chip;
}

const PREVIEW_REGIONS: ReadonlyArray<{
  readonly region: TourStepSpec["region"];
  readonly label: string;
  readonly stepIndex: number;
  readonly className: string;
}> = [
  { region: "rail", label: "Rail", stepIndex: 0, className: "onb-stage-rail" },
  { region: "center", label: "Transcript", stepIndex: 1, className: "onb-stage-center" },
  { region: "bottom", label: "Terminals", stepIndex: 2, className: "onb-stage-bottom" },
  { region: "inspector", label: "Files & Git", stepIndex: 3, className: "onb-stage-inspector" },
  { region: "extensions", label: "Skills", stepIndex: 4, className: "onb-stage-extensions" },
  { region: "overlay", label: "Keys", stepIndex: 5, className: "onb-stage-overlay" },
];

function isTextInputTarget(target: EventTarget | null): boolean {
  if (!target || typeof target !== "object") return false;
  const tag = String((target as { tagName?: string }).tagName || "").toUpperCase();
  return tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT";
}

export function renderTourStage(
  container: HTMLElement,
  shell: ShellLike,
  opts: TourStageOptions = {},
): () => void {
  const request = new AbortController();
  let dispose: (() => void) | undefined;
  replaceAll(container);
  void visitor(shell, request.signal).then(who => {
    if (request.signal.aborted) return;
    if (who.kind === "owner") {
      dispose = renderOwnerTour(container, shell, opts);
      return;
    }
    const words = who.kind === "guest" ? onboardingMessages.onlyOwners
      : who.kind === "refused" ? onboardingMessages.home.signInAgain : onboardingMessages.tourUnavailable;
    const back = el("a", "onb-btn", onboardingMessages.backHome);
    back.href = "/";
    const away = el("div", "onb-panel onb-away");
    away.append(el("p", "", words), back);
    replaceAll(container, away);
  });
  return () => {
    request.abort();
    dispose?.();
  };
}

function renderOwnerTour(container: HTMLElement, shell: ShellLike, opts: TourStageOptions): () => void {
  let state = createTourState(opts.initialStep ?? 0, TOUR_STEPS.length);
  let disposed = false;

  const root = el("section", "onb-panel onb-tour");
  root.tabIndex = 0;
  root.setAttribute("data-tour-stage", "true");
  root.setAttribute("aria-label", onboardingMessages.showAround);

  const applyState = (next: TourState) => {
    if (disposed) return;
    // Repainting replaces the focused button. Keep keyboard navigation inside
    // the tour and keep repeated Next/Previous activations on the same control.
    const focused = document.activeElement;
    state = next;
    opts.onStepChange?.(state);
    paint();
    const target = next.status !== "active" ? "[data-tour-restart]"
      : focused?.hasAttribute("data-stage-region") ? `[data-stage-region="${TOUR_STEPS[next.index]!.region}"]`
      : focused?.hasAttribute("data-tour-dot") ? `[data-tour-dot="${next.index}"]`
      : focused?.hasAttribute("data-tour-prev") && next.index > 0 ? "[data-tour-prev]"
      : "[data-tour-next]";
    root.querySelector<HTMLButtonElement>(target)?.focus();
  };

  const onKeyDown = (ev: Event) => {
    if (disposed) return;
    const kev = ev as KeyboardEvent;
    if (kev.altKey || kev.ctrlKey || kev.metaKey || isTextInputTarget(kev.target)) return;
    const res = handleTourKey(state, String(kev.key || ""));
    if (!res.handled) return;
    kev.preventDefault();
    kev.stopPropagation();
    applyState(res.state);
  };

  root.addEventListener("keydown", onKeyDown);

  const buildStagePreview = (activeStep: TourStepSpec): HTMLElement => {
    const stage = el("div", "onb-tour-stage");
    stage.setAttribute("data-active-region", activeStep.region);
    stage.setAttribute("aria-label", "Interactive PiG Roam workspace preview");

    const grid = el("div", "onb-stage-grid");
    for (const part of PREVIEW_REGIONS) {
      const isActive = part.region === activeStep.region;
      const cell = btn(
        part.label,
        `onb-stage-cell ${part.className}${isActive ? " onb-stage-cell-active" : ""}`,
        () => applyState(goToStep(state, part.stepIndex)),
      );
      cell.setAttribute("data-stage-region", part.region);
      if (isActive) cell.setAttribute("aria-current", "step");
      grid.append(cell);
    }
    stage.append(grid);
    return stage;
  };

  const buildDots = (): HTMLElement => {
    const dots = el("div", "onb-dots");
    dots.setAttribute("role", "tablist");
    dots.setAttribute("aria-label", "Tour steps");
    for (let i = 0; i < TOUR_STEPS.length; i++) {
      const step = TOUR_STEPS[i]!;
      const active = state.status === "active" && state.index === i;
      const dot = btn(
        "",
        active ? "onb-dot onb-dot-active" : "onb-dot",
        () => applyState(goToStep(state, i)),
      );
      dot.setAttribute("role", "tab");
      dot.tabIndex = active ? 0 : -1;
      dot.setAttribute("data-tour-dot", String(i));
      dot.setAttribute("aria-label", `Step ${i + 1}: ${step.title}`);
      if (active) {
        dot.setAttribute("aria-current", "step");
        dot.setAttribute("aria-selected", "true");
      } else {
        dot.setAttribute("aria-selected", "false");
      }
      dots.append(dot);
    }
    return dots;
  };

  const paint = () => {
    const header = el("div", "onb-header");
    const titleWrap = el("div", "onb-title-wrap");
    const title = el("h3", "onb-title", onboardingMessages.showAround);
    titleWrap.append(title);

    if (state.status === "active") {
      const counter = el("span", "onb-pill onb-pill-muted", `Step ${state.index + 1} of ${state.total}`);
      counter.setAttribute("data-tour-counter", "true");
      counter.setAttribute("role", "status");
      titleWrap.append(counter);
    }

    const topActions = el("div", "onb-actions");
    if (state.status === "active") {
      const skipBtn = btn(onboardingMessages.tourSkip, "onb-btn onb-btn-sm", () => {
        applyState(skipTour(state));
      });
      skipBtn.setAttribute("data-tour-skip", "true");
      topActions.append(skipBtn);
      header.append(titleWrap, topActions);
    } else {
      header.append(titleWrap);
    }

    if (state.status !== "active") {
      const isSkipped = state.status === "skipped";
      const endCard = el("div", "onb-card onb-tour-end");
      endCard.setAttribute("data-tour-status", state.status);
      const endTitle = el(
        "h4",
        "onb-step-title",
        isSkipped ? onboardingMessages.tourSkippedTitle : onboardingMessages.tourDoneTitle,
      );
      const endText = el(
        "p",
        "onb-muted",
        isSkipped ? onboardingMessages.tourSkippedText : onboardingMessages.tourDoneText,
      );
      const endActions = el("div", "onb-actions");
      const restartPrimary = btn(onboardingMessages.tourRestart, "onb-btn onb-btn-primary", () => {
        applyState(restartTour(state));
      });
      restartPrimary.setAttribute("data-tour-restart", "true");
      endActions.append(restartPrimary);
      if (opts.onOpenChecklist) {
        const backBtn = btn(onboardingMessages.tourOpenChecklist, "onb-btn", () => {
          opts.onOpenChecklist?.();
        });
        endActions.append(backBtn);
      }
      endCard.append(endTitle, endText, endActions);
      replaceAll(root, header, endCard);
      return;
    }

    const step = TOUR_STEPS[state.index]!;
    const preview = buildStagePreview(step);

    const card = el("div", "onb-card onb-step-card");
    card.setAttribute("data-tour-step", step.id);

    const cardHead = el("div", "onb-step-head");
    const stepTitle = el("h4", "onb-step-title", step.title);
    const badge = el("span", "onb-pill onb-pill-muted", step.badge);
    cardHead.append(stepTitle, badge);

    const summary = el("p", "onb-step-summary", step.summary);
    const list = el("ul", "onb-highlights");
    for (const h of step.highlights) {
      list.append(el("li", "onb-highlight-item", h));
    }
    const tip = el("p", "onb-muted onb-step-tip", step.tip);
    const jumpBtn = btn(step.targetLabel, "onb-btn onb-btn-sm", () => {
      shell.setState?.({ ...step.targetPatch });
    });
    jumpBtn.setAttribute("data-tour-jump", step.id);

    card.append(cardHead, summary, list, tip, jumpBtn);

    const nav = el("div", "onb-tour-nav");
    const prevBtn = btn(onboardingMessages.tourPrev, "onb-btn", () => {
      applyState(prevStep(state));
    });
    prevBtn.setAttribute("data-tour-prev", "true");
    prevBtn.disabled = state.index === 0;

    const dots = buildDots();

    const isLast = state.index === state.total - 1;
    const nextBtn = btn(
      isLast ? onboardingMessages.tourFinish : onboardingMessages.tourNext,
      "onb-btn onb-btn-primary",
      () => applyState(nextStep(state)),
    );
    nextBtn.setAttribute("data-tour-next", "true");

    nav.append(prevBtn, dots, nextBtn);

    const hint = el("p", "onb-muted onb-key-hint", onboardingMessages.tourKeyHint);
    replaceAll(root, header, preview, card, nav, hint);
  };

  replaceAll(container, root);
  paint();

  return () => {
    disposed = true;
    root.removeEventListener("keydown", onKeyDown);
  };
}
