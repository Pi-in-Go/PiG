### Fixed

- `/login` now uses the Session’s API-key and registered provider-object methods, including account providers not registered globally. `/logout` lists and removes credentials from the Session’s store. Cancelling a queued sign-in leaves the previous operation intact. <!-- fix: 1d9ca28951 -->
