### Changed

- Child sessions created by `createAgentSession` now share one extension process per cell and working directory within a pig process, matching Pi's shared extension module model while keeping each session's extension instance and state (D671).
