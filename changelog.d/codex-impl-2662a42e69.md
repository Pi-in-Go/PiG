### Added

- The Node extension runtime ships Pi's Codex Responses module as `@earendil-works/pi-ai`'s `api/openai-codex-responses.impl.js`, beside the D74 stand-in, so an extension that derives its own Codex provider from Pi's source text (pi-cliproxyapi-provider) finds Pi's module instead of failing to load or patching another Pi installed on the machine (#677). Nothing in PiG imports it; its Codex `originator` is PiG's (D26).
