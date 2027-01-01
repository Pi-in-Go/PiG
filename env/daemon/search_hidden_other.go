//go:build !darwin

package daemon

// Ports packages/env/daemon/src/search.rs

// searchFlaggedHidden is flagged_hidden on non-macOS platforms.
func searchFlaggedHidden(string) bool { return false }
