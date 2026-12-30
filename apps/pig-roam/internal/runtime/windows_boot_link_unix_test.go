//go:build !windows

package runtime

import "os"

func seedLegacyPluginsLinkForTest(linkPath, targetDir string) error {
	return os.Symlink(targetDir, linkPath)
}
