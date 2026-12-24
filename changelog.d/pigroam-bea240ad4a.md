### Added

- Add installers for PiG Roam (`apps/pig-roam/install.sh`, a Windows setup program and a disk image) and `pig-roam setup`, which fetches Node.js and the `pig` agent when they are missing.
- Add `pig-roam update` and an Update button in the owner's top bar. Both run the installer against the copy in use, check the download against `SHA256SUMS`, and leave the copy as it is on a failure. `PI_SKIP_VERSION_CHECK`, `PI_OFFLINE` and `PIG_OFFLINE` stop the check.
- Add support for plugins written for the upstream app's page. React is served only while such a plugin is on.

### Changed

- Match the look, layout and wording of the upstream app across the stock page. `apps/pig-roam/docs/parity/DIVERGENCES.md` lists what still differs.
- Keep a run going when its page closes, and hold messages sent during a run until it ends.
- Ask the owner to sign in on the same computer too. The desktop app and the owner link sign in by themselves.
