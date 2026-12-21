### Added

- Consolidate PiG Roam (`apps/pig-roam/`, formerly `apps/piggy`) directly into the `PiG` monorepo as an isolated nested Go workspace module (`./apps/pig-roam` in `go.work`, with `cmd/pig-roam-desktop` kept independent of root `go.work`), including unified 6-language i18n bundles, `ERNDL-1551` settlement/elevation parity, lean path-filtered workflows (`pig-roam-ci.yml`, `pig-roam-mobile.yml`, `pig-roam-release.yml`), and clean `classify-changes.sh` CI separation.

### Changed

- Retire the `apps/piggy` git submodule and `.gitmodules`, update `PORT_MAP_P4.md` generation and drift checks to read `apps/pig-roam/docs/parity/inventory/` in-tree deterministically, and rebrand `Piggy` references to `PiG Roam` (`pig-roam`).
