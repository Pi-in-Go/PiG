// Exact SVG glyphs from Tabler Icons (MIT) and VS Code Codicons (CC-BY-4.0),
// matching the exact icons used by Hermes Desktop in `src/lib/icons.ts` and `codicon.tsx`.
// Attribution recorded in `NOTICE.md`.

function tabler(body: string, size = 14, strokeWidth = 1.75): string {
  return `<svg xmlns="http://www.w3.org/2000/svg" width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="${strokeWidth}" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${body}</svg>`;
}

function codicon(body: string, size = 14): string {
  return `<svg xmlns="http://www.w3.org/2000/svg" width="${size}" height="${size}" viewBox="0 0 16 16" fill="currentColor" aria-hidden="true">${body}</svg>`;
}

export const ICONS = {
  // Codicons (CC-BY-4.0) — titlebar & sidebar chrome
  sidebarLeft: (s = 14) =>
    codicon(`<path fill-rule="evenodd" clip-rule="evenodd" d="M2 1L1 2v12l1 1h12l1-1V2l-1-1H2zm12 13H7V2h7v12z"/>`, s),
  sidebarRight: (s = 14) =>
    codicon(`<path fill-rule="evenodd" clip-rule="evenodd" d="M2 1L1 2v12l1 1h12l1-1V2l-1-1H2zm0 13V2h7v12H2z"/>`, s),
  swapSides: (s = 14) =>
    codicon(`<path fill-rule="evenodd" clip-rule="evenodd" d="M4.207 15.061L1 11.854v-.707L4.207 7.94l.707.707-2.353 2.354H15v1H2.56l2.354 2.353-.707.707zm7.586-7L15 4.854v-.707L11.793.94l-.707.707 2.353 2.354H1v1h12.44l-2.354 2.353.707.707z"/>`, s),
  settings: (s = 14) =>
    codicon(`<path fill-rule="evenodd" clip-rule="evenodd" d="M9.1 4.4L8.6 2H7.4l-.5 2.4-.7.3-2-1.3-.9.8 1.3 2-.2.7-2.4.5v1.2l2.4.5.3.8-1.3 2 .8.8 2-1.3.8.3.4 2.3h1.2l.5-2.4.8-.3 2 1.3.8-.8-1.3-2 .3-.8 2.3-.4V7.4l-2.4-.5-.3-.8 1.3-2-.8-.8-2 1.3-.7-.2zM9.4 1l.5 2.4L12 2.1l2 2-1.4 2.1 2.4.4v2.8l-2.4.5L14 12l-2 2-2.1-1.4-.5 2.4H6.6l-.5-2.4L4 13.9l-2-2 1.4-2.1L1 9.4V6.6l2.4-.5L2.1 4l2-2 2.1 1.4.4-2.4h2.8zm.6 7c0 1.1-.9 2-2 2s-2-.9-2-2 .9-2 2-2 2 .9 2 2zM8 9c.6 0 1-.4 1-1s-.4-1-1-1-1 .4-1 1 .4 1 1 1z"/>`, s),
  layout: (s = 14) =>
    codicon(`<path fill-rule="evenodd" clip-rule="evenodd" d="M3 2L2 3v10l1 1h4l1-1V3L7 2H3zm0 11V3h4v10H3zm6-11l1-1h3l1 1v4l-1 1h-3L9 6V2zm1 0v4h3V2h-3zM9 9l1-1h3l1 1v4l-1 1h-3l-1-1V9zm1 0v4h3V9h-3z"/>`, s),
  rootFolder: (s = 20) =>
    codicon(`<path fill-rule="evenodd" clip-rule="evenodd" d="M7.71 3h5.79l.5.5v1.5h1.5l.5.5v7l-.5.5h-11l-.5-.5V4.5l.5-.5H6.5V3.5l.5-.5h.71zM7 4H5v8h10V6H8.5l-.5-.5V4H7z"/>`, s),
  // Exact Codicons (CC-BY-4.0) matching upstream SIDEBAR_NAV (`sidebar/index.tsx:213-253`):
  // robot, symbol-misc, comment, files, watch
  newSession: (s = 15) =>
    codicon(`<path fill-rule="evenodd" clip-rule="evenodd" d="M6.5 1h3v1.05A5.002 5.002 0 0 1 13 7v5.5l-.5.5h-9l-.5-.5V7a5.002 5.002 0 0 1 3.5-4.95V1zM8 3a4 4 0 0 0-4 4v5h8V7a4 4 0 0 0-4-4zM6.5 8.5a1 1 0 1 1 0-2 1 1 0 0 1 0 2zm3 0a1 1 0 1 1 0-2 1 1 0 0 1 0 2zM6 10h4v1H6v-1zM1 8h1v3H1V8zm13 0h1v3h-1V8z"/>`, s),
  capabilities: (s = 15) =>
    codicon(`<path fill-rule="evenodd" clip-rule="evenodd" d="M4 2h3l1 1v3L7 7H4L3 6V3l1-1zm0 1v3h3V3H4zm5 0h3l1 1v3l-1 1H9L8 7V4l1-1zm0 1v3h3V4H9zM4 9h3l1 1v3l-1 1H4l-1-1v-3l1-1zm0 1v3h3v-3H4zm5.5 0h2l1.5 1.5v2L11.5 14h-2L8 12.5v-2L9.5 10zm.4 1l-.9.9v1.2l.9.9h1.2l.9-.9v-1.2l-.9-.9H9.9z"/>`, s),
  message: (s = 15) =>
    codicon(`<path fill-rule="evenodd" clip-rule="evenodd" d="M14.5 2h-13l-.5.5v9l.5.5H4v2.5l.854.354L7.707 12H14.5l.5-.5v-9l-.5-.5zm-.5 9H7.5l-.354.146L5 13.293V11.5l-.5-.5H2V3h12v8z"/>`, s),
  artifacts: (s = 15) =>
    codicon(`<path fill-rule="evenodd" clip-rule="evenodd" d="M13.71 4.29l-3-3L10 1H4L3 2v12l1 1h9l1-1V5l-.29-.71zM13 14H4V2h5v4h4v8zm-3-9V2l3 3h-3z"/>`, s),
  cron: (s = 15) =>
    codicon(`<path fill-rule="evenodd" clip-rule="evenodd" d="M5 1h6v1.2A5.002 5.002 0 0 1 13 7a5.002 5.002 0 0 1-2 4v2H5v-2a5.002 5.002 0 0 1-2-4 5.002 5.002 0 0 1 2-4.8V1zm3 2a4 4 0 1 0 0 8 4 4 0 0 0 0-8zm-.5 1.5h1v2.793l1.854 1.853-.708.708L7.5 7.707V4.5z"/>`, s),
  plus: (s = 14) => tabler(`<path d="M12 5l0 14"/><path d="M5 12l14 0"/>`, s),
  cloud: (s = 14) => tabler(`<path d="M6.657 18c-2.572 0 -4.657 -2.007 -4.657 -4.483c0 -2.475 2.085 -4.482 4.657 -4.482c.393 -1.762 1.794 -3.2 3.675 -3.773c1.88 -.572 3.956 -.193 5.444 1c1.488 1.19 2.162 3.007 1.77 4.769h.99c1.913 0 3.464 1.56 3.464 3.486c0 1.927 -1.551 3.487 -3.465 3.487h-11.878"/>`, s),
  dots: (s = 14) => tabler(`<path d="M5 12m-1 0a1 1 0 1 0 2 0a1 1 0 1 0 -2 0"/><path d="M12 12m-1 0a1 1 0 1 0 2 0a1 1 0 1 0 -2 0"/><path d="M19 12m-1 0a1 1 0 1 0 2 0a1 1 0 1 0 -2 0"/>`, s),
  plug: (s = 14) => tabler(`<path d="M9.785 6l8.215 8.215l-2.054 2.054a5.81 5.81 0 1 1 -8.215 -8.215l2.054 -2.054z"/><path d="M4 20l3.5 -3.5"/><path d="M15 4l-3.5 3.5"/><path d="M20 9l-3.5 3.5"/>`, s),
  mic: (s = 14) => tabler(`<path d="M9 2m0 3a3 3 0 0 1 3 -3h0a3 3 0 0 1 3 3v5a3 3 0 0 1 -3 3h0a3 3 0 0 1 -3 -3z"/><path d="M5 10a7 7 0 0 0 14 0"/><path d="M8 21l8 0"/><path d="M12 17l0 4"/>`, s),
  voiceWave: (s = 14) => tabler(`<path d="M2 12h2l2 -5l3 10l3 -8l3 6l2 -3h5"/>`, s),
  command: (s = 12) => tabler(`<path d="M7 9a2 2 0 1 1 2 -2v10a2 2 0 1 1 -2 -2h10a2 2 0 1 1 -2 2v-10a2 2 0 1 1 2 2h-10"/>`, s),
  activity: (s = 12) => tabler(`<path d="M3 12h4l3 8l4 -16l3 8h4"/>`, s),
  alert: (s = 12) => tabler(`<path d="M12 12m-9 0a9 9 0 1 0 18 0a9 9 0 1 0 -18 0"/><path d="M12 8v4"/><path d="M12 16h.01"/>`, s),
  search: (s = 13) => tabler(`<path d="M10 10m-7 0a7 7 0 1 0 14 0a7 7 0 1 0 -14 0"/><path d="M21 21l-6 -6"/>`, s),
  pin: (s = 12) => tabler(`<path d="M15 4.5l-4 4l-4 1.5l-1.5 1.5l7 7l1.5 -1.5l1.5 -4l4 -4"/><path d="M9 15l-4.5 4.5"/><path d="M14.5 4l5.5 5.5"/>`, s),
  folder: (s = 13) => tabler(`<path d="M5 4h4l3 3h7a2 2 0 0 1 2 2v8a2 2 0 0 1 -2 2h-14a2 2 0 0 1 -2 -2v-11a2 2 0 0 1 2 -2"/>`, s),
  file: (s = 13) => tabler(`<path d="M14 3v4a1 1 0 0 0 1 1h4"/><path d="M17 21h-10a2 2 0 0 1 -2 -2v-14a2 2 0 0 1 2 -2h7l5 5v11a2 2 0 0 1 -2 2z"/>`, s),
  gitBranch: (s = 13) => tabler(`<path d="M7 18m-2 0a2 2 0 1 0 4 0a2 2 0 1 0 -4 0"/><path d="M7 6m-2 0a2 2 0 1 0 4 0a2 2 0 1 0 -4 0"/><path d="M17 6m-2 0a2 2 0 1 0 4 0a2 2 0 1 0 -4 0"/><path d="M7 8v8"/><path d="M9 18h6a2 2 0 0 0 2 -2v-8"/>`, s),
  terminal: (s = 13) => tabler(`<path d="M5 7l5 5l-5 5"/><path d="M12 19l7 0"/>`, s),
  chevronRight: (s = 12) => tabler(`<path d="M9 6l6 6l-6 6"/>`, s),
  chevronDown: (s = 12) => tabler(`<path d="M6 9l6 6l6 -6"/>`, s),
  send: (s = 14) => tabler(`<path d="M12 5l0 14"/><path d="M18 11l-6 -6"/><path d="M6 11l6 -6"/>`, s),
  stop: (s = 13) => `<svg xmlns="http://www.w3.org/2000/svg" width="${s}" height="${s}" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><rect x="6" y="6" width="12" height="12" rx="1.5"/></svg>`,
  copy: (s = 13) => tabler(`<path d="M7 7m0 2.667a2.667 2.667 0 0 1 2.667 -2.667h8.666a2.667 2.667 0 0 1 2.667 2.667v8.666a2.667 2.667 0 0 1 -2.667 2.667h-8.666a2.667 2.667 0 0 1 -2.667 -2.667z"/><path d="M4.012 16.737a2.005 2.005 0 0 1 -1.012 -1.737v-10c0 -1.1 .9 -2 2 -2h10c.75 0 1.158 .385 1.5 1"/>`, s),
  refresh: (s = 13) => tabler(`<path d="M20 11a8.1 8.1 0 0 0 -15.5 -2m-.5 -4v4h4"/><path d="M4 13a8.1 8.1 0 0 0 15.5 2m.5 4v-4h-4"/>`, s),
  sun: (s = 14) => tabler(`<path d="M12 12m-4 0a4 4 0 1 0 8 0a4 4 0 1 0 -8 0"/><path d="M3 12h1m8 -9v1m8 8h1m-9 8v1m-6.4 -15.4l.7 .7m12.1 -.7l-.7 .7m0 11.4l.7 .7m-12.1 -.7l-.7 .7"/>`, s),
  moon: (s = 14) => tabler(`<path d="M12 3c.132 0 .263 0 .393 0a7.5 7.5 0 0 0 7.92 12.446a9 9 0 1 1 -8.313 -12.454z"/>`, s),
  check: (s = 13) => tabler(`<path d="M5 12l5 5l10 -10"/>`, s),
  sparkles: (s = 14) => tabler(`<path d="M16 18a2 2 0 0 1 2 2a2 2 0 0 1 2 -2a2 2 0 0 1 -2 -2a2 2 0 0 1 -2 2zm0 -12a2 2 0 0 1 2 2a2 2 0 0 1 2 -2a2 2 0 0 1 -2 -2a2 2 0 0 1 -2 2zm-7 12a6 6 0 0 1 6 -6a6 6 0 0 1 -6 -6a6 6 0 0 1 -6 6a6 6 0 0 1 6 6z"/>`, s),
  layers: (s = 14) => tabler(`<path d="M12 4l-8 4l8 4l8 -4l-8 -4"/><path d="M4 12l8 4l8 -4"/><path d="M4 16l8 4l8 -4"/>`, s),
  globe: (s = 13) => tabler(`<path d="M12 12m-9 0a9 9 0 1 0 18 0a9 9 0 1 0 -18 0"/><path d="M3.6 9h16.8"/><path d="M3.6 15h16.8"/><path d="M11.5 3a17 17 0 0 0 0 18"/><path d="M12.5 3a17 17 0 0 1 0 18"/>`, s),
  shield: (s = 13) => tabler(`<path d="M12 3a12 12 0 0 0 8.5 3a12 12 0 0 1 -8.5 15a12 12 0 0 1 -8.5 -15a12 12 0 0 0 8.5 -3"/>`, s),
  close: (s = 13) => tabler(`<path d="M18 6l-12 12"/><path d="M6 6l12 12"/>`, s),
  brain: (s = 13) => tabler(`<path d="M15.5 13a3.5 3.5 0 0 0 -3.5 3.5v1a3.5 3.5 0 0 0 7 0v-1.8"/><path d="M8.5 13a3.5 3.5 0 0 1 3.5 3.5v1a3.5 3.5 0 0 1 -7 0v-1.8"/><path d="M17.5 16a3.5 3.5 0 0 0 0 -7h-.5"/><path d="M19 9.3v-2.8a3.5 3.5 0 0 0 -7 0"/><path d="M6.5 16a3.5 3.5 0 0 1 0 -7h.5"/><path d="M5 9.3v-2.8a3.5 3.5 0 0 1 7 0v10"/>`, s),
  filter: (s = 13) => tabler(`<path d="M4 4h16v2.172a2 2 0 0 1 -.586 1.414l-4.414 4.414v7l-6 2v-8.5l-4.48 -4.928a2 2 0 0 1 -.52 -1.345v-2.227z"/>`, s),
  arrowDown: (s = 13) => tabler(`<path d="M12 5l0 14"/><path d="M18 13l-6 6"/><path d="M6 13l6 6"/>`, s),
  paperclip: (s = 13) => tabler(`<path d="M15 7l-6.5 6.5a1.5 1.5 0 0 0 3 3l6.5 -6.5a3 3 0 0 0 -6 -6l-6.5 6.5a4.5 4.5 0 0 0 9 9l6.5 -6.5"/>`, s),
  clock: (s = 12) => tabler(`<path d="M12 12m-9 0a9 9 0 1 0 18 0a9 9 0 1 0 -18 0"/><path d="M12 7v5l3 3"/>`, s),
  compass: (s = 12) => tabler(`<path d="M8 16l2 -6l6 -2l-2 6l-6 2"/><path d="M12 12m-9 0a9 9 0 1 0 18 0a9 9 0 1 0 -18 0"/>`, s),
};
