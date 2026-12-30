### Changed
- Reduced subprocess extension `message_update` dispatch CPU by 2.2x–9.9x and heap allocations by 57%–80% by eliminating reflection and per-chunk state/delta allocations (#429).
