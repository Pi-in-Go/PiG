package files

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Web contract and route helpers ported from:
// - apps/p4/plugins/files/contract.web.ts
// - apps/p4/plugins/files/own.ts

// Own route prefixes (own.ts:9-15).
const (
	DownloadRoutePrefix = "/x/" + PluginName + "/download"
	PageRoutePrefix     = "/x/" + PluginName + "/page"
	UploadRoutePrefix   = "/x/" + PluginName + "/upload"
)

// DownloadRoutePath builds the download route URL path for file path on machine in workspace (own.ts:21).
func DownloadRoutePath(workspace base.WorkspaceId, machine base.ThingId, path string) string {
	return transferPath(DownloadRoutePrefix, workspace, machine, path)
}

// PageRoutePath builds the page route URL path for HTML file path on machine in workspace (own.ts:26).
func PageRoutePath(workspace base.WorkspaceId, machine base.ThingId, path string) string {
	return transferPath(PageRoutePrefix, workspace, machine, path)
}

// UploadRoutePath builds the upload route URL path for target path on machine in workspace (own.ts:31).
func UploadRoutePath(workspace base.WorkspaceId, machine base.ThingId, path string) string {
	return transferPath(UploadRoutePrefix, workspace, machine, path)
}

func transferPath(route string, workspace base.WorkspaceId, machine base.ThingId, path string) string {
	parts := []string{
		route,
		url.PathEscape(string(workspace)),
		url.PathEscape(string(machine)),
	}
	for _, seg := range strings.Split(path, "/") {
		if seg == "" {
			continue
		}
		parts = append(parts, url.PathEscape(seg))
	}
	return strings.Join(parts, "/")
}

// Web component and side-pane token IDs (contract.web.ts:26-139).
var (
	FilesPaneID    = PluginID("pane")
	FilePaneID     = PluginID("file")
	FileLinkID     = PluginID("file-link")
	FilePreviewID  = PluginID("file-preview")
	FileViewersID  = PluginID("viewers")
	FolderPickerID = PluginID("folder-picker")
	FilePickerID   = PluginID("file-picker")
	FolderBrowseID = PluginID("folder-browse")
)

// FilePlace describes where a file is rendered (contract.web.ts:48).
type FilePlace string

const (
	PlacePane   FilePlace = "pane"
	PlaceInline FilePlace = "inline"
)

// ViewerHolds declares whether a viewer displays text or binary bytes (contract.web.ts:90).
type ViewerHolds string

const (
	HoldsText  ViewerHolds = "text"
	HoldsBytes ViewerHolds = "bytes"
)

// ViewerStatus reports a viewer's loading state (contract.web.ts:67).
type ViewerStatus struct {
	Kind string `json:"kind"` // "loading", "shown", "failed"
	Text string `json:"text,omitempty"`
}

// FileViewer describes a registered file viewer (contract.web.ts:86).
type FileViewer struct {
	Viewer     string                `json:"viewer"`
	Title      contracts.MessageData `json:"title"`
	Extensions []string              `json:"extensions"`
	Holds      ViewerHolds           `json:"holds"`
}

// ViewerRegistryItem represents one registered viewer entry in plugin order.
type ViewerRegistryItem struct {
	Plugin string
	Value  FileViewer
}

// ViewerDuplicateReport records a duplicate viewer registration.
type ViewerDuplicateReport struct {
	Viewer   string
	Winner   string
	Conflict string
	Message  string
}

// ViewerRegistry stores registered FileViewers in plugin order (first plugin wins).
type ViewerRegistry struct {
	items   []ViewerRegistryItem
	byName  map[string]ViewerRegistryItem
	reports []ViewerDuplicateReport
}

// NewViewerRegistry creates an empty ViewerRegistry.
func NewViewerRegistry() *ViewerRegistry {
	return &ViewerRegistry{
		byName: make(map[string]ViewerRegistryItem),
	}
}

// Register adds viewer under plugin; if viewer.Viewer already exists, the first plugin wins.
func (r *ViewerRegistry) Register(plugin string, viewer FileViewer) {
	if existing, exists := r.byName[viewer.Viewer]; exists {
		r.reports = append(r.reports, ViewerDuplicateReport{
			Viewer:   viewer.Viewer,
			Winner:   existing.Plugin,
			Conflict: plugin,
			Message:  fmt.Sprintf("duplicate file viewer %q from plugin %q (kept %q)", viewer.Viewer, plugin, existing.Plugin),
		})
		return
	}
	item := ViewerRegistryItem{Plugin: plugin, Value: viewer}
	r.byName[viewer.Viewer] = item
	r.items = append(r.items, item)
}

// Items returns all registered viewers in plugin order.
func (r *ViewerRegistry) Items() []ViewerRegistryItem {
	out := make([]ViewerRegistryItem, len(r.items))
	copy(out, r.items)
	return out
}

// Reports returns duplicate-registration reports.
func (r *ViewerRegistry) Reports() []ViewerDuplicateReport {
	out := make([]ViewerDuplicateReport, len(r.reports))
	copy(out, r.reports)
	return out
}

// PickerProps describes folder/file picker parameters (contract.web.ts:117).
type PickerProps struct {
	Workspace base.WorkspaceId `json:"workspace"`
	Machine   base.ThingId     `json:"machine"`
	Start     string           `json:"start,omitempty"`
	Frame     string           `json:"frame,omitempty"` // "sheet" (default) or "inline"
}
