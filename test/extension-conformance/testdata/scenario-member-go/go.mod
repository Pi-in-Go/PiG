module example.com/scenario-member-go

go 1.27.0

require (
	github.com/Pi-in-Go/PiG v0.9.1-0.20261207162017-607d3ec678c9
	github.com/Pi-in-Go/PiG/extensions/sdk v0.9.1-0.20261207162017-607d3ec678c9
)

replace github.com/Pi-in-Go/PiG => ../../../..

replace github.com/Pi-in-Go/PiG/extensions/sdk => ../../../../extensions/sdk
