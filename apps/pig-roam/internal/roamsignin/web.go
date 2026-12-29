package roamsignin

import (
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// ServeWebFacet contributes the sign-in plugin's person-facing translations
// to the host's Translations registry.
// Upstream: apps/p4/plugins/sign-in/web.ts:7-9.
func ServeWebFacet(_ host.FacetHost, self host.FacetSelf) error {
	return self.Contribute(base.EraseRegistry(surfaces.Translations), Messages.Translations)
}
