### Fixed

- Recognize cross-volume Windows `pi.exe` copies as self-aliases in `--pi-shim=pi`, eliminate ~117 KB of Windows startup allocations before `--version`, and pin Windows locale syscall buffers. <!-- fix: a58fe72c28 --> <!-- cause: upstreamPiPath checked only os.SameFile for Windows cross-volume shim copies, CleanupWindowsStandaloneUpdateBackups ran noderealpath.Eval and os.ReadDir before --version, and GetLocaleInfoEx lacked buffer pinning -->
