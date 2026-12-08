### Fixed
- Keep opaque custom entry bodies out of native session replay, token accounting, and default compaction. Explicit history reads and registered compaction hooks still receive the complete payloads. <!-- fix: 9248598252 -->
