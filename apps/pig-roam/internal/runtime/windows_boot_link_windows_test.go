//go:build windows

package runtime

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
)

func seedLegacyPluginsLinkForTest(linkPath, targetDir string) error {
	if err := os.Symlink(targetDir, linkPath); err == nil {
		return nil
	}
	cmd := exec.Command("cmd.exe", "/c", "mklink", "/J", linkPath, targetDir)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000,
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("mklink /J %q %q: %w (%s)", linkPath, targetDir, err, strings.TrimSpace(string(out)))
	}
	return nil
}
