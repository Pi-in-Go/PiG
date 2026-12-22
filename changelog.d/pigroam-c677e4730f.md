### Added

- Add the responsive Home-first `roam-frame` shell, tabbed workspace panes (`Coding`, `Transcript`, `Files`, `Terminals`), collapsible Inspector, session switcher, and owner-only 43-provider OAuth HTTP bridge (including GitHub Copilot device-code flow, encrypted vault persistence, and Home quick-sign-in cards) for PiG Roam.
- Add `roam_visual.mjs` headless Chromium interaction suite, MyGo `ERNDL-1209` frameless titlebar inset/drag/zoom host bridge, and BREACH-safe static ETag/gzip caching middleware.

### Changed

- Restore the original green pixel-pig logo and `#101c1a` / `#25c99b` dark-teal/green light and dark themes across Home, chrome bar, and modals, format human-readable `Things` kind labels, serialize lazy secrets vault initialization per `Runtime`, wire live interactive plugin controls with fail-closed `401`/`403` handling, harden `install-bun-ci.sh` downloads with curl retries, and optimize `pig-roam-ci.yml` PR Unix runs via `GOWORK=auto go vet`.
