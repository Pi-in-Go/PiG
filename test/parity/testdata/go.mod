// Parity probe and fixture module. Its own go.mod keeps it out of the root module zip that go install downloads (automation/release/modulesize); test/parity/runner compiles its Go probes via a temporary go.work against the root module.
module github.com/Pi-in-Go/PiG/test/parity/testdata

go 1.26.0
