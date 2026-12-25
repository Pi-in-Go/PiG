### Changed

- Extensions that share a process now answer `before_agent_start`, `tool_call` and `turn_end` in one request to PiG instead of one request per extension, in TypeScript, Go, Python, Rust and Lisp. In a session of 200 turns with ten extensions that only watch these events, a turn runs 93% fewer instructions than before; with Pi's own example extensions it runs 37% fewer. Extensions that edit the prompt options in every turn gain 61%, and extensions that return a value from `turn_end` gain little (D20).
- A TypeScript extension's `turn_end` handler that does not read `event.context` no longer costs a copy of the session.
- When a shared process exits without naming the extension that ended it, PiG restarts its extensions and quarantines none of them.
