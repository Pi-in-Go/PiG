### Changed

- Child sessions created by `createAgentSession` now share one extension process per cell and working directory within one top-level session tree, matching Pi's shared extension module model while keeping each session's extension instance and state (D671). Ordinary runs and `--listen-share-extensions` share across the pig process; default `--listen` scopes child sharing to each connection's root session and descendants, so two connections never share child cells or module state (D232).
