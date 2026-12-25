// SPDX-License-Identifier: MIT

// HostNameOf and HostAdmissionRegistry (Http host-admission seam), ported from upstream
// earendil-works/pi apps/roam/src/api/v1/shared/host-name.ts and
// apps/roam/plugins/public-address/{server.ts,store.ts} at commit
// cd9c7cd4bcb93a318d99a7d6e2ccc9cea3aac6c7 (not present in the v1.10.0 apps/p4 pin).
package things

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/net/idna"
)

var hostNameRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*(:[0-9]{1,5})?$`)

// HostNameOf normalizes typed into the canonical host[:port] value a browser sends in Host:
// lowercase, punycode for IDNs, trailing dot stripped, port without leading zeros and without
// the default port (:443 for https/implicit, :80 for http).
// Returns ("", false) when typed is empty, carries credentials, is an IPv6 literal, has a port
// outside 1..65535, or fails hostname syntax validation.
func HostNameOf(typed string) (string, bool) {
	text := strings.TrimSpace(typed)
	if text == "" {
		return "", false
	}
	raw := text
	if !strings.Contains(text, "://") {
		raw = "https://" + text
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", false
	}
	if u.User != nil || u.Host == "" {
		return "", false
	}
	if strings.Contains(u.Host, "[") || strings.Contains(u.Host, "]") {
		return "", false
	}

	hostPart := u.Host
	portPart := ""
	if strings.Contains(hostPart, ":") {
		h, p, err := net.SplitHostPort(hostPart)
		if err != nil {
			return "", false
		}
		hostPart = h
		portPart = p
	}

	hostPart = strings.TrimSuffix(strings.ToLower(hostPart), ".")
	if hostPart == "" {
		return "", false
	}
	asciiHost, err := idna.Lookup.ToASCII(hostPart)
	if err != nil || asciiHost == "" {
		return "", false
	}
	asciiHost = strings.ToLower(asciiHost)

	formattedPort := ""
	if portPart != "" {
		n, err := strconv.Atoi(portPart)
		if err != nil || n < 1 || n > 65535 {
			return "", false
		}
		defaultPort := 443
		if u.Scheme == "http" {
			defaultPort = 80
		}
		if n != defaultPort {
			formattedPort = ":" + strconv.Itoa(n)
		}
	}

	candidate := asciiHost + formattedPort
	if !hostNameRe.MatchString(candidate) {
		return "", false
	}
	return candidate, true
}

// HostAdmissionRegistry composes HTTP Host header allowlists contributed by plugins
// (e.g. a Tailscale/LAN/custom-domain public-address plugin or a reverse-proxy plugin).
type HostAdmissionRegistry struct {
	mu        sync.RWMutex
	byPlugin  map[string][]string
	listeners map[int]func([]string)
	nextSubID int
}

// NewHostAdmissionRegistry constructs an empty HostAdmissionRegistry.
func NewHostAdmissionRegistry() *HostAdmissionRegistry {
	return &HostAdmissionRegistry{
		byPlugin:  make(map[string][]string),
		listeners: make(map[int]func([]string)),
	}
}

// Set replaces plugin's contributed hosts (normalized via HostNameOf and deduplicated).
// Passing nil or an empty slice withdraws plugin's contribution.
func (r *HostAdmissionRegistry) Set(plugin string, hosts []string) error {
	name := strings.TrimSpace(plugin)
	if name == "" {
		return errors.New("plugin name must not be empty")
	}

	normalized := make([]string, 0, len(hosts))
	seen := make(map[string]struct{}, len(hosts))
	for _, raw := range hosts {
		h, ok := HostNameOf(raw)
		if !ok {
			return fmt.Errorf("invalid host name %q", raw)
		}
		if _, dup := seen[h]; dup {
			continue
		}
		seen[h] = struct{}{}
		normalized = append(normalized, h)
	}

	r.mu.Lock()
	if len(normalized) == 0 {
		delete(r.byPlugin, name)
	} else {
		r.byPlugin[name] = normalized
	}
	union := r.hostsLocked()
	subs := make([]func([]string), 0, len(r.listeners))
	for _, fn := range r.listeners {
		subs = append(subs, fn)
	}
	r.mu.Unlock()

	for _, fn := range subs {
		cp := append([]string(nil), union...)
		fn(cp)
	}
	return nil
}

// Hosts returns the sorted union of all currently admitted host names across plugins.
func (r *HostAdmissionRegistry) Hosts() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.hostsLocked()
}

// Others returns the sorted host names admitted by plugins other than excludePlugin.
func (r *HostAdmissionRegistry) Others(excludePlugin string) []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	own := make(map[string]struct{})
	for _, h := range r.byPlugin[strings.TrimSpace(excludePlugin)] {
		own[h] = struct{}{}
	}
	set := make(map[string]struct{})
	for plugin, list := range r.byPlugin {
		if plugin == strings.TrimSpace(excludePlugin) {
			continue
		}
		for _, h := range list {
			if _, isOwn := own[h]; !isOwn {
				set[h] = struct{}{}
			}
		}
	}
	out := make([]string, 0, len(set))
	for h := range set {
		out = append(out, h)
	}
	sort.Strings(out)
	return out
}

// Admits reports whether an incoming HTTP Host header is admitted by any plugin.
func (r *HostAdmissionRegistry) Admits(hostHeader string) bool {
	h, ok := HostNameOf(hostHeader)
	if !ok {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, list := range r.byPlugin {
		for _, allowed := range list {
			if allowed == h {
				return true
			}
		}
	}
	return false
}

// Subscribe registers fn to receive the sorted union of admitted hosts on every change.
func (r *HostAdmissionRegistry) Subscribe(fn func([]string)) func() {
	r.mu.Lock()
	id := r.nextSubID
	r.nextSubID++
	r.listeners[id] = fn
	r.mu.Unlock()
	return func() {
		r.mu.Lock()
		delete(r.listeners, id)
		r.mu.Unlock()
	}
}

func (r *HostAdmissionRegistry) hostsLocked() []string {
	set := make(map[string]struct{})
	for _, list := range r.byPlugin {
		for _, h := range list {
			set[h] = struct{}{}
		}
	}
	out := make([]string, 0, len(set))
	for h := range set {
		out = append(out, h)
	}
	sort.Strings(out)
	return out
}
