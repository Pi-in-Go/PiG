// Exact v2 design tokens ported from opencode-v2.4.3 (MIT):
//   - packages/ui/src/styles/tokens/colors.css
//   - packages/ui/src/styles/tokens/theme.css
//   - packages/ui/src/styles/theme.css

export const SKIN_ID = "opencode.app";
export const HARNESS_ID = "pig-opencode";

export const V2_PRIMITIVES: Record<string, string> = {
  // Grey ramp
  "--v2-grey-50": "#ffffff",
  "--v2-grey-100": "#fafafa",
  "--v2-grey-200": "#f2f2f2",
  "--v2-grey-300": "#eeeeee",
  "--v2-grey-400": "#dbdbdb",
  "--v2-grey-500": "#aeaeae",
  "--v2-grey-600": "#808080",
  "--v2-grey-700": "#5c5c5c",
  "--v2-grey-800": "#3a3a3a",
  "--v2-grey-900": "#2e2e2e",
  "--v2-grey-1000": "#242424",
  "--v2-grey-1100": "#161616",
  "--v2-grey-1200": "#080808",

  // Alpha Dark
  "--v2-alpha-dark-100": "#000000ff",
  "--v2-alpha-dark-90": "#000000e5",
  "--v2-alpha-dark-80": "#000000cc",
  "--v2-alpha-dark-70": "#000000b2",
  "--v2-alpha-dark-60": "#00000099",
  "--v2-alpha-dark-50": "#00000080",
  "--v2-alpha-dark-40": "#00000066",
  "--v2-alpha-dark-30": "#0000004d",
  "--v2-alpha-dark-24": "#0000003d",
  "--v2-alpha-dark-20": "#00000033",
  "--v2-alpha-dark-16": "#00000029",
  "--v2-alpha-dark-14": "#00000024",
  "--v2-alpha-dark-12": "#0000001f",
  "--v2-alpha-dark-10": "#0000001a",
  "--v2-alpha-dark-8": "#00000014",
  "--v2-alpha-dark-6": "#0000000f",
  "--v2-alpha-dark-4": "#0000000a",
  "--v2-alpha-dark-2": "#00000005",
  "--v2-alpha-dark-0": "#00000000",

  // Alpha Light
  "--v2-alpha-light-100": "#ffffffff",
  "--v2-alpha-light-90": "#ffffffe5",
  "--v2-alpha-light-80": "#ffffffcc",
  "--v2-alpha-light-70": "#ffffffb2",
  "--v2-alpha-light-60": "#ffffff99",
  "--v2-alpha-light-50": "#ffffff80",
  "--v2-alpha-light-40": "#ffffff66",
  "--v2-alpha-light-30": "#ffffff4d",
  "--v2-alpha-light-24": "#ffffff3d",
  "--v2-alpha-light-20": "#ffffff33",
  "--v2-alpha-light-16": "#ffffff29",
  "--v2-alpha-light-14": "#ffffff24",
  "--v2-alpha-light-12": "#ffffff1f",
  "--v2-alpha-light-10": "#ffffff1a",
  "--v2-alpha-light-8": "#ffffff14",
  "--v2-alpha-light-6": "#ffffff0f",
  "--v2-alpha-light-4": "#ffffff0a",
  "--v2-alpha-light-2": "#ffffff05",
  "--v2-alpha-light-0": "#ffffff00",

  // Hue ramps (key steps)
  "--v2-red-100": "#fceceb",
  "--v2-red-300": "#f2bbb7",
  "--v2-red-500": "#f17471",
  "--v2-red-700": "#d92e3c",
  "--v2-red-800": "#b82d35",
  "--v2-red-900": "#97252b",
  "--v2-red-1200": "#461516",

  "--v2-orange-600": "#ff8648",
  "--v2-orange-700": "#ee7330",
  "--v2-orange-800": "#d16427",
  "--v2-orange-1100": "#723d22",

  "--v2-yellow-100": "#fefaec",
  "--v2-yellow-300": "#f7e5b5",
  "--v2-yellow-500": "#f2cf76",
  "--v2-yellow-700": "#e7af36",
  "--v2-yellow-800": "#cb9f34",
  "--v2-yellow-900": "#ac8833",
  "--v2-yellow-1200": "#4b4025",

  "--v2-green-100": "#e7f9ea",
  "--v2-green-300": "#b8e9c1",
  "--v2-green-500": "#6bd586",
  "--v2-green-600": "#49c970",
  "--v2-green-700": "#2eaf5a",
  "--v2-green-800": "#198b43",
  "--v2-green-900": "#1d783c",
  "--v2-green-1200": "#14361d",

  "--v2-cyan-100": "#e2f7fb",
  "--v2-cyan-700": "#0096b8",
  "--v2-cyan-1200": "#00353f",

  "--v2-blue-200": "#ecf1fe",
  "--v2-blue-300": "#c3d4fd",
  "--v2-blue-400": "#a2bcff",
  "--v2-blue-500": "#7698fd",
  "--v2-blue-600": "#3b5cf6",
  "--v2-blue-700": "#0b34f4",
  "--v2-blue-800": "#3250df",
  "--v2-blue-900": "#2c47c8",
  "--v2-blue-1200": "#021945",

  "--v2-purple-400": "#9e99f7",
  "--v2-purple-600": "#7152f4",
  "--v2-purple-700": "#623be2",

  "--v2-pink-400": "#f799c6",
  "--v2-pink-700": "#e4429e",
  "--v2-pink-800": "#c83d8b",

  // Typography & Radii (packages/ui/src/styles/theme.css)
  "--font-family-sans":
    '"Inter", ui-sans-serif, system-ui, -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif',
  "--font-family-mono":
    '"OpenMono", ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, "Liberation Mono", "Courier New", monospace',
  "--font-size-small": "13px",
  "--font-size-base": "14px",
  "--font-size-large": "16px",
  "--font-size-x-large": "20px",
  "--font-weight-regular": "440",
  "--font-weight-medium": "530",
  "--font-weight-bold": "670",
  "--line-height-tight": "12px",
  "--line-height-compact": "16px",
  "--line-height-base": "20px",
  "--radius-xs": "2px",
  "--radius-sm": "4px",
  "--radius-md": "6px",
  "--radius-lg": "8px",
  "--radius-xl": "10px",
};

