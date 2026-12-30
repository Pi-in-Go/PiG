### Fixed
- Retry `BackupBinary` rename in the PiG Roam Windows NSIS installer when Windows Defender/SmartScreen briefly holds the freshly installed binary, and terminate the background test server in `windows-test.ps1`'s `finally` block. <!-- fix: 80b4ea8ccf --> <!-- cause: single-shot Rename failed with exit code 3 under transient Windows antivirus file locks during upgrade tests -->
