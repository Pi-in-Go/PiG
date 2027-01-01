### Fixed

- PiG Roam returns a sign-in URL for LAN and Tailscale connections instead of implying that opening the URL grants a role. Browser links use a configured public URL or an available web address, never an Iroh endpoint. <!-- fix: cbc44adf6a --> <!-- cause: The server treated navigation links like redeemable pairing tokens and included non-web endpoints in browser addresses. --> <!-- tests: TestTransportLANPairingURLNavigationAndSignInBoundary, TestTransportPublicAddressValidationAndPrecedence, TestRoamV2TransportStatusAndPairing -->
