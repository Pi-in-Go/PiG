### Fixed
- Guard PiG Roam v2 bundled web UI route `/_v2/` to `GET`/`HEAD` requests (`405 Method Not Allowed` otherwise) and allowlist the historical test token fixture in `.gitleaks.toml`. <!-- fix: 89f492689f --> <!-- cause: handleV2WebUI omitted a method guard required by closure route checks and an earlier commit contained a synthetic test token literal --> <!-- tests: TestUIRouteClosure -->

### Added
- Wire PiG Roam v2 pluggable transport mesh (`lan`, `proxy`, `tailscale`, `iroh`), 4-lane isolation policy, `/api/v2/transport/status` and `/api/v2/transport/pair` endpoints, `/_v2/` bundled React 19 web UI, and CLI transport flags into the server and CLI.