export const OPENCODE_DARK_TOKENS: Record<string, string> = {
  ...V2_PRIMITIVES,
  // PiG Roam shell aliases
  "--bg": "#080808",
  "--bg-elev": "#161616",
  "--bg-subtle": "#242424",
  "--text": "#fafafa",
  "--text-muted": "#aeaeae",
  "--border": "#ffffff1a",
  "--accent": "#3b5cf6",

  // OpenCode v2 dark semantic tokens
  "--v2-background-bg-base": "#161616",
  "--v2-background-bg-deep": "#080808",
  "--v2-background-bg-layer-01": "#242424",
  "--v2-background-bg-layer-02": "#2e2e2e",
  "--v2-background-bg-layer-03": "#3a3a3a",
  "--v2-background-bg-layer-04": "#5c5c5c",
  "--v2-background-bg-inverse": "#ffffff",
  "--v2-background-bg-contrast": "#5c5c5c",
  "--v2-background-bg-icon-button-contrast": "#dbdbdb",
  "--v2-background-bg-button-neutral": "#ffffff0f",
  "--v2-background-bg-accent": "#3b5cf6",
  "--v2-background-bg-code-path": "#00353f",

  "--v2-text-text-base": "#fafafa",
  "--v2-text-text-muted": "#aeaeae",
  "--v2-text-text-faint": "#808080",
  "--v2-text-text-inverse": "#161616",
  "--v2-text-text-contrast": "#ffffff",
  "--v2-text-text-accent": "#a2bcff",
  "--v2-text-text-accent-hover": "#c3d4fd",
  "--v2-text-text-code-accent": "#a2bcff",
  "--v2-text-text-code-path": "#c3d4fd",

  "--v2-icon-icon-base": "#dbdbdb",
  "--v2-icon-icon-muted": "#808080",
  "--v2-icon-icon-faint": "#5c5c5c",
  "--v2-icon-icon-inverse": "#161616",
  "--v2-icon-icon-contrast": "#fafafa",
  "--v2-icon-icon-accent": "#a2bcff",

  "--v2-border-border-muted": "#ffffff14",
  "--v2-border-border-base": "#ffffff1a",
  "--v2-border-border-strong": "#ffffff33",
  "--v2-border-border-inverse": "#fafafa",
  "--v2-border-border-focus": "#a2bcff",

  "--v2-overlay-simple-overlay-hover": "#ffffff0f",
  "--v2-overlay-simple-overlay-pressed": "#ffffff1a",
  "--v2-overlay-simple-overlay-scrim": "#00000099",

  "--v2-state-bg-success": "#14361d",
  "--v2-state-fg-success": "#6bd586",
  "--v2-state-border-success": "#1d783c",
  "--v2-state-bg-warning": "#4b4025",
  "--v2-state-fg-warning": "#f2cf76",
  "--v2-state-border-warning": "#ac8833",
  "--v2-state-bg-danger": "#461516",
  "--v2-state-fg-danger": "#f17471",
  "--v2-state-border-danger": "#97252b",
  "--v2-state-bg-info": "#021945",
  "--v2-state-fg-info": "#7698fd",
  "--v2-state-border-info": "#2c47c8",

  "--v2-agent-plan-solid": "#f799c6",
  "--v2-agent-build-solid": "#c3d4fd",
  "--v2-agent-explore-solid": "#f7e5b5",
  "--v2-agent-review-solid": "#b8e9c1",
  "--v2-agent-writer-solid": "#9e99f7",

  "--v2-elevation-raised":
    "0px -0.5px 0px 0px #ffffff0f, 0px 0px 0px 0.5px #ffffff29, 0px 1px 2px 0px #0000004d, 0px 2px 4px 0px #0000004d",
  "--v2-elevation-floating":
    "0px -0.5px 0px 0px #ffffff0f, 0px 0px 0px 0.5px #ffffff29, 0px 4px 8px 0px #0000004d, 0px 8px 16px 0px #0000004d",
  "--v2-elevation-overlay":
    "0px -0.5px 0px 0px #ffffff0f, 0px 0px 0px 0.5px #ffffff29, 0px 8px 16px 0px #0000004d, 0px 16px 32px 0px #0000004d",
  "--v2-elevation-input":
    "0px -0.5px 0px 0px #ffffff0f, 0px 0px 0px 0.5px #ffffff29, 0px 1px 2px 0px #00000000",
  "--v2-elevation-button-neutral":
    "0px -0.5px 0px 0px #ffffff1a, 0px 0px 0px 0.5px #ffffff33, 0px 1px 2px 0px #00000066",

  // Syntax highlighting tokens (packages/ui/src/styles/theme.css:585-603 & highlight-theme.tsx)
  "--syntax-comment": "#808080",
  "--syntax-string": "#00ceb9",
  "--syntax-keyword": "#aeaeae",
  "--syntax-primitive": "#ffba92",
  "--syntax-operator": "#aeaeae",
  "--syntax-variable": "#fafafa",
  "--syntax-property": "#ff9ae2",
  "--syntax-type": "#ecf58c",
  "--syntax-constant": "#93e9f6",
  "--syntax-punctuation": "#aeaeae",
  "--diffs-bg-add": "rgba(25, 139, 67, 0.14)",
  "--diffs-bg-add-word": "rgba(73, 201, 112, 0.36)",
  "--diffs-bg-del": "rgba(241, 72, 79, 0.14)",
  "--diffs-bg-del-word": "rgba(241, 72, 79, 0.36)",
};

