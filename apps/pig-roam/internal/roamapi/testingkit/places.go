package testingkit

import (
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamapi"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// Places test plugin: contract, plugin, server, and worker facets
// (apps/p4/src/api/v1/testing/places/{contract,plugin,server,worker}.ts).

// PlacesPlugin is the name maker for pi.test-places.
var PlacesPlugin = roamapi.MustPlugin("pi.test-places")

// Place is the generic test workspace kind: non-leaf, made by editors, optional private bool.
var Place = mustPlaceWorkspace()

func mustPlaceWorkspace() *things.WorkspaceKindInfo {
	w, err := PlacesPlugin.Workspace("place", things.WorkspaceKindInfo{
		Leaf:   false,
		Makers: things.MakersPeople,
		Input: contracts.Obj(
			contracts.Prop("private", contracts.Opt(contracts.Bool())),
		),
	})
	if err != nil {
		panic(err)
	}
	return w
}

// PlacesServerFacet serves Place's workspace kind on the server.
func PlacesServerFacet(world *things.World) host.Facet {
	return roamapi.DefineFacet(func(_ host.FacetHost, _ host.FacetSelf) error {
		if world != nil {
			world.RegisterWorkspaceKind(Place)
		}
		return nil
	})
}

// PlaceMakeToolName is the code-mode tool name for making a Place workspace.
var PlaceMakeToolName = roamapi.AgentTool(Place.Name, "make")
