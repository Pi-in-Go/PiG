### Added

- PiG Roam installs on Windows with one PowerShell command, `irm https://raw.githubusercontent.com/Pi-in-Go/PiG/main/apps/pig-roam/install.ps1 | iex`. `pig-roam update` and the app's **Update** button work there too, and the `pig-roam` command is on PATH.

### Fixed

- PiG Roam's setup program for Windows replaces a PiG Roam that is open. It stopped at the file of the running program. <!-- fix: 5241bb2e883973e62f86a93022b0815e003951a1 --> <!-- cause: Windows does not write over the file of a program that runs, and the setup program did not move it aside first -->
