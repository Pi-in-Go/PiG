### Added

- `examples/extensions/bark-notify` is a worked Go factory that pushes an iPhone Bark notification when a run settles. It shows why `agent_settled` is the once-per-run signal instead of `turn_end`, exposes every setting as an extension flag with environment fallbacks, and keeps a send failure to a footer warning so the run keeps its own result.
