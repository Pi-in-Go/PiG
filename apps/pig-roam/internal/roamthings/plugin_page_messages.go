package roamthings

import (
	"fmt"
	"time"
)

// The things plugin's page message catalog (`pi.things.page`) and rung words.
// Upstream: apps/p4/plugins/things/page-messages.ts, contract.ts, plugin.ts.

// PageMessageNamespace is the catalog namespace `pi.things.page`.
var PageMessageNamespace = PluginID("page")

// RungWord maps each Rung to its key in PageMessages.
var RungWord = map[Rung]string{
	RungViewer:      "roleViewer",
	RungParticipant: "roleParticipant",
	RungEditor:      "roleEditor",
	RungAdmin:       "roleAdmin",
}

// formatUntil formats an epoch-ms timestamp in medium date + short time form (UTC).
func formatUntil(ms int64) string {
	return time.UnixMilli(ms).UTC().Format("Jan 2, 2006, 3:04 PM")
}

// formatDayMonth formats an epoch-ms timestamp as "15 Dec" (UTC).
func formatDayMonth(ms int64) string {
	return time.UnixMilli(ms).UTC().Format("2 Jan")
}

// PageMessageFunc formats a message in the English page catalog.
type PageMessageFunc func(args ...any) string

func staticMsg(s string) PageMessageFunc {
	return func(...any) string { return s }
}

func argStr(args []any, i int) string {
	if i >= len(args) || args[i] == nil {
		return ""
	}
	if s, ok := args[i].(string); ok {
		return s
	}
	return fmt.Sprint(args[i])
}

func argInt(args []any, i int) int {
	if i >= len(args) || args[i] == nil {
		return 0
	}
	switch v := args[i].(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	default:
		return 0
	}
}

func argInt64(args []any, i int) int64 {
	if i >= len(args) || args[i] == nil {
		return 0
	}
	switch v := args[i].(type) {
	case int64:
		return v
	case int:
		return int64(v)
	case float64:
		return int64(v)
	default:
		return 0
	}
}