export const OPENCODE_LIGHT_TOKENS: Record<string, string> = {
  ...V2_PRIMITIVES,
  // PiG Roam shell aliases
  "--bg": "#fafafa",
  "--bg-elev": "#ffffff",
  "--bg-subtle": "#f2f2f2",
  "--text": "#161616",
  "--text-muted": "#5c5c5c",
  "--border": "#0000001a",
  "--accent": "#3b5cf6",

  // OpenCode v2 light semantic tokens
  "--v2-background-bg-base": "#ffffff",
  "--v2-background-bg-deep": "#fafafa",
  "--v2-background-bg-layer-01": "#fafafa",
  "--v2-background-bg-layer-02": "#f2f2f2",
  "--v2-background-bg-layer-03": "#eeeeee",
  "--v2-background-bg-layer-04": "#dbdbdb",
  "--v2-background-bg-inverse": "#161616",
  "--v2-background-bg-contrast": "#242424",
  "--v2-background-bg-icon-button-contrast": "#242424",
  "--v2-background-bg-button-neutral": "#ffffff",
  "--v2-background-bg-accent": "#3b5cf6",
  "--v2-background-bg-code-path": "#e2f7fb",

  "--v2-text-text-base": "#161616",
  "--v2-text-text-muted": "#5c5c5c",
  "--v2-text-text-faint": "#808080",
  "--v2-text-text-inverse": "#ffffff",
  "--v2-text-text-contrast": "#ffffff",
  "--v2-text-text-accent": "#3b5cf6",
  "--v2-text-text-accent-hover": "#0b34f4",
  "--v2-text-text-code-accent": "#2c47c8",
  "--v2-text-text-code-path": "#2c47c8",

  "--v2-icon-icon-base": "#3a3a3a",
  "--v2-icon-icon-muted": "#808080",
  "--v2-icon-icon-faint": "#aeaeae",
  "--v2-icon-icon-inverse": "#ffffff",
  "--v2-icon-icon-contrast": "#fafafa",
  "--v2-icon-icon-accent": "#3b5cf6",

  "--v2-border-border-muted": "#00000014",
  "--v2-border-border-base": "#0000001a",
  "--v2-border-border-strong": "#00000033",
  "--v2-border-border-inverse": "#242424",
  "--v2-border-border-focus": "#7698fd",

  "--v2-overlay-simple-overlay-hover": "#0000000a",
  "--v2-overlay-simple-overlay-pressed": "#00000014",
  "--v2-overlay-simple-overlay-scrim": "#00000066",
  "--v2-state-bg-success": "#e7f9ea",
  "--v2-state-fg-success": "#198b43",
  "--v2-state-border-success": "#b8e9c1",
  "--v2-state-bg-warning": "#fefaec",
  "--v2-state-fg-warning": "#cb9f34",
  "--v2-state-border-warning": "#f7e5b5",
  "--v2-state-bg-danger": "#fceceb",
  "--v2-state-fg-danger": "#b82d35",
  "--v2-state-border-danger": "#f2bbb7",
  "--v2-state-bg-info": "#ecf1fe",
  "--v2-state-fg-info": "#3250df",
  "--v2-state-border-info": "#c3d4fd",

  "--v2-agent-plan-solid": "#c83d8b",
  "--v2-agent-build-solid": "#3250df",
  "--v2-agent-explore-solid": "#ac8833",
  "--v2-agent-review-solid": "#198b43",
  "--v2-agent-writer-solid": "#623be2",

  "--v2-elevation-raised":
    "0px 0px 0px 0.5px #0000001f, 0px 1px 2px -1px #00000014, 0px 2px 4px 0px #0000000a",
  "--v2-elevation-floating":
    "0px 0px 0px 0.5px #0000001f, 0px 4px 8px 0px #00000014, 0px 8px 16px 0px #0000000a",
  "--v2-elevation-overlay":
    "0px 0px 0px 0.5px #0000001f, 0px 8px 16px 0px #00000014, 0px 16px 32px 0px #0000000a",
  "--v2-elevation-input":
    "0px 0px 0px 0.5px #00000024, 0px 1px 1.5px 0px #0000001a",
  "--v2-elevation-button-neutral":
    "0px 0px 0px 0.5px #00000024, 0px 1px 1.5px 0px #0000001a",

  // Syntax highlighting tokens (packages/ui/src/styles/theme.css:314-332 & highlight-theme.tsx)
  "--syntax-comment": "#808080",
  "--syntax-string": "#006656",
  "--syntax-keyword": "#5c5c5c",
  "--syntax-primitive": "#fb4804",
  "--syntax-operator": "#5c5c5c",
  "--syntax-variable": "#161616",
  "--syntax-property": "#ed6dc8",
  "--syntax-type": "#596600",
  "--syntax-constant": "#007b80",
  "--syntax-punctuation": "#5c5c5c",
  "--diffs-bg-add": "rgba(73, 201, 112, 0.08)",
  "--diffs-bg-add-word": "rgba(73, 201, 112, 0.25)",
  "--diffs-bg-del": "rgba(241, 72, 79, 0.08)",
  "--diffs-bg-del-word": "rgba(241, 72, 79, 0.25)",
};
