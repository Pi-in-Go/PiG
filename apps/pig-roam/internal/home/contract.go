package home

// The home plugin's app token (target §21, "Home"): what the page registers the
// home app under, what the server offers as the install's default, and what
// other plugins name it by.
//
// Upstream: apps/p4/plugins/home/contract.ts.

// HomeApp is the home app's view/app identifier (`pi.home.app`), a global app
// drawing home as a launcher.
var HomeApp = PluginID("app")
