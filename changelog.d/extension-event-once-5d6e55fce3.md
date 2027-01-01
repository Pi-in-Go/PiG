### Changed

- Turns with several extensions are faster, most of all in long sessions: extensions that share a runtime get each event once instead of once per extension. With ten extensions, a turn takes about 30% less time than in 0.9.5, in TypeScript and in Go. Extensions need no change.
