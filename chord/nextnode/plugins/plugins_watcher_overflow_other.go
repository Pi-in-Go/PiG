// SPDX-License-Identifier: MIT

//go:build !windows

package plugins

// watchBackendOverflow reports a backend-specific lost-event notice; only fsnotify v1.5.4's Windows backend has one (see plugins_watcher_overflow_windows.go).
func watchBackendOverflow(error) bool { return false }
