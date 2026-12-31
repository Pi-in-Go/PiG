package node_test

import (
	"testing"

	"github.com/Pi-in-Go/PiG/durable/images/node"
	piimagesnode "github.com/Pi-in-Go/PiG/durable/images/piimages/node"
	"github.com/Pi-in-Go/PiG/durable/tools"
)

// packages/durable/test/image-processors.ts: both processors use their default Node worker.
func TestReadOfImagesWithThePiImagesProcessor(t *testing.T) {
	node.CheckReadOfImagesWithProcessor(t, func() (tools.ImageProcessor, error) { return piimagesnode.CreateNodePiImages(nil) })
}
