package testingkit

import "path/filepath"

// TestPlacesDir returns the relative directory path to the places test plugin
// (apps/p4/src/api/v1/testing/test-places.ts).
func TestPlacesDir(root string) string {
	return filepath.Join(root, "src", "api", "v1", "testing", "places")
}
