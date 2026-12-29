// This file ports upstream apps/p4/src/idle-plugins-view.ts: the PluginsView
// of a server that applies nothing and discovered nothing (test plugin tier
// and test topology), with live failures still flowing from PluginFailures.
package roamcore

import (
	"context"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
)

// PluginMarks matches upstream PluginMarks (ControlPlugins marks state).
type PluginMarks struct {
	Dirty   []base.PluginPath `json:"dirty"`
	Install []base.PluginPath `json:"install"`
	Set     bool              `json:"set"`
	Base    []string          `json:"base"`
}

// DiscoveryRows matches upstream DiscoveryRows (plugins + problems).
type DiscoveryRows struct {
	Plugins  []base.PluginRow  `json:"plugins"`
	Problems []base.ProblemRow `json:"problems"`
}

// FollowAttachFunc attaches an observer to a live value and returns its current
// value and a detach handle.
type FollowAttachFunc[T any] func(ctx context.Context, observer func(T)) (current T, detach func(), err error)

// PluginsView exposes the server's plugin marks, discovery rows, live failures,
// last apply record, and base-recording trigger (upstream PluginsView).
type PluginsView struct {
	Marks       FollowAttachFunc[PluginMarks]
	Discovery   FollowAttachFunc[DiscoveryRows]
	Failures    FollowAttachFunc[[]*base.HostFailures]
	LastApply   FollowAttachFunc[*base.ApplyRecord]
	RecordBases func()
}

func attachFollowed[T any](fv *base.FollowedValue[T]) FollowAttachFunc[T] {
	return func(ctx context.Context, observer func(T)) (T, func(), error) {
		var zero T
		if ctx != nil && ctx.Err() != nil {
			return zero, func() {}, ctx.Err()
		}
		cur, detach := fv.Attach(observer)
		return cur, detach, nil
	}
}

// IdlePluginsView returns a PluginsView for a server that applies nothing and
// discovers nothing, while still forwarding failures reported on failures
// (upstream apps/p4/src/idle-plugins-view.ts:11).
func IdlePluginsView(failures *PluginFailures) *PluginsView {
	marks := base.NewFollowedValue(PluginMarks{
		Dirty:   []base.PluginPath{},
		Install: []base.PluginPath{},
		Set:     false,
		Base:    []string{},
	})
	discovery := base.NewFollowedValue(DiscoveryRows{
		Plugins:  []base.PluginRow{},
		Problems: []base.ProblemRow{},
	})
	lastApply := base.NewFollowedValue[*base.ApplyRecord](nil)
	return &PluginsView{
		Marks:       attachFollowed(marks),
		Discovery:   attachFollowed(discovery),
		Failures:    attachFollowed(failures.Followed),
		LastApply:   attachFollowed(lastApply),
		RecordBases: func() {},
	}
}
