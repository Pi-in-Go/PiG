module github.com/Pi-in-Go/PiG/bench/k8s

go 1.27.0

require (
	github.com/BurntSushi/toml v1.6.0
	github.com/Pi-in-Go/PiG v0.9.6
	go.yaml.in/yaml/v3 v3.0.5
)

require (
	github.com/Pi-in-Go/PiG/extensions/sdk v0.9.6 // indirect
	github.com/gofrs/flock v0.13.0 // indirect
	golang.org/x/mod v0.42.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/text v0.44.0 // indirect
)

replace github.com/Pi-in-Go/PiG => ../..
