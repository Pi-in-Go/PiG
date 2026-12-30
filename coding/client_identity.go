package coding

// Ports packages/coding-agent/src/core/client-identity.ts.

import (
	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/internal/codingagent"
)

// GoogleAIUltraClientConfig returns PiG's configured Google AI Ultra OAuth client, if any (D26).
func GoogleAIUltraClientConfig() (ai.GoogleAIUltraClient, bool) {
	return codingagent.GoogleAIUltraClientConfig()
}

// getClientIdentity is how PiG's requests identify it to providers: a detailed `User-Agent` with PiG's version, and attribution to PiG as a CLI agent.
func getClientIdentity() *ai.ClientIdentity {
	return &ai.ClientIdentity{
		UserAgent:   new(ai.UserAgentDetailed),
		Version:     new(Version),
		Client:      new("pi-coding-agent"),
		Attribution: new(ai.PiAttribution),
	}
}
