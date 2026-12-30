### Changed
- Isolate external `pig` CLI harness runs in PiG Roam with `--no-extensions` by default (matching upstream `apps/roam`'s clean extension boundary), with an explicit `allowUserCliExtensions` opt-in in `pi.json` and live diagnostics on `/api/fleet` and `/api/p4/harness/tools`.
