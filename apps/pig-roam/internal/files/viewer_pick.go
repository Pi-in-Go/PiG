package files

import "slices"

// Viewer selection ported from apps/p4/plugins/files/viewer-pick.ts.

// ListedViewers returns all registered viewers whose extension list includes name's extension,
// preserving plugin registration order (viewer-pick.ts:10).
func ListedViewers(name string, registered []ViewerRegistryItem) []FileViewer {
	ext, ok := ExtensionOf(name)
	if !ok || len(registered) == 0 {
		return nil
	}
	var listed []FileViewer
	for _, item := range registered {
		if slices.Contains(item.Value.Extensions, ext) {
			listed = append(listed, item.Value)
		}
	}
	return listed
}

// ViewersOf returns the ordered viewers for file name:
// listed viewers first, followed by textViewer unless one of the listed viewers holds "bytes"
// (viewer-pick.ts:22).
func ViewersOf(name string, registered []ViewerRegistryItem, textViewer FileViewer) []FileViewer {
	listed := ListedViewers(name, registered)
	for _, v := range listed {
		if v.Holds == HoldsBytes {
			return listed
		}
	}
	out := make([]FileViewer, 0, len(listed)+1)
	out = append(out, listed...)
	out = append(out, textViewer)
	return out
}
