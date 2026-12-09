module example.com/benchext10/standalone/bench-ext-07

go 1.26

// Pig resolves the SDK requirement to the version-matched staged SDK at build time.
require (
	example.com/benchext10 v0.9.0
	github.com/Pi-in-Go/PiG/extensions/sdk v0.9.1-0.20261207163544-1213a97bbb07
)

replace example.com/benchext10 => ../..
