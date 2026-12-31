### Fixed

- A provider stream observer installed on a Session’s Agent now receives events even when no extension subscribes. Replacing the observer clears its predecessor’s `ProviderStreamEventWanted` hint for the next run. <!-- fix: e31190e119 -->
