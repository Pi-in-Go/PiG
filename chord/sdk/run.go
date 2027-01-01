// SPDX-License-Identifier: MIT

package sdk

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"time"

	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/link"
)

// RunStdio runs plugin as a standalone Chord host communicating over os.Stdin
// and os.Stdout using chord/next/link protocol v6 (BinaryCodec).
//
// Standard log output is redirected to os.Stderr so accidental log.Printf calls
// never corrupt the binary IPC stream on stdout. RunStdio blocks until ctx is
// cancelled or the peer closes stdin, then closes the Chord host cleanly.
func RunStdio(ctx context.Context, plugin Plugin) error {
	log.SetOutput(os.Stderr)
	return RunIO(ctx, plugin, os.Stdin, os.Stdout)
}

// RunIO runs plugin over an explicit reader/writer pair (used by RunStdio and tests).
func RunIO(ctx context.Context, plugin Plugin, in io.Reader, out io.WriteCloser) error {
	if ctx == nil {
		//portlint:allow ctxmapping nil-context fallback for callers that omit ctx
		ctx = context.Background()
	}
	name := strings.TrimSpace(plugin.Manifest.Name)
	if name == "" {
		return errors.New("chord/sdk: plugin manifest name is required")
	}
	addr := plugin.Address
	if addr == nil {
		addr = new(GoPluginAddress(name))
	}
	principal := plugin.Principal
	if principal == nil {
		principal = GoPluginPrincipal(name)
	}
	onError := plugin.OnError
	if onError == nil {
		onError = func(err host.HostError) {
			fmt.Fprintf(os.Stderr, "[chord/sdk %s] host error (%s): %v\n", name, err.Kind, err.Error)
		}
	}

	h, err := host.CreateHost(host.HostOptions{
		Address:   addr,
		Principal: principal,
		OnError:   onError,
	})
	if err != nil {
		return fmt.Errorf("chord/sdk: create host: %w", err)
	}

	facets := make([]host.HostFacet, 0, len(plugin.Facets)+4)
	facets = append(facets,
		host.HostFacet{
			Name:  "pi.things.public-addresses-bridge",
			Facet: PublicAddressesBridgeFacet(),
		},
		host.HostFacet{
			Name:  "pi.sign-in.providers-bridge",
			Facet: SignInProvidersBridgeFacet(&h),
		},
		host.HostFacet{
			Name:  "pi.hooks.plugin",
			Facet: HooksBridgeFacet(),
		},
	)
	if plugin.Facet != (Facet{}) {
		facets = append(facets, host.HostFacet{Name: name, Facet: plugin.Facet})
	}
	facets = append(facets, plugin.Facets...)
	if plugin.Manifest.WebFS != nil {
		facets = append(facets, host.HostFacet{
			Name:  name + ".assets",
			Facet: webAssetsFacet(plugin.Manifest),
		})
	}

	report, err := h.Load(facets, ctx)
	if err != nil {
		_ = closeHostBounded(ctx, h)
		return fmt.Errorf("chord/sdk: load facets: %w", err)
	}
	if len(report.Failed) > 0 {
		var errs []error
		for _, f := range report.Failed {
			errs = append(errs, fmt.Errorf("facet %s: %w", f.Plugin, f.Error))
		}
		_ = closeHostBounded(ctx, h)
		return fmt.Errorf("chord/sdk: %w", errors.Join(errs...))
	}

	streamLink := NewStreamLink(in, out)

	if err := h.Connect(streamLink, host.LinkOptions{
		Principal: HostPrincipal(),
		Trusted:   true,
		Codec:     link.BinaryCodec,
	}, ctx); err != nil {
		streamLink.Close()
		_ = closeHostBounded(ctx, h)
		return fmt.Errorf("chord/sdk: connect stdio link: %w", err)
	}

	select {
	case <-ctx.Done():
		streamLink.Close()
	case <-streamLink.Done():
	}

	return closeHostBounded(ctx, h)
}

func closeHostBounded(ctx context.Context, h host.Host) error {
	closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return h.Close(closeCtx)
}