// PageMessages is the complete English message catalog ported from apps/p4/plugins/things/page-messages.ts.
var PageMessages = map[string]PageMessageFunc{
	"general":           staticMsg("General"),
	"name":              staticMsg("Name"),
	"rename":            staticMsg("Rename"),
	"opensWith":         staticMsg("Opens with"),
	"opensWithDefault":  staticMsg("Its default view"),
	"opensWithAbove":    func(a ...any) string { return fmt.Sprintf("Inherited: %s", argStr(a, 0)) },
	"settings":          staticMsg("Settings"),
	"settingsOf":        func(a ...any) string { return fmt.Sprintf("Settings of %s", argStr(a, 0)) },
	"settingsUp":        func(a ...any) string { return fmt.Sprintf("%s Settings", argStr(a, 0)) },
	"archive":           staticMsg("Archive"),
	"setHere":           staticMsg("set here"),
	"fromNamed":         func(a ...any) string { return fmt.Sprintf("from %s", argStr(a, 0)) },
	"fromAbove":         staticMsg("inherited"),
	"showsThings":       staticMsg("Inherit things"),
	"showsThingsLine":   func(a ...any) string { return fmt.Sprintf("Off: nothing from %s is inherited here.", argStr(a, 0)) },
	"hereHeading":       staticMsg("Here"),
	"searchPeople":      staticMsg("Search people and agents"),
	"partyYou":          func(a ...any) string { return fmt.Sprintf("%s (you)", argStr(a, 0)) },
	"hereNow":           staticMsg("Here now"),
	"fromHeading":       func(a ...any) string { return fmt.Sprintf("From %s", argStr(a, 0)) },
	"newHere":           staticMsg("New here"),
	"hiddenHere":        func(a ...any) string { return fmt.Sprintf("Disabled here (%d)", argInt(a, 0)) },
	"showHere":          staticMsg("Enable"),
	"thisPi":            staticMsg("This PiG Roam"),
	"ownersOnly":        staticMsg("owners only"),
	"startApp":          staticMsg("Start app"),
	"startAppLine":      staticMsg("What everyone sees at this PiG Roam's address"),
	"searchKind":        func(a ...any) string { return fmt.Sprintf("Search %s", argStr(a, 0)) },
	"noneFoundHere":     staticMsg("Nothing matches."),
	"topFixed":          staticMsg("The top of this PiG Roam: it can't be moved or archived."),
	"hidden":            staticMsg("Disabled"),
	"fixed":             staticMsg("Part of its workspace"),
	"fixedLine":         staticMsg("Part of this workspace: it can't be removed or moved."),
	"notAvailable":      staticMsg("Not available"),
	"appCannotShow":     func(a ...any) string { return fmt.Sprintf("%s can't show %s.", argStr(a, 0), argStr(a, 1)) },
	"openDefault":       staticMsg("Open with its default"),
	"orOpenIn":          staticMsg("Or open it in:"),
	"more":              staticMsg("More"),
	"newIn":             func(a ...any) string { return fmt.Sprintf("New in %s", argStr(a, 0)) },
	"newThing":          staticMsg("New"),
	"recommendedHere":   staticMsg("Recommended here"),
	"places":            staticMsg("Places"),
	"things":            staticMsg("Things"),
	"overrideOffer":     func(a ...any) string { return fmt.Sprintf("%s · Override here", argStr(a, 0)) },
	"make":              staticMsg("Make"),
	"nameMissing":       staticMsg("Give it a name."),
	"allKinds":          staticMsg("All kinds"),
	"notOffered":        staticMsg("You may not make this here."),
	"privateChoice":     staticMsg("Private"),
	"privateChoiceHint": staticMsg("Only you and people you add see it."),
	"search":            staticMsg("Search"),
	"fromAboveTitle":    staticMsg("Inherited"),
	"removeThing":       staticMsg("Remove"),
	"noneApplies":       staticMsg("None applies here."),
	"overrideHere":      staticMsg("Override here"),
	"makeOneHere":       staticMsg("Make one here"),
	"addOneHere":        staticMsg("Add one here"),
	"nothingToAdd":      staticMsg("Nothing to add here."),
	"remove":            staticMsg("Remove from here"),
	"removeFromThing":   staticMsg("Remove from this thing"),
	"delete":            staticMsg("Delete"),
	"confirmDelete": func(a ...any) string {
		return fmt.Sprintf("Delete %s? It goes for everyone, everywhere it shows.", argStr(a, 0))
	},
	"cancel":                staticMsg("Cancel"),
	"invite":                staticMsg("Invite"),
	"makeGroup":             staticMsg("Make group"),
	"roleViewer":            staticMsg("Viewer"),
	"roleParticipant":       staticMsg("Participant"),
	"roleEditor":            staticMsg("Editor"),
	"roleAdmin":             staticMsg("Admin"),
	"and":                   staticMsg(" and "),
	"party":                 staticMsg("Who"),
	"inviteTitle":           func(a ...any) string { return fmt.Sprintf("Invite to %s", argStr(a, 0)) },
	"inviteNoteLabel":       staticMsg("Note"),
	"inviteNotePlaceholder": staticMsg("for Leo"),
	"inviteNoteLine":        staticMsg("Only for you; they choose their own name."),
	"usesOne":               staticMsg("One use"),
	"expiresIn":             staticMsg("Valid for"),
	"days": func(a ...any) string {
		n := argInt(a, 0)
		if n == 1 {
			return "1 day"
		}
		return fmt.Sprintf("%d days", n)
	},
	"inviteGroup":      staticMsg("Also into a group"),
	"groupNone":        staticMsg("None"),
	"createLink":       staticMsg("Create link"),
	"inviteLinkOnce":   staticMsg("Copy it now: the link shows only this once."),
	"inviteLink":       staticMsg("The invite link"),
	"inviteLinkFor":    func(a ...any) string { return fmt.Sprintf("The invite link (%s)", argStr(a, 0)) },
	"copy":             staticMsg("Copy"),
	"share":            staticMsg("Share"),
	"shareOf":          func(a ...any) string { return fmt.Sprintf("Share %s", argStr(a, 0)) },
	"addPeople":        staticMsg("Add people"),
	"addPeoplePeople":  staticMsg("People and groups"),
	"addPeopleAgents":  staticMsg("Agents"),
	"addPeopleFind":    staticMsg("Find people and groups"),
	"addAgentsFind":    staticMsg("Find agents"),
	"addPeopleAmong":   staticMsg("Who"),
	"addPeopleRole":    staticMsg("Their role"),
	"addPeopleMissing": staticMsg("Pick someone first."),
	"addPeopleGo":      staticMsg("Add"),
	"addAgentPrivate": func(a ...any) string {
		return fmt.Sprintf("%s becomes Private: people with inherited roles, but Admins, no longer see it.", argStr(a, 0))
	},
	"inviteLinkOpen": staticMsg("Invite link"),
	"roleOf":         func(a ...any) string { return fmt.Sprintf("Role of %s", argStr(a, 0)) },
	"useInherited":   func(a ...any) string { return fmt.Sprintf("Use inherited (%s %s)", argStr(a, 0), argStr(a, 1)) },
	"whyLine": func(a ...any) string {
		return fmt.Sprintf("%s, set %s by %s", argStr(a, 0), argStr(a, 1), argStr(a, 2))
	},
	"whyLinkLine": func(a ...any) string {
		return fmt.Sprintf("%s, set %s through an invite link from %s", argStr(a, 0), argStr(a, 1), argStr(a, 2))
	},
	"whyLimited":        func(a ...any) string { return fmt.Sprintf("%s, limited to %s here", argStr(a, 0), argStr(a, 1)) },
	"whereHere":         staticMsg("here"),
	"whereThing":        staticMsg("on this thing"),
	"whereAt":           func(a ...any) string { return fmt.Sprintf("at %s", argStr(a, 0)) },
	"byRemoved":         staticMsg("someone removed"),
	"bySystemOwner":     staticMsg("the system, as the owner"),
	"bySystemMaker":     staticMsg("the system, as its maker"),
	"bySystemOwnAgents": staticMsg("the system, as this place's own agents"),
	"byPlugin":          func(a ...any) string { return fmt.Sprintf("the plugin %s", argStr(a, 0)) },
	"privateLabel":      staticMsg("Private"),
	"privateHint":       staticMsg("Inherited roles stop here; inherited Admins still come in."),
	"privateTitle":      staticMsg("Make this place private?"),
	"privateLeaving":    staticMsg("These stop coming in:"),
	"privateNobody":     staticMsg("Nobody stops coming in."),
	"privateAdmins":     staticMsg("Inherited Admins still come in."),
	"privateGo":         staticMsg("Make private"),
	"openLinks":         staticMsg("Open invite links"),
	"linkThisPlace":     staticMsg("this place"),
	"linkUsed":          func(a ...any) string { return fmt.Sprintf("%d of %d", argInt(a, 0), argInt(a, 1)) },
	"linkUnlimited":     staticMsg("unlimited"),
	"linkUsedUnlimited": func(a ...any) string { return fmt.Sprintf("%d of unlimited", argInt(a, 0)) },
	"linkExpiresHours": func(a ...any) string {
		h := argInt(a, 0)
		if h == 1 {
			return "expires within the hour"
		}
		return fmt.Sprintf("expires in %d hours", h)
	},
	"linkExpiresTomorrow": staticMsg("expires tomorrow"),
	"linkExpiresDays":     func(a ...any) string { return fmt.Sprintf("expires in %d days", argInt(a, 0)) },
	"linkExpiresOn":       func(a ...any) string { return fmt.Sprintf("expires %s", formatDayMonth(argInt64(a, 0))) },
	"linkSheetLine":       func(a ...any) string { return fmt.Sprintf("Invite link · %s", argStr(a, 0)) },
	"linkPointsTo":        staticMsg("Points to"),
	"linkExpires":         staticMsg("Expires"),
	"linkExpiresAt":       func(a ...any) string { return formatUntil(argInt64(a, 0)) },
	"linkMadeBy":          staticMsg("Made by"),
	"linkJoins":           staticMsg("Joins group"),
	"linkCame":            staticMsg("Came through it"),
	"linkShownOnce":       staticMsg("The link itself was shown once, when it was made."),
	"revoke":              staticMsg("Revoke"),
	"revokeOpen":          staticMsg("Revoke…"),
	"revokeTitle":         func(a ...any) string { return fmt.Sprintf("Revoke “%s”?", argStr(a, 0)) },
	"revokeText":          staticMsg("Nobody can use it any more."),
	"revokePeople": func(a ...any) string {
		n := argInt(a, 0)
		if n == 1 {
			return "Also remove the person who came through it?"
		}
		return fmt.Sprintf("Also remove the %d people who came through it?", n)
	},
	"revokePeopleLine": func(a ...any) string { return fmt.Sprintf("%s lose the role the link gave.", argStr(a, 0)) },
	"revokePeopleGroupLine": func(a ...any) string {
		return fmt.Sprintf("%s lose the role and the %s membership the link gave.", argStr(a, 0), argStr(a, 1))
	},
	"revokeGoesLine": func(a ...any) string {
		names := argStr(a, 0)
		n := argInt(a, 1)
		verb := "are"
		poss := "with their"
		if n == 1 {
			verb = "is"
			poss = "their"
		}
		return fmt.Sprintf("%s came in only through this link and %s removed from this PiG Roam, %s sign-ins ended.", names, verb, poss)
	},
	"open":            staticMsg("Open"),
	"hideHere":        staticMsg("Disable here"),
	"kindLivesIn":     func(a ...any) string { return fmt.Sprintf("%s · lives in %s", argStr(a, 0), argStr(a, 1)) },
	"livesIn":         func(a ...any) string { return fmt.Sprintf("lives in %s", argStr(a, 0)) },
	"deleteTitle":     func(a ...any) string { return fmt.Sprintf("Delete “%s”?", argStr(a, 0)) },
	"deleteOpen":      staticMsg("Delete…"),
	"deletePlaceText": staticMsg("It goes with everything in it: the places below, and every thing living there, including ones you can't see. This can't be undone."),
	"deleteNote":      staticMsg("Delete removes it for everyone, everywhere."),
	"hideNote": func(a ...any) string {
		return fmt.Sprintf("Disable here turns it off at this place and below; it stays in %s.", argStr(a, 0))
	},
	"hiddenOverride": staticMsg("Disabled here: none of these apply here and below."),
	"hiddenHereLine": func(a ...any) string { return fmt.Sprintf("Inherited things disabled in %s and below", argStr(a, 0)) },
	"showNote":       staticMsg("Enable brings it back here and below."),
	"openPage":       func(a ...any) string { return fmt.Sprintf("Open %s's page", argStr(a, 0)) },
	"roleLabel":      staticMsg("Role"),
	"roleIn":         func(a ...any) string { return fmt.Sprintf("%s in %s", argStr(a, 0), argStr(a, 1)) },
	"notHere":        staticMsg("Not here"),
	"removeNote": func(a ...any) string {
		return fmt.Sprintf("Removes the role here; %s stays in PiG Roam, with whatever they have elsewhere.", argStr(a, 0))
	},
	"removeThingNote": func(a ...any) string {
		return fmt.Sprintf("Removes the role on this thing; %s keeps what they have elsewhere.", argStr(a, 0))
	},
	"notHereNote": func(a ...any) string {
		return fmt.Sprintf("%s stops coming in to %s and keeps %s.", argStr(a, 0), argStr(a, 1), argStr(a, 2))
	},
	"ownerNote":            staticMsg("Owners reach every place."),
	"allGroups":            staticMsg("All groups"),
	"allGroupsLine":        staticMsg("Every group in this PiG Roam, with the place that manages it"),
	"noGroupsYet":          staticMsg("No groups yet. A place's Share makes one."),
	"managedByOwnersShort": staticMsg("the owners"),
	"allLinks":             staticMsg("All invite links"),
	"allLinksLine":         staticMsg("Every open invite link in this PiG Roam, by place"),
	"noLinksYet":           staticMsg("No open invite links."),
	"allPeople":            staticMsg("All people"),
	"allPeopleLine":        staticMsg("Everyone in this PiG Roam, with where they have a role"),
	"noPeopleYet":          staticMsg("Nobody but the owners yet."),
	"noRoles":              staticMsg("No roles"),
	"rolesCount": func(a ...any) string {
		role := argStr(a, 0)
		count := argInt(a, 1)
		if count == 1 {
			return role
		}
		return fmt.Sprintf("%s · +%d", role, count-1)
	},
	"signInsLine": func(a ...any) string {
		n := argInt(a, 0)
		prefix := fmt.Sprintf("%d sign-ins", n)
		if n == 1 {
			prefix = "1 sign-in"
		}
		return fmt.Sprintf("%s · last used %s", prefix, formatUntil(argInt64(a, 1)))
	},
	"signInsCount": func(a ...any) string {
		n := argInt(a, 0)
		if n == 1 {
			return "1 sign-in"
		}
		return fmt.Sprintf("%d sign-ins", n)
	},
	"signIns":         staticMsg("Sign-ins"),
	"noSignIns":       staticMsg("Not signed in"),
	"personSheetLine": func(a ...any) string { return fmt.Sprintf("Person · %s", argStr(a, 0)) },
	"roles":           staticMsg("Roles"),
	"roleNone":        staticMsg("Kept out"),
	"roleOnThing":     func(a ...any) string { return fmt.Sprintf("%s in %s", argStr(a, 1), argStr(a, 0)) },
	"removeFromPlace": func(a ...any) string { return fmt.Sprintf("Remove %s from %s?", argStr(a, 0), argStr(a, 1)) },
	"removeFromPlaceText": func(a ...any) string {
		return fmt.Sprintf("Removes the role there; %s stays in this PiG Roam with whatever they have elsewhere.", argStr(a, 0))
	},
	"endSignIns":      staticMsg("End sign-ins"),
	"endSignInsTitle": func(a ...any) string { return fmt.Sprintf("End %s's sign-ins?", argStr(a, 0)) },
	"endSignInsText": func(a ...any) string {
		return fmt.Sprintf("Every device signed in as %s is signed out at once. They stay in this PiG Roam and can sign in again through an invite link.", argStr(a, 0))
	},
	"endSignInsAct":     staticMsg("End sign-ins"),
	"removeFromPi":      staticMsg("Remove from this PiG Roam"),
	"removeFromPiTitle": func(a ...any) string { return fmt.Sprintf("Remove %s from this PiG Roam?", argStr(a, 0)) },
	"removeFromPiText": func(a ...any) string {
		return fmt.Sprintf("%s's roles and group memberships go, their open invite links are revoked and their sign-ins end. What they made stays, and so do the roles they gave others.", argStr(a, 0))
	},
	"removeAct":        staticMsg("Remove"),
	"removeFromPiNote": staticMsg("Remove takes them out of every place; what they made stays."),
	"ownerNotManaged":  staticMsg("Owners can't be removed or signed out here."),
	"removeFromGroup":  func(a ...any) string { return fmt.Sprintf("Remove from %s", argStr(a, 0)) },
	"removeMemberNote": func(a ...any) string {
		return fmt.Sprintf("Removes %s from %s; they keep whatever they have elsewhere.", argStr(a, 0), argStr(a, 1))
	},
	"memberNoPage":   staticMsg("Their page opens from a place you share with them."),
	"usedIn":         staticMsg("Used in"),
	"roleInPlace":    func(a ...any) string { return fmt.Sprintf("Role in %s", argStr(a, 0)) },
	"noRole":         staticMsg("No role"),
	"groupName":      staticMsg("Group"),
	"groupManagedBy": func(a ...any) string { return fmt.Sprintf("Group · managed by %s", argStr(a, 0)) },
	"groupNote": func(a ...any) string {
		return fmt.Sprintf("%s's Admins add and remove its members. Give it a role here, or join it through an invite link.", argStr(a, 0))
	},
	"roleHere":             staticMsg("Role here"),
	"inviteRole":           staticMsg("Their role"),
	"inviteTarget":         staticMsg("To"),
	"inviteThisPlace":      staticMsg("This place"),
	"inviteTargetLoading":  staticMsg("Loading…"),
	"inviteTargetGone":     staticMsg("Not available any more"),
	"inviteTargetAgain":    staticMsg("The thing you chose isn't available any more. Choose where to invite them again."),
	"inviteUses":           staticMsg("Uses"),
	"usesNumber":           staticMsg("A number"),
	"usesUnlimited":        staticMsg("Unlimited"),
	"usesCount":            staticMsg("How many uses"),
	"hour":                 staticMsg("1 hour"),
	"inviteAdminMany":      staticMsg("Everyone who opens this link becomes an Admin here."),
	"previewTitle":         staticMsg("What they will see"),
	"previewNothing":       staticMsg("Nothing here gives them anything at that role."),
	"previewLine":          func(a ...any) string { return fmt.Sprintf("%s: %s", argStr(a, 0), argStr(a, 1)) },
	"previewAgentMachines": func(a ...any) string { return fmt.Sprintf("This session's agent works on: %s", argStr(a, 0)) },
	"livesHere":            staticMsg("Lives here"),
	"kindIn":               func(a ...any) string { return fmt.Sprintf("%s · in %s", argStr(a, 0), argStr(a, 1)) },
	"kindFrom":             func(a ...any) string { return fmt.Sprintf("%s · from %s", argStr(a, 0), argStr(a, 1)) },
	"inPlace":              func(a ...any) string { return fmt.Sprintf("in %s", argStr(a, 0)) },
	"fromPlace":            func(a ...any) string { return fmt.Sprintf("from %s", argStr(a, 0)) },
	"readOnlyFrom":         func(a ...any) string { return fmt.Sprintf("From %s · read only here", argStr(a, 0)) },
	"hideFrom":             func(a ...any) string { return fmt.Sprintf("From %s · Disable here", argStr(a, 0)) },
	"editWhereItLives":     staticMsg("Edit where it lives ›"),
	"manage":               staticMsg("Manage"),
	"moveOpen":             staticMsg("Move…"),
	"move":                 staticMsg("Move"),
	"personView":           staticMsg("Person"),
	"groupView":            staticMsg("Group"),
	"owner":                staticMsg("Owner"),
	"you":                  staticMsg("You"),
	"throughGroup":         func(a ...any) string { return fmt.Sprintf("through %s", argStr(a, 0)) },
	"groups":               staticMsg("Groups"),
	"noGroups":             staticMsg("Not in any group."),
	"members":              staticMsg("Members"),
	"noMembers":            staticMsg("Nobody in this group yet."),
	"membersHidden":        staticMsg("You can't see who is in this group."),
	"addMember":            staticMsg("Add member"),
	"removeMember":         staticMsg("Remove"),
	"deleteGroupText": func(a ...any) string {
		name := argStr(a, 0)
		members := argInt(a, 1)
		var lead string
		switch members {
		case 0:
			lead = fmt.Sprintf("Nobody is in %s.", name)
		case 1:
			lead = fmt.Sprintf("Its member leaves %s and stays in this PiG Roam.", name)
		default:
			lead = fmt.Sprintf("Its %d members leave %s and stay in this PiG Roam.", members, name)
		}
		return fmt.Sprintf("%s The roles and open invite links of %s go. This can't be undone.", lead, name)
	},
	"account":           staticMsg("Account"),
	"yourSignIns":       staticMsg("Your sign-ins"),
	"managedByNamed":    func(a ...any) string { return fmt.Sprintf("Managed by %s", argStr(a, 0)) },
	"managedElsewhere":  staticMsg("Managed by a workspace elsewhere"),
	"managedByOwners":   staticMsg("Managed by the owners"),
	"managedByProvider": func(a ...any) string { return fmt.Sprintf("From %s", argStr(a, 0)) },
	"addedByHand":       staticMsg("Added by hand"),
	"throughShare":      staticMsg("Through a share"),
	"fromSource":        func(a ...any) string { return fmt.Sprintf("From %s", argStr(a, 0)) },
	"moveTitle":         func(a ...any) string { return fmt.Sprintf("Move %s", argStr(a, 0)) },
	"moveTo":            staticMsg("Where it goes"),
	"moveHere":          func(a ...any) string { return fmt.Sprintf("Move to %s", argStr(a, 0)) },
	"moveUp":            staticMsg("Up"),
	"moveConfirm":       staticMsg("Move"),
	"moveNothingLost":   staticMsg("What is inherited here and who is here stay as they are."),
	"moveLostThings":    func(a ...any) string { return fmt.Sprintf("Stops coming here: %s", argStr(a, 0)) },
	"moveUnseenThings": func(a ...any) string {
		n := argInt(a, 0)
		if n == 1 {
			return "1 more thing you can't see"
		}
		return fmt.Sprintf("%d more things you can't see", n)
	},
	"moveLostPeople": func(a ...any) string { return fmt.Sprintf("No longer here: %s", argStr(a, 0)) },
	"moveUnseenPeople": func(a ...any) string {
		n := argInt(a, 0)
		if n == 1 {
			return "1 more person"
		}
		return fmt.Sprintf("%d more people", n)
	},
	"moveGroupUses": func(a ...any) string {
		n := argInt(a, 0)
		if n == 1 {
			return "1 use of a group that can't be used there is removed"
		}
		return fmt.Sprintf("%d uses of groups that can't be used there are removed", n)
	},
	"moveChoices": func(a ...any) string {
		return fmt.Sprintf("%s: %d here use %s", argStr(a, 1), argInt(a, 0), argStr(a, 2))
	},
	"moveUnseenThing":     staticMsg("a thing you can't see"),
	"moveArchivedLeftOut": staticMsg("Archived places below aren't counted."),
	"movedTo":             func(a ...any) string { return fmt.Sprintf("%s moved to %s", argStr(a, 0), argStr(a, 1)) },
	"moveUndo":            staticMsg("Undo"),
	"rowActions":          func(a ...any) string { return fmt.Sprintf("Actions for %s", argStr(a, 0)) },
}

// PageMessage renders a key from PageMessages (returns key if unknown).
func PageMessage(key string, args ...any) string {
	fn, ok := PageMessages[key]
	if !ok {
		return key
	}
	return fn(args...)
}
