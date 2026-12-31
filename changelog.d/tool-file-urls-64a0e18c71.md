### Fixed

- File tools now report the same alternate `file:` URL as Pi when a filename matches a different spelling, including URLs with `localhost`, dot segments or empty fragments. <!-- fix: 64a0e18c71 --> <!-- cause: Alternate filenames were serialized with different URL normalization rules from the original lookup. --> <!-- tests: TestFileURLCandidatesMatchPi, TestEditFileURLReportsTheResolvedSpelling -->
