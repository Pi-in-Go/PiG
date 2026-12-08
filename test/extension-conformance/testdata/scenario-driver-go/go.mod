module example.com/scenario-driver-go

go 1.27.0

require (
	github.com/Pi-in-Go/PiG v0.9.1-0.20261207163544-1213a97bbb07
	github.com/Pi-in-Go/PiG/extensions/sdk v0.9.1-0.20261207163544-1213a97bbb07
)

replace github.com/Pi-in-Go/PiG => ../../../..

replace github.com/Pi-in-Go/PiG/extensions/sdk => ../../../../extensions/sdk
