# Authoring a PiG Roam Plugin

A PiG Roam plugin is a directory inside your instance's `plugins/` folder (default `~/.pig-roam/default/plugins/`, or `<isolatedRoot>/data/default/plugins/` when using `--isolated-root`).

## 1. File Layout

```text
my-plugin/
  package.json   # Required: { "name": "@acme/my-plugin", "version": "0.1.0", "type": "module", "private": true }
  web.ts         # Browser UI facet importing "@pig-roam/app/v1/web"
  assets/        # Optional static files served at /plugins/@acme/my-plugin/assets/*
```

## 2. Example `web.ts`

```ts
import { defineFacet, registerView, registerPaletteAction, getShell } from "@pig-roam/app/v1/web";

export default defineFacet(() => {
  const sh = getShell();

  // 1. Top-level / inspector view
  const dView = registerView({
    id: "acme.panel",
    slot: "inspector",
    title: "Acme Panel",
    render(el) {
      el.textContent = "Hello from Acme";
    },
  });

  // 2. Sidebar section
  const dSide = sh.registerSessionSidebarExt({
    id: "acme.sidebar",
    order: 50,
    renderFooter(el) {
      el.textContent = "Acme sidebar footer";
    },
  });

  // 3. Custom transcript entry renderer
  const dEntry = sh.registerEntryRenderer({
    kind: "acme.note",
    render(el, entry) {
      el.textContent = String(entry?.text || "");
    },
  });

  // 4. Command palette action (Cmd+K / Ctrl+K)
  const dCmd = registerPaletteAction({
    id: "acme.command",
    label: "Run Acme Action",
    category: "Acme",
    run() {
      sh.setRoute("coding");
    },
  });

  // 5. Session setting control
  const dSet = sh.registerTranscriptHeaderExt({
    id: "acme.setting",
    renderSettings(el) {
      el.textContent = "Acme setting";
    },
  });

  // Return cleanup so hot reload and removal leave no stale UI
  return () => {
    dView();
    dSide();
    dEntry();
    dCmd();
    dSet();
  };
});
```

## 3. Apply, Hot Reload, Rollback & Remove

- **Load without restart**: click **Plugins · Apply** in the top bar or run `POST /api/plugins/apply` (or `pig-roam apply`).
- **Hot reload**: edit `web.ts` and run Apply again; Chord compiles a new content-hashed bundle and swaps it live.
- **Fault isolation**: syntax or build errors fail the apply and report the error in `/api/plugins` without taking down the server; runtime render errors in a view are caught in a `role="alert"` error box with collapsible details.
- **Remove**: delete the plugin directory and run Apply again to restore the stock UI.
