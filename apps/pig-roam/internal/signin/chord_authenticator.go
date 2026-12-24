// SPDX-License-Identifier: MIT

package signin

import (
	"context"

	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	chordhttp "github.com/Pi-in-Go/PiG/chord/nextnode/http"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
)

// ContributeAuthenticator tells the plugin host who a request is: the person whose sign-in's token it carries, nobody
// otherwise. A page's live link opens as that person.
// Upstream: apps/p4/plugins/sign-in/sign-ins.ts:187-198.
func ContributeAuthenticator(self host.FacetSelf, ctrl *SignInsController) error {
	authenticator := chordhttp.Authenticator(func(ctx context.Context, req chordhttp.HttpRequest) (data.Principal, error) {
		token := ExtractRequestToken(req.Headers())
		if token == "" {
			return nil, nil
		}
		p, err := ctrl.authenticateToken(ctx, token)
		if err != nil || p == nil {
			return nil, err
		}
		return base.PersonPrincipal(p.Person, p.Name, p.SignIn), nil
	})
	return self.Contribute(registries.Registry[any, any](chordhttp.Authenticators), authenticator)
}
