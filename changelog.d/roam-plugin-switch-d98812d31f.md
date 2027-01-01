### Fixed

- PiG Roam: a plugin listed in `plugins.off` in `pi.json` does not run. Its server, worker and web parts ran although the plugin was switched off. <!-- fix: d98812d31f --> <!-- cause: the switch filtered the status list and never reached the plugin hosts --> <!-- tests: TestPluginFileSwitches -->
