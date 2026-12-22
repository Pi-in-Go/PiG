// First-party SVG icon glyphs ported from dsh-da0d984 (MIT):
//   packages/client/ui-primitives/src/client/icons/artwork.ts
// Omits all official brand whale assets (ui-brand-official) per BRAND_GUIDELINES.md.

export function svgIcon(name: IconName, size = 16, strokeWidth = 1.2): string {
  const def = ICONS[name];
  const vb = def.vb ?? "0 0 16 16";
  return `<svg xmlns="http://www.w3.org/2000/svg" width="${size}" height="${size}" viewBox="${vb}" fill="none" stroke-width="${strokeWidth}" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${def.body}</svg>`;
}

interface IconDef {
  vb?: string;
  body: string;
}

const ICONS = {
  "panel-left": {
    body: `<path vector-effect="non-scaling-stroke" d="M13.5 1.5H2.5C1.94772 1.5 1.5 1.94772 1.5 2.5V13.5C1.5 14.0523 1.94772 14.5 2.5 14.5H13.5C14.0523 14.5 14.5 14.0523 14.5 13.5V2.5C14.5 1.94772 14.0523 1.5 13.5 1.5Z" stroke="currentColor"/><path vector-effect="non-scaling-stroke" d="M5.5 1.5V14.5" stroke="currentColor"/>`,
  },
  "panel-right": {
    body: `<path vector-effect="non-scaling-stroke" d="M13.5 1.5H2.5C1.94772 1.5 1.5 1.94772 1.5 2.5V13.5C1.5 14.0523 1.94772 14.5 2.5 14.5H13.5C14.0523 14.5 14.5 14.0523 14.5 13.5V2.5C14.5 1.94772 14.0523 1.5 13.5 1.5Z" stroke="currentColor"/><path vector-effect="non-scaling-stroke" d="M10.5 1.5V14.5" stroke="currentColor"/>`,
  },
  "new-chat": {
    body: `<path vector-effect="non-scaling-stroke" d="M2.37 11.25C1.59 9.89 1.32 8.3 1.62 6.76C1.92 5.22 2.76 3.84 4 2.88C5.23 1.91 6.77 1.43 8.34 1.51C9.9 1.59 11.39 2.24 12.51 3.32C13.64 4.41 14.34 5.87 14.48 7.43C14.61 8.99 14.18 10.55 13.26 11.82C12.34 13.09 10.99 13.98 9.46 14.33C8.19 14.63 6.86 14.53 5.65 14.06C5.17 13.87 4.77 13.49 4.27 13.4C3.67 13.28 2.95 13.56 2.04 14.33" stroke="currentColor"/><path vector-effect="non-scaling-stroke" d="M8 5.25V10.75M5.25 8H10.75" stroke="currentColor"/>`,
  },
  "plugins": {
    vb: "-.5 -.5 17 17",
    body: `<path d="M8 1.75L10.2 3.95L8 6.15L5.8 3.95L8 1.75Z" stroke="currentColor"/><path d="M8 9.85L10.2 12.05L8 14.25L5.8 12.05L8 9.85Z" stroke="currentColor"/><path d="M1.75 8L3.95 5.8L6.15 8L3.95 10.2L1.75 8Z" stroke="currentColor"/><path d="M9.85 8L12.05 5.8L14.25 8L12.05 10.2L9.85 8Z" stroke="currentColor"/>`,
  },
  "clock": {
    body: `<circle vector-effect="non-scaling-stroke" cx="8" cy="8" r="6.5" stroke="currentColor"/><path vector-effect="non-scaling-stroke" d="M8 4V8.5L11 10" stroke="currentColor"/>`,
  },
  "apps-add": {
    body: `<rect x="2" y="2" width="4.5" height="4.5" rx="1" stroke="currentColor"/><rect x="2" y="9.5" width="4.5" height="4.5" rx="1" stroke="currentColor"/><rect x="9.5" y="9.5" width="4.5" height="4.5" rx="1" stroke="currentColor"/><path d="M11.75 2.25V6.25M9.75 4.25H13.75" stroke="currentColor"/>`,
  },
  "search": {
    body: `<circle vector-effect="non-scaling-stroke" cx="6.59" cy="6.49" r="5.37" stroke="currentColor"/><path vector-effect="non-scaling-stroke" d="M10.3 10.39L14.78 14.87" stroke="currentColor"/>`,
  },
  "filter": {
    body: `<path d="M2 4H14M4.5 8H11.5M6.5 12H9.5" stroke="currentColor"/>`,
  },
  "folder-add": {
    body: `<path d="M1.5 3.5C1.5 2.67 2.17 2 3 2H5.8L7.4 3.5H13C13.83 3.5 14.5 4.17 14.5 5V7.5M1.5 3.5V12.5C1.5 13.33 2.17 14 3 14H8.5" stroke="currentColor"/><path d="M12 9.5V14.5M9.5 12H14.5" stroke="currentColor"/>`,
  },
  "folder-open": {
    body: `<path vector-effect="non-scaling-stroke" d="M12.4 13.6H2.05C1.5 13.6 1.05 13.15 1.05 12.6V3.4C1.05 2.85 1.5 2.4 2.05 2.4H4.77C5.01 2.4 5.25 2.49 5.43 2.65L6.94 3.99C7.12 4.15 7.36 4.24 7.6 4.24H12.4C12.95 4.24 13.4 4.69 13.4 5.24V7.17" stroke="currentColor"/><path vector-effect="non-scaling-stroke" d="M2.56 7.94C2.68 7.5 3.07 7.19 3.53 7.19H13.65C14.31 7.19 14.78 7.82 14.62 8.45L13.44 12.86C13.32 13.29 12.93 13.6 12.47 13.6H2.35C1.69 13.6 1.22 12.98 1.38 12.34L2.56 7.94Z" fill="currentColor" fill-opacity="0.14" stroke="currentColor"/>`,
  },
  "folder-close": {
    body: `<path vector-effect="non-scaling-stroke" d="M1.5 3.11C1.5 2.56 1.95 2.11 2.5 2.11H5.43C5.68 2.11 5.91 2.2 6.1 2.36L7.72 3.79C7.9 3.95 8.13 4.04 8.38 4.04H13.5C14.05 4.04 14.5 4.49 14.5 5.04V12.89C14.5 13.44 14.05 13.89 13.5 13.89H2.5C1.95 13.89 1.5 13.44 1.5 12.89V3.11Z" stroke="currentColor"/><path vector-effect="non-scaling-stroke" d="M3.64 7.67H12.36" stroke="currentColor"/>`,
  },
  "ellipsis": {
    body: `<circle cx="3" cy="8" r="1" fill="currentColor"/><circle cx="8" cy="8" r="1" fill="currentColor"/><circle cx="13" cy="8" r="1" fill="currentColor"/>`,
  },
  "settings": {
    vb: ".5 .5 15 15",
    body: `<circle vector-effect="non-scaling-stroke" cx="8" cy="8" r="2" stroke="currentColor"/><path vector-effect="non-scaling-stroke" d="M8 2.2V3.8M8 12.2V13.8M2.2 8H3.8M12.2 8H13.8M3.9 3.9L5 5M11 11L12.1 12.1M12.1 3.9L11 5M5 11L3.9 12.1" stroke="currentColor"/>`,
  },
  "chevron-down": {
    vb: "1 1 14 14",
    body: `<path vector-effect="non-scaling-stroke" d="M4 6L7.29 9.29C7.68 9.68 8.32 9.68 8.71 9.29L12 6" stroke="currentColor"/>`,
  },
  "chevron-right": {
    vb: "1 1 14 14",
    body: `<path vector-effect="non-scaling-stroke" d="M6 12L9.29 8.71C9.68 8.32 9.68 7.68 9.29 7.29L6 4" stroke="currentColor"/>`,
  },
  "chevron-up": {
    vb: "1 1 14 14",
    body: `<path vector-effect="non-scaling-stroke" d="M12 10L8.71 6.71C8.32 6.32 7.68 6.32 7.29 6.71L4 10" stroke="currentColor"/>`,
  },
  "plus": {
    body: `<path vector-effect="non-scaling-stroke" d="M8 2.5V13.5M2.5 8H13.5" stroke="currentColor"/>`,
  },
  "close": {
    body: `<path vector-effect="non-scaling-stroke" d="M3 3L13 13M13 3L3 13" stroke="currentColor"/>`,
  },
  "send": {
    body: `<path vector-effect="non-scaling-stroke" d="M8 13.5V2.5M3.5 7L8 2.5L12.5 7" stroke="currentColor"/>`,
  },
  "stop": {
    body: `<rect x="3" y="3" width="10" height="10" rx="1.5" fill="currentColor"/>`,
  },
  "copy": {
    body: `<rect vector-effect="non-scaling-stroke" x="2" y="4.5" width="9.5" height="9.5" rx="1.8" stroke="currentColor"/><path vector-effect="non-scaling-stroke" d="M5 4.5V3.5C5 2.67 5.67 2 6.5 2H12.5C13.33 2 14 2.67 14 3.5V9.5C14 10.33 13.33 11 12.5 11H11.5" stroke="currentColor"/>`,
  },
  "check": {
    body: `<path vector-effect="non-scaling-stroke" d="M2.5 8.5L5.8 11.8L13.5 4" stroke="currentColor"/>`,
  },
  "like": {
    body: `<path vector-effect="non-scaling-stroke" d="M5 7V13.5H2.8C2.36 13.5 2 13.14 2 12.7V7.8C2 7.36 2.36 7 2.8 7H5ZM5 7L7.5 2.5C8.3 2.5 9 3.2 9 4V6.5H12.5C13.3 6.5 13.9 7.2 13.7 8L12.7 12.5C12.55 13.1 12 13.5 11.4 13.5H5" stroke="currentColor"/>`,
  },
  "dislike": {
    body: `<path vector-effect="non-scaling-stroke" d="M11 9V2.5H13.2C13.64 2.5 14 2.86 14 3.3V8.2C14 8.64 13.64 9 13.2 9H11ZM11 9L8.5 13.5C7.7 13.5 7 12.8 7 12V9.5H3.5C2.7 9.5 2.1 8.8 2.3 8L3.3 3.5C3.45 2.9 4 2.5 4.6 2.5H11" stroke="currentColor"/>`,
  },
  "branch": {
    body: `<circle cx="4" cy="3.5" r="1.5" stroke="currentColor"/><circle cx="12" cy="3.5" r="1.5" stroke="currentColor"/><circle cx="4" cy="12.5" r="1.5" stroke="currentColor"/><path d="M4 5V11M12 5C12 8.5 4 7.5 4 11" stroke="currentColor"/>`,
  },
  "database": {
    body: `<ellipse cx="8" cy="3.8" rx="5.5" ry="2.1" stroke="currentColor"/><path d="M2.5 3.8V12.2C2.5 13.36 4.96 14.3 8 14.3C11.04 14.3 13.5 13.36 13.5 12.2V3.8M2.5 8C2.5 9.16 4.96 10.1 8 10.1C11.04 10.1 13.5 9.16 13.5 8" stroke="currentColor"/>`,
  },
  "gauge": {
    body: `<path d="M3.4 13.1A6.5 6.5 0 1 1 12.6 13.1" stroke="currentColor"/><path d="M8 8.5L11.5 5" stroke="currentColor"/><circle cx="8" cy="8.5" r="1.1" fill="currentColor"/>`,
  },
  "terminal": {
    body: `<path vector-effect="non-scaling-stroke" d="M2.5 3.5L7 8L2.5 12.5M8.5 12.5H13.5" stroke="currentColor"/>`,
  },
  "file": {
    body: `<path vector-effect="non-scaling-stroke" d="M3.5 2H9.5L13 5.5V13.5C13 13.78 12.78 14 12.5 14H3.5C3.22 14 3 13.78 3 13.5V2.5C3 2.22 3.22 2 3.5 2Z" stroke="currentColor"/><path vector-effect="non-scaling-stroke" d="M9.5 2V5.5H13" stroke="currentColor"/>`,
  },
  "files-diff": {
    body: `<path vector-effect="non-scaling-stroke" d="M4.5 4.5V3C4.5 2.17 5.17 1.5 6 1.5H13C13.83 1.5 14.5 2.17 14.5 3V10C14.5 10.83 13.83 11.5 13 11.5H11.5" stroke="currentColor"/><rect vector-effect="non-scaling-stroke" x="1.5" y="4.5" width="10" height="10" rx="1.5" stroke="currentColor"/><path vector-effect="non-scaling-stroke" d="M4.75 8H8.25M6.5 6.25V9.75M4.75 12H8.25" stroke="currentColor"/>`,
  },
  "shield": {
    body: `<path vector-effect="non-scaling-stroke" d="M8 1.5L13.5 3.8V7.8C13.5 11.2 11.1 13.6 8 14.5C4.9 13.6 2.5 11.2 2.5 7.8V3.8L8 1.5Z" stroke="currentColor"/><path vector-effect="non-scaling-stroke" d="M5.5 8.2L7.2 9.9L10.8 6.3" stroke="currentColor"/>`,
  },
  "think": {
    body: `<circle cx="8" cy="8" r="1.4" fill="currentColor"/><ellipse cx="8" cy="8" rx="6" ry="2.6" transform="rotate(45 8 8)" stroke="currentColor"/><ellipse cx="8" cy="8" rx="6" ry="2.6" transform="rotate(-45 8 8)" stroke="currentColor"/>`,
  },
  "checklist": {
    body: `<circle cx="3.75" cy="4.5" r="1.5" stroke="currentColor"/><path d="M7.5 4.5H13.5" stroke="currentColor"/><circle cx="3.75" cy="11.5" r="1.5" stroke="currentColor"/><path d="M7.5 11.5H13.5" stroke="currentColor"/>`,
  },
  "globe": {
    body: `<circle cx="8" cy="8" r="6" stroke="currentColor"/><path d="M2.2 8H13.8M8 2C9.8 4 9.8 12 8 14M8 2C6.2 4 6.2 12 8 14" stroke="currentColor"/>`,
  },
  "sun": {
    body: `<circle cx="8" cy="8" r="3.4" stroke="currentColor"/><path d="M8 1.5V3M8 13V14.5M1.5 8H3M13 8H14.5M3.4 3.4L4.5 4.5M11.5 11.5L12.6 12.6M12.6 3.4L11.5 4.5M4.5 11.5L3.4 12.6" stroke="currentColor"/>`,
  },
  "moon": {
    body: `<path d="M13.5 9.2A5.8 5.8 0 0 1 6.8 2.5A6 6 0 1 0 13.5 9.2Z" stroke="currentColor"/>`,
  },
  "monitor": {
    body: `<rect x="1.5" y="2.5" width="13" height="9.5" rx="1.2" stroke="currentColor"/><path d="M5 14.2H11" stroke="currentColor"/>`,
  },
  "session-panel": {
    body: `<rect x="2" y="2" width="12" height="12" rx="1.8" stroke="currentColor"/><path d="M5 5.5H11M5 8H11M5 10.5H8.5" stroke="currentColor"/>`,
  },
  "preset": {
    body: `<circle cx="8" cy="4.2" r="1.8" stroke="currentColor"/><circle cx="4" cy="11.5" r="1.8" stroke="currentColor"/><circle cx="12" cy="11.5" r="1.8" stroke="currentColor"/><path d="M7 5.8L5 9.8M9 5.8L11 9.8M5.8 11.5H10.2" stroke="currentColor"/>`,
  },
  "warning": {
    body: `<circle cx="8" cy="8" r="6.5" stroke="currentColor"/><path d="M8 4.5V9M8 11V11.6" stroke="currentColor"/>`,
  },
  "pin": {
    body: `<path d="M5.5 2.5H10.5L9.8 6.5L12 8.7V10H4V8.7L6.2 6.5L5.5 2.5ZM8 10V14.2" stroke="currentColor"/>`,
  },
  "trash": {
    body: `<path d="M2 4H14M5.5 4V2.5H10.5V4M3.5 4L4.2 13.5H11.8L12.5 4" stroke="currentColor"/>`,
  },
  "edit": {
    body: `<path d="M8.5 2.5H3.5C2.67 2.5 2 3.17 2 4V12.5C2 13.33 2.67 14 3.5 14H12C12.83 14 13.5 13.33 13.5 12.5V7.5M8 8L13.8 2.2" stroke="currentColor"/>`,
  },
  "fullscreen": {
    body: `<path d="M2 10V14H6M14 6V2H10M9.5 6.5L14 2M6.5 9.5L2 14" stroke="currentColor"/>`,
  },
  "wrap": {
    body: `<path d="M2 4H14M2 8H11.5C12.88 8 14 9.12 14 10.5C14 11.88 12.88 13 11.5 13H9.5M11 11.5L9.5 13L11 14.5M2 12H6.5" stroke="currentColor"/>`,
  },
  "keyboard": {
    body: `<rect x="1.5" y="3.5" width="13" height="9" rx="1.5" stroke="currentColor"/><path d="M4 6.5H5M7 6.5H9M11 6.5H12M4 9.5H12" stroke="currentColor"/>`,
  },
  "remote": {
    body: `<rect x="4" y="1.8" width="8" height="12.4" rx="1.6" stroke="currentColor"/><path d="M7 11.8H9" stroke="currentColor"/>`,
  },
  "share": {
    body: `<path vector-effect="non-scaling-stroke" d="M14 7.8L8.5 2.3V5.2C3.6 5.2 1.6 10 1.6 13.3C5.3 9.8 8.2 10.2 8.5 10.2V13.7L14 7.8Z" stroke="currentColor"/>`,
  },
  "context-ring": {
    body: `<circle cx="8" cy="8" r="5.5" stroke="currentColor" stroke-opacity="0.3" stroke-width="1.6"/><circle cx="8" cy="8" r="5.5" stroke="currentColor" stroke-width="1.6" stroke-dasharray="34.5" stroke-dashoffset="33" transform="rotate(-90 8 8)"/>`,
  },
} as const satisfies Record<string, IconDef>;

export type IconName = keyof typeof ICONS;
