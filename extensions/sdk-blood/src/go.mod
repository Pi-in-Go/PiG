// This directory holds no Go package: it is the Blood Extension SDK's sources. Its own go.mod keeps them out of the root module zip that go install downloads; tests, generators and drift gates read them by path. Never go:embed from here. automation/release/modulesize gates the root module zip size.
module github.com/Pi-in-Go/PiG/extensions/sdk-blood/src

go 1.26.0
