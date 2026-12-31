### Fixed

- PiG Roam reports the tools allowed by the live harness registry instead of listing example tools. Direct tools keep their caller restrictions when the registry changes. <!-- fix: 801ee8dd93 --> <!-- cause: The endpoint constructed an example registry and the installer discarded caller restrictions for direct tools. --> <!-- tests: TestP4HarnessToolsReflectsLiveDurableRegistry, TestToolAllowlistAndReply, TestSendersAndInstalledTool -->
