package mcp

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
)

// TransportDraft holds how a server is reached as edited in UI fields.
// Upstream: apps/p4/plugins/mcp/transport-draft.ts:12.
type TransportDraft struct {
	Kind    string // "http" | "stdio"
	URL     string
	Command string
	Folder  string
}

// NoDraft is an empty HTTP draft.
// Upstream: apps/p4/plugins/mcp/transport-draft.ts:20.
var NoDraft = TransportDraft{Kind: "http"}

// DraftOf turns a stored/contract McpTransport into an editable TransportDraft.
// Upstream: apps/p4/plugins/mcp/transport-draft.ts:23.
func DraftOf(transport McpTransport) TransportDraft {
	switch transport.Kind {
	case "http":
		d := NoDraft
		d.URL = transport.URL
		return d
	case "stdio":
		folder := ""
		if transport.Folder != nil {
			folder = string(*transport.Folder)
		}
		return TransportDraft{
			Kind:    "stdio",
			Command: FormatCommandLine(CommandWords{Command: transport.Command, Args: transport.Args}),
			Folder:  folder,
		}
	default:
		return NoDraft
	}
}

// CheckedTransportResult is the outcome of CheckedTransport: either Ready with
// a valid Transport or Missing with a message key ("missingUrl", "missingCommand", "badFolder").
// Upstream: apps/p4/plugins/mcp/transport-draft.ts:34.
type CheckedTransportResult struct {
	Kind      string        // "ready" | "missing"
	Transport *McpTransport // non-nil when Kind == "ready"
	Key       string        // non-empty when Kind == "missing"
}

var (
	httpURLCheckPattern = regexp.MustCompile(`^https?://\S+$`)
	ipv4HostPattern     = regexp.MustCompile(`^[0-9.]+$`)
	genericHostPrefixes = map[string]bool{
		"mcp": true,
		"www": true,
		"api": true,
	}
)

// CheckedTransport validates draft and returns either a ready McpTransport or
// the message key explaining what is missing.
// Upstream: apps/p4/plugins/mcp/transport-draft.ts:39.
func CheckedTransport(draft TransportDraft) CheckedTransportResult {
	switch draft.Kind {
	case "http":
		raw := strings.TrimSpace(draft.URL)
		if httpURLCheckPattern.MatchString(raw) && canParseHTTPURL(raw) {
			return CheckedTransportResult{
				Kind:      "ready",
				Transport: &McpTransport{Kind: "http", URL: raw},
			}
		}
		return CheckedTransportResult{Kind: "missing", Key: "missingUrl"}
	case "stdio":
		words, ok := ParseCommandLine(draft.Command)
		if !ok {
			return CheckedTransportResult{Kind: "missing", Key: "missingCommand"}
		}
		folder := strings.TrimSpace(draft.Folder)
		if folder != "" && !base.IsValidFolderPath(folder) {
			return CheckedTransportResult{Kind: "missing", Key: "badFolder"}
		}
		var fp *base.FolderPath
		if folder != "" {
			v := base.FolderPath(folder)
			fp = &v
		}
		args := make([]string, len(words.Args))
		copy(args, words.Args)
		return CheckedTransportResult{
			Kind: "ready",
			Transport: &McpTransport{
				Kind:    "stdio",
				Command: words.Command,
				Args:    args,
				Folder:  fp,
			},
		}
	default:
		return CheckedTransportResult{Kind: "missing", Key: "missingUrl"}
	}
}

func canParseHTTPURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return false
	}
	return u.Hostname() != ""
}

// NameOf suggests a short server name from transport (for `mcp__<name>__<tool>`).
// Upstream: apps/p4/plugins/mcp/transport-draft.ts:65.
func NameOf(transport McpTransport) string {
	switch transport.Kind {
	case "http":
		u, err := url.Parse(transport.URL)
		if err != nil {
			return transport.URL
		}
		host := u.Hostname()
		if ipv4HostPattern.MatchString(host) || strings.HasPrefix(u.Host, "[") {
			return host
		}
		words := strings.Split(host, ".")
		if len(words) > 2 && genericHostPrefixes[words[0]] {
			return words[1]
		}
		if len(words) > 0 && words[0] != "" {
			return words[0]
		}
		return host
	case "stdio":
		named := transport.Command
		for _, arg := range transport.Args {
			if !strings.HasPrefix(arg, "-") {
				named = arg
				break
			}
		}
		parts := strings.Split(named, "/")
		for i := len(parts) - 1; i >= 0; i-- {
			if parts[i] != "" {
				return parts[i]
			}
		}
		return named
	default:
		return ""
	}
}
