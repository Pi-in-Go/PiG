module example.com/provider-object-go

go 1.27.0

require (
	github.com/Pi-in-Go/PiG v0.9.5
	github.com/Pi-in-Go/PiG/extensions/sdk v0.9.5
)

replace github.com/Pi-in-Go/PiG => ../../../..

replace github.com/Pi-in-Go/PiG/extensions/sdk => ../../../../extensions/sdk
