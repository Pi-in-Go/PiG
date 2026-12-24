# PiG Roam Plugins

PiG Roam's web UI and backend extensions are assembled from plugins compiled at runtime by esbuild through Chord.

- **Built-in plugins** live under `<dataDir>/builtin-plugins/`.
- **User plugins** live under `<dataDir>/plugins/` (default `~/.pig-roam/default/plugins/`).

Plugins written for upstream's page import `@earendil-works/pi-roam/v1` (earlier `@earendil-works/p4/v1`) and most draw with React. The page part of such a plugin runs here without changes, as far as it uses what this app serves:

- Commands, page holds, translations and parts beside, in the footer of and under the message box work.
- Parts that replace or sit in other places of the page (an answer's foot, file viewers, settings, a session's side) are not drawn yet.
- A server or session part that imports from `@earendil-works` does not start.

The page loads upstream's library, with React, only while such a plugin is on. It is a separate file, so a page without these plugins has none of it. Like every plugin, one of these runs with your access once it is on: turn on only what you trust.

A new plugin for this app imports from `@pig-roam/app/v1` and `@pig-roam/app/v1/web` and draws with DOM calls.

## Directory Layout

Each plugin is a directory containing `package.json` plus one or more entrypoints:

```text
my-plugin/
  package.json   # Required: { "name": "@scope/my-plugin", "type": "module", "private": true }
  web.ts         # Optional browser UI facet (imports "@pig-roam/app/v1/web")
  server.ts      # Optional server facet (imports "@pig-roam/app/v1")
  harness.json   # Optional harness manifest (binds a local CLI binary)
  assets/        # Optional static files served at /plugins/<pluginName>/assets/*
```
## Browser Plugin API (`@pig-roam/app/v1/web`)

A `web.ts` file exports `default defineFacet((host) => { ... })`. Returning a cleanup function disposes registrations on hot reload or removal.

Common helpers:

- `registerView({ id, slot, title, order?, render })` — contribute a view to `chrome`, `layout`, `home`, `sidebar`, `main`, `inspector`, `transcript`, or `composer`. On Home and Coding, `chrome` stands in the title bar and `layout` under the page, `home` under Home, `sidebar` over the sidebar's foot, `main` under what Coding starts, `transcript` over the chat and `composer` under its message field; `inspector` is a view of its own, in the inspector and in Search. A view goes, its cleanup run, when its plugin does.
- `registerTheme(tokens)` — override CSS custom properties on `:root`.
- `registerPaletteAction({ id, label, category, shortcut?, keywords?, run })` — add an entry to the `Cmd+K` command palette.
- `registerSkin(spec)` — register a replaceable UI skin:
  - `id`, `label`, `description?`, `harnessId?`
  - `tokens?: { dark?: Record<string, string>; light?: Record<string, string> }`
  - `css?: string` (adopted via constructable `CSSStyleSheet` with CSP nonce fallback)
  - `slots?: Partial<Record<SlotName, (el, ctx) => void | (() => void)>>`
  - `routes?: Array<{ id, label, render }>`
- `listSkins()`, `getActiveSkin()`, `setActiveSkin(id | null)` — inspect or switch the active skin (persisted in `localStorage`).
- `renderBrandMark(container?, opts?)` — render PiG's brand mark. If a skin replaces `chrome` without calling `renderBrandMark`, PiG Roam keeps the brand mark visible automatically.
- `shell.pluginAssetUrl(pluginName, assetPath)` — build `/plugins/<pluginName>/assets/<assetPath>` URLs for fonts, images, and license files shipped under `<pluginDir>/assets/`.

For the full skin shell state, interactive approval/clarify/form actions, structured transcript fields, session mutation actions, and `--isolated-root` usage, see [docs/skin-shell-api.md](./skin-shell-api.md).
## Harness Manifest (`harness.json`)

A plugin directory may include `harness.json` to expose an installed CLI binary to `/api/fleet` and `/api/chat/stream`:

```json
{
  "id": "pig-example-skin",
  "label": "Example Skin Harness",
  "binary": "pig-example-skin",
  "args": ["--skin-example"],
  "description": "Optional description",
  "capabilities": ["cli", "json-stream"],
  "accent": "#38bdf8"
}
```

- `id`, `label`, and `binary` (bare executable name, no path separators) are required.
- Invalid manifests are reported in `GET /api/plugins` (`status: "error"`, `harnessError`) without failing the server.
- When an active skin declares `harnessId`, PiG Roam selects that harness if installed, or displays which harness is missing and keeps the current one.

## Installing and Applying an Example

Copy one of the checked-in examples into your instance's `plugins/` directory and apply:

```bash
cp -R examples/plugins/hello ~/.pig-roam/default/plugins/hello
pig-roam apply
```

Remove the directory and run `pig-roam apply` again to unload it cleanly. See:

- `examples/plugins/hello/` — view, theme tokens, and palette action.
- `examples/plugins/skin-example/` — skin replacing `chrome` and `layout`, extra route, and `harness.json`.
