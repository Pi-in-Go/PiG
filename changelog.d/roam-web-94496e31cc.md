### Fixed

- PiG Roam loads the embedded plugin page instead of a blank screen and uses the PiG Roam address for browser sign-in and sign-out. <!-- fix: 94496e31cc --> <!-- cause: The page requested assets from the server root and the browser host generated retired sign-in paths. --> <!-- tests: TestHandlerPerRequestCSPNonceAndHeaders, TestWebHost -->
