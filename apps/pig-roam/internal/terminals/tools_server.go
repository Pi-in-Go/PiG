package terminals

import (
	"context"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/state"
	"github.com/Pi-in-Go/PiG/durable"
)

// TerminalToolsFacet serves the session worker's tools on an existing server.
// The caller owns the world, the published terminal host and the location reader.
func TerminalToolsFacet(world *things.World, running *base.FollowedValue[RunningTerminals], locations SessionLocationsReader) host.Facet {
	return host.DefineFacet(func(h host.FacetHost, _ host.FacetSelf) error {
		admit := func(params *delta.JsonObject, principal data.Principal, _ host.AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
			session := base.SessionId(params.Value("session").(string))
			if err := AdmitOwnWorker(world, session, principal); err != nil {
				return host.Expose(state.NewConstant(host.Deny(err.Error()))), nil
			}
			return host.Expose(state.NewConstant(host.Allow(delta.NewJsonObject(0)))), nil
		}
		return h.Serve(TerminalToolsContract, host.AdmittedFactory(func(params *delta.JsonObject, principal data.Principal, _ host.AdmittedValue, _ host.Self) (contracts.MembersImplementation, error) {
			session := base.SessionId(params.Value("session").(string))
			// A held reference can outlive the session's presence in the world.
			return terminalToolMethods(func() (*TerminalToolsService, error) {
				return NewTerminalToolsService(session, principal, world, running, locations)
			}), nil
		}), host.ServeOptions{Admit: admit})
	})
}

// The contract validates each method's fields before dispatch. Window numbers
// and names share one wire field, unlike WindowTarget.
type terminalToolArgs struct {
	ToolsOpenArgs
	Target struct {
		Kind     string
		Terminal TerminalId
		Window   any
	}
	Keys       []string
	From       *int
	Scrollback int
}

func terminalToolMethods(service func() (*TerminalToolsService, error)) contracts.MembersImplementation {
	bind := func(call func(context.Context, *TerminalToolsService, *terminalToolArgs, WindowTarget) (any, error)) contracts.MethodFunction {
		return func(raw delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
			svc, err := service()
			if err != nil {
				return nil, err
			}
			args, err := durable.FromJsonValue[terminalToolArgs](raw)
			if err != nil {
				return nil, err
			}
			target := WindowTarget{Kind: args.Target.Kind, Terminal: args.Target.Terminal}
			if target.Kind == "window" {
				target, err = parseWindowArg(args.Target.Window)
				if err != nil {
					return nil, err
				}
			}
			answer, err := call(ctx, svc, &args, target)
			if err != nil {
				return nil, err
			}
			return durable.ToJsonValue(answer)
		}
	}
	return contracts.MembersImplementation{Methods: map[string]contracts.MethodFunction{
		"list": bind(func(ctx context.Context, svc *TerminalToolsService, _ *terminalToolArgs, _ WindowTarget) (any, error) {
			windows, err := svc.List(ctx)
			return struct {
				Windows []ListedWindow `json:"windows"`
			}{windows}, err
		}),
		"open": bind(func(ctx context.Context, svc *TerminalToolsService, args *terminalToolArgs, _ WindowTarget) (any, error) {
			return svc.Open(ctx, args.ToolsOpenArgs)
		}),
		"send": bind(func(ctx context.Context, svc *TerminalToolsService, args *terminalToolArgs, target WindowTarget) (any, error) {
			return svc.Send(ctx, ToolsSendArgs{Key: args.Key, Target: target, Keys: args.Keys, From: args.From, Wait: args.Wait})
		}),
		"read": bind(func(ctx context.Context, svc *TerminalToolsService, args *terminalToolArgs, target WindowTarget) (any, error) {
			return svc.Read(ctx, target, args.From, args.Wait)
		}),
		"cursor": bind(func(ctx context.Context, svc *TerminalToolsService, _ *terminalToolArgs, target WindowTarget) (any, error) {
			terminal, offset, err := svc.Cursor(ctx, target)
			return readStartMemo{Terminal: terminal, Offset: offset}, err
		}),
		"capture": bind(func(ctx context.Context, svc *TerminalToolsService, args *terminalToolArgs, target WindowTarget) (any, error) {
			window, output, err := svc.Capture(ctx, target, args.Scrollback)
			return struct {
				ToolWindow
				Output string `json:"output"`
			}{window, output}, err
		}),
		"close": bind(func(ctx context.Context, svc *TerminalToolsService, args *terminalToolArgs, target WindowTarget) (any, error) {
			window, terminal, err := svc.Close(ctx, args.Key, target)
			return struct {
				Window   int        `json:"window"`
				Terminal TerminalId `json:"terminal"`
			}{window, terminal}, err
		}),
	}}
}
