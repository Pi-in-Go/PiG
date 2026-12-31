### Fixed

- Buffon comparisons of two PiG builds now use equal-length working directory names so one build does not send longer requests just because of its label. <!-- fix: fa2bcddd8a --> <!-- cause: Buffon included the arm name in the working directory sent as part of the prompt. Different name lengths increased the measured request size for one build. --> <!-- tests: automation/perf/buffon/test_buffon_lane.py -->
