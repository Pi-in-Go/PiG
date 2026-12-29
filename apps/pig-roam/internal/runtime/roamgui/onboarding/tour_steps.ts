// Pure step definitions and state machine for "Show me around" interactive guided tour.

export type TourStepId =
  | "workspace-rail"
  | "transcript-composer"
  | "terminals"
  | "files-git"
  | "extensions-skills"
  | "shortcuts";

export interface TourStepSpec {
  readonly id: TourStepId;
  readonly region: "rail" | "center" | "bottom" | "inspector" | "extensions" | "overlay";
  readonly title: string;
  readonly badge: string;
  readonly summary: string;
  readonly tip: string;
  readonly highlights: readonly string[];
  readonly targetLabel: string;
  readonly targetPatch: Readonly<Record<string, unknown>>;
}

export const TOUR_STEPS: readonly TourStepSpec[] = [
  {
    id: "workspace-rail",
    region: "rail",
    title: "Workspace Rail",
    badge: "Navigation",
    summary: "Switch between folders, inspect recent workspaces, and jump across active sessions from the left rail.",
    tip: "Keep your project folders organized so each session inherits the right working directory and context.",
    highlights: [
      "Open or switch active workspace folders with one click.",
      "Review recent folders and manage running sessions.",
      "Access Things linked to your current workspace.",
    ],
    targetLabel: "Open Workspaces",
    targetPatch: { activeInspectorTab: "workspace-rail", activeRoute: "coding" },
  },
  {
    id: "transcript-composer",
    region: "center",
    title: "Transcript & Prompt Composer",
    badge: "Core flow",
    summary: "Write prompts, pick models and thinking levels, and follow streaming tool calls inside the session transcript.",
    tip: "Use the model picker and prompt composer controls to tailor each turn without leaving the conversation.",
    highlights: [
      "Watch live assistant responses and structured tool cards inline.",
      "Switch models, thinking level, or harness right from the composer.",
      "Attach files or notes directly into your next prompt.",
    ],
    targetLabel: "Open Auth & Providers",
    targetPatch: { activeInspectorTab: "gui-auth-providers", activeRoute: "coding" },
  },
  {
    id: "terminals",
    region: "bottom",
    title: "Terminals",
    badge: "Shell",
    summary: "Run interactive shell sessions side-by-side with your PiG Roam agent to inspect builds, tests, and logs.",
    tip: "Keep long-running dev servers or test watchers visible while continuing to iterate in the transcript.",
    highlights: [
      "Open multiple workspace-scoped terminal tabs.",
      "Check exit status and output without switching windows.",
      "Share command context with your active session.",
    ],
    targetLabel: "Open Terminals",
    targetPatch: { activeInspectorTab: "terminals", activeRoute: "coding" },
  },
  {
    id: "files-git",
    region: "inspector",
    title: "Files & Git",
    badge: "Code review",
    summary: "Browse workspace files, inspect diffs, and verify changes made by you or your PiG Roam agents.",
    tip: "Review git diffs directly in the inspector before committing or moving to the next task.",
    highlights: [
      "Explore your workspace file tree without leaving PiG Roam.",
      "Inspect staged and unstaged git diffs side-by-side.",
      "Open referenced files right from tool results.",
    ],
    targetLabel: "Open Files & Git",
    targetPatch: { activeInspectorTab: "gui-files-prompt-files", activeRoute: "coding" },
  },
  {
    id: "extensions-skills",
    region: "extensions",
    title: "Extensions & Skills",
    badge: "Customize",
    summary: "Extend PiG Roam with built-in GUI plugins, MCP servers, AGENTS.md instructions, and reusable skills stored in ~/.pig-roam.",
    tip: "Place shared instructions in AGENTS.md and reusable task guides in SKILL.md folders under ~/.pig-roam.",
    highlights: [
      "Connect MCP servers and SSH hosts from the inspector.",
      "Load project and personal skills automatically on demand.",
      "Configure local settings and plugins inside ~/.pig-roam.",
    ],
    targetLabel: "Open MCP & Integrations",
    targetPatch: { activeInspectorTab: "gui-ops", activeRoute: "coding" },
  },
  {
    id: "shortcuts",
    region: "overlay",
    title: "Shortcuts",
    badge: "Speed",
    summary: "Move faster with keyboard shortcuts across the tour, command palette, and PiG Roam inspector panels.",
    tip: "Press ArrowLeft and ArrowRight to step through this tour, or press Escape to skip.",
    highlights: [
      "ArrowRight / ArrowLeft: move to the next or previous tour step.",
      "Escape: skip the guided tour (restart anytime from Tour & Setup).",
      "Command palette: jump directly to providers, tour, and inspector tools.",
    ],
    targetLabel: "Open Settings",
    targetPatch: { activeRoute: "settings" },
  },
] as const;

export type TourStatus = "active" | "skipped" | "completed";

export interface TourState {
  readonly index: number;
  readonly status: TourStatus;
  readonly total: number;
}

export function createTourState(initialIndex = 0, total = TOUR_STEPS.length): TourState {
  const safeTotal = Math.max(1, total);
  const clamped = Math.max(0, Math.min(safeTotal - 1, Math.trunc(initialIndex)));
  return { index: clamped, status: "active", total: safeTotal };
}

export function nextStep(state: TourState): TourState {
  if (state.status !== "active") return state;
  if (state.index >= state.total - 1) {
    return { ...state, status: "completed" };
  }
  return { ...state, index: state.index + 1, status: "active" };
}

export function prevStep(state: TourState): TourState {
  if (state.status !== "active") return state;
  return { ...state, index: Math.max(0, state.index - 1), status: "active" };
}

export function goToStep(state: TourState, index: number): TourState {
  if (!Number.isFinite(index)) return state;
  const clamped = Math.max(0, Math.min(state.total - 1, Math.trunc(index)));
  return { ...state, index: clamped, status: "active" };
}

export function skipTour(state: TourState): TourState {
  return { ...state, status: "skipped" };
}

export function restartTour(state: TourState): TourState {
  return { ...state, index: 0, status: "active" };
}

/**
 * Pure keyboard transition for the guided tour.
 * Returns the next state and whether the key was handled (so the DOM layer can preventDefault).
 */
export function handleTourKey(state: TourState, key: string): { state: TourState; handled: boolean } {
  if (state.status !== "active") {
    return { state, handled: false };
  }
  if (key === "ArrowRight") {
    return { state: nextStep(state), handled: true };
  }
  if (key === "ArrowLeft") {
    return { state: prevStep(state), handled: true };
  }
  if (key === "Escape") {
    return { state: skipTour(state), handled: true };
  }
  return { state, handled: false };
}
