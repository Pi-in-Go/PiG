module example.com/session-graph-go

go 1.27.0

require (
	github.com/Pi-in-Go/PiG v0.9.6
	github.com/Pi-in-Go/PiG/extensions/sdk v0.9.6
)

replace github.com/Pi-in-Go/PiG => ../../../..

replace github.com/Pi-in-Go/PiG/extensions/sdk => ../../../../extensions/sdk
