### Fixed

- PiG Roam workers can open their session choices and report runnable background tasks even without an active turn or a scheduled wake. The start pass keeps those sessions pending until the work ends. <!-- fix: 129187152e -->
- PiG Roam exports the full chat and counts all visible entries during compaction. Editing an older message keeps the preceding history, and renaming or pinning a chat no longer hides its latest message from a limited view. <!-- fix: d8273638b7 -->
