package files

import (
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/mentions"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// WorkerFacet contributes file expansion only in the conversation's
// environment. The worker has no host filesystem fallback.
func WorkerFacet() host.Facet {
	return host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
		return self.Contribute(base.EraseRegistry(mentions.MentionExpanders), []mentions.MentionExpanderEntry{fileExpanderEntry()})
	})
}

func fileExpanderEntry() mentions.MentionExpanderEntry {
	return mentions.MentionExpanderEntry{Type: FileMention, Worker: FileExpander{}}
}
