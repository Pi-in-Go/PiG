module example.com/plan-mode

go 1.26

require (
	github.com/Pi-in-Go/PiG/extensions/sdk v0.9.1-0.20261207162017-607d3ec678c9
	golang.org/x/text v0.41.0
)

replace github.com/Pi-in-Go/PiG/extensions/sdk => ../../../extensions/sdk
