# `chord/sdk-blood` — Bloodlang v0.0.28 Chord SDK for PiG Roam

Pure-Bloodlang (`v0.0.28`) SDK for building standalone PiG Roam plugins over `chord/next/link` protocol v6 (`StreamLink` + `BinaryCodec`) with zero Node.js dependency.

## Wire Protocol

- **Framing (`src/stream_link.blood`)**: 4-byte unsigned big-endian length prefix (`<= 64 MiB`) over `std.sys.Stdio` (`stdin`/`stdout`), matching `chord/sdk/stdio_link.go`.
- **Codec (`src/codec.blood`)**: Full `chord/next/link` `BinaryCodec` (protocol v6) covering all 21 message kinds (`hello`, `hold`, `release`, `call`, `abort`, `bound`, `state`, `failed`, `result`, `error`, `gone`, `retry`, `loading`, `ack`, `closed`, `ping`, `pong`, `revoke`, `event`, `follow`, `principal`), origin/trace/old flags, LEB128 varints, parts, payloads with byte segments, UUID incarnations, and 8-byte fingerprints.
- **High-Level SDK (`src/sdk.blood`)**:
  - `define_facet(contract_type: str) -> Facet`
  - `serve(mut facet: Facet, method_name: str, handler: fn(str) -> Result<str, PluginError>)`
  - `serve_state(mut facet: Facet, state_name: str, value_json: str)`
  - `serve_event(mut facet: Facet, event_name: str)`
  - `contribute(mut facet: Facet, target: str, payload_json: str)`
  - `run_stdio(plugin: Plugin)` — performs the protocol v6 `hello` handshake, dispatches `hold`/`bound`, `call`/`result`/`error`, `follow`/`event`, `ping`/`pong`, and `release` until EOF.

## Running Tests

```sh
blood test
```
