package de

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// catalogThingsPage is the German translation catalog for pi.things.page (upstream catalogs/things-page.ts).
var catalogThingsPage = surfaces.Translation{
	Namespace: "pi.things.page",
	Locale:    "de",
	Messages: surfaces.Catalog{
		"general":          "Allgemein",
		"name":             "Name",
		"rename":           "Umbenennen",
		"opensWith":        "Öffnen mit",
		"opensWithDefault": "Standardansicht",
		"opensWithAbove": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.opensWithAbove: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Geerbt: %s", argStr(args, 0)), nil
		}),
		"settings": "Einstellungen",
		"settingsOf": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.settingsOf: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Einstellungen von %s", argStr(args, 0)), nil
		}),
		"settingsUp": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.settingsUp: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Einstellungen von %s", argStr(args, 0)), nil
		}),
		"archive": "Archivieren",
		"setHere": "hier festgelegt",
		"fromNamed": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.fromNamed: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("aus %s", argStr(args, 0)), nil
		}),
		"fromAbove":   "geerbt",
		"showsThings": "Dinge erben",
		"showsThingsLine": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.showsThingsLine: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Aus: Nichts aus %s wird hier geerbt.", argStr(args, 0)), nil
		}),
		"hereHeading":  "Hier",
		"searchPeople": "Personen und Agenten suchen",
		"partyYou": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.partyYou: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s (du)", argStr(args, 0)), nil
		}),
		"hereNow": "Jetzt hier",
		"fromHeading": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.fromHeading: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Aus %s", argStr(args, 0)), nil
		}),
		"newHere": "Neu hier",
		"hiddenHere": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.hiddenHere: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Hier deaktiviert (%s)", argNumStr(args, 0)), nil
		}),
		"showHere":     "Aktivieren",
		"thisPi":       "Dieses PiG Roam",
		"ownersOnly":   "nur Eigentümer",
		"startApp":     "Start-App",
		"startAppLine": "Was alle unter der Adresse dieses PiG Roam sehen",
		"searchKind": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.searchKind: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s suchen", argStr(args, 0)), nil
		}),
		"noneFoundHere": "Nichts gefunden.",
		"topFixed":      "Oberste Ebene dieses PiG Roam: Kann nicht verschoben oder archiviert werden.",
		"hidden":        "Deaktiviert",
		"fixed":         "Teil seines Arbeitsbereichs",
		"fixedLine":     "Teil dieses Arbeitsbereichs: Kann nicht entfernt oder verschoben werden.",
		"notAvailable":  "Nicht verfügbar",
		"appCannotShow": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.things.page.appCannotShow: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("%s kann %s nicht anzeigen.", argStr(args, 0), argStr(args, 1)), nil
		}),
		"openDefault": "Mit Standardansicht öffnen",
		"orOpenIn":    "Oder öffnen in:",
		"more":        "Mehr",
		"newIn": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.newIn: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Neu in %s", argStr(args, 0)), nil
		}),
		"newThing":        "Neu",
		"recommendedHere": "Hier empfohlen",
		"places":          "Orte",
		"things":          "Dinge",
		"overrideOffer": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.overrideOffer: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s · Hier überschreiben", argStr(args, 0)), nil
		}),
		"make":              "Erstellen",
		"nameMissing":       "Gib einen Namen ein.",
		"allKinds":          "Alle Typen",
		"notOffered":        "Du darfst dies hier nicht erstellen.",
		"privateChoice":     "Privat",
		"privateChoiceHint": "Nur du und Personen, die du hinzufügst, sehen es.",
		"search":            "Suchen",
		"fromAboveTitle":    "Geerbt",
		"removeThing":       "Entfernen",
		"noneApplies":       "Keines gilt hier.",
		"overrideHere":      "Hier überschreiben",
		"makeOneHere":       "Hier eines erstellen",
		"addOneHere":        "Hier eines hinzufügen",
		"nothingToAdd":      "Hier gibt es nichts hinzuzufügen.",
		"remove":            "Von hier entfernen",
		"removeFromThing":   "Von diesem Ding entfernen",
		"delete":            "Löschen",
		"confirmDelete": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.confirmDelete: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s löschen? Es wird für alle gelöscht, überall, wo es erscheint.", argStr(args, 0)), nil
		}),
		"cancel":          "Abbrechen",
		"invite":          "Einladen",
		"makeGroup":       "Gruppe erstellen",
		"roleViewer":      "Betrachter",
		"roleParticipant": "Teilnehmer",
		"roleEditor":      "Bearbeiter",
		"roleAdmin":       "Admin",
		"and":             " und ",
		"party":           "Wer",
		"inviteTitle": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.inviteTitle: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Zu %s einladen", argStr(args, 0)), nil
		}),
		"inviteNoteLabel":       "Notiz",
		"inviteNotePlaceholder": "für Leo",
		"inviteNoteLine":        "Nur für dich; die Eingeladenen wählen ihren eigenen Namen.",
		"usesOne":               "Einmalig",
		"expiresIn":             "Gültig für",
		"days": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.days: expected 1 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 0) == 1, func() string { return "1 Tag" }, func() string { return fmt.Sprintf("%s Tage", argNumStr(args, 0)) }), nil
		}),
		"inviteGroup":    "Auch in eine Gruppe",
		"groupNone":      "Keine",
		"createLink":     "Link erstellen",
		"inviteLinkOnce": "Kopiere ihn jetzt: Der Link wird nur einmal angezeigt.",
		"inviteLink":     "Der Einladungslink",
		"inviteLinkFor": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.inviteLinkFor: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Der Einladungslink (%s)", argStr(args, 0)), nil
		}),
		"copy":  "Kopieren",
		"share": "Teilen",
		"shareOf": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.shareOf: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s teilen", argStr(args, 0)), nil
		}),
		"addPeople":        "Personen hinzufügen",
		"addPeoplePeople":  "Personen und Gruppen",
		"addPeopleAgents":  "Agenten",
		"addPeopleFind":    "Personen und Gruppen suchen",
		"addAgentsFind":    "Agenten suchen",
		"addPeopleAmong":   "Wer",
		"addPeopleRole":    "Ihre Rolle",
		"addPeopleMissing": "Wähle zuerst jemanden aus.",
		"addPeopleGo":      "Hinzufügen",
		"addAgentPrivate": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.addAgentPrivate: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s wird privat: Personen mit geerbten Rollen sehen es nicht mehr, außer Admins.", argStr(args, 0)), nil
		}),
		"inviteLinkOpen": "Einladungslink",
		"roleOf": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.roleOf: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Rolle von %s", argStr(args, 0)), nil
		}),
		"useInherited": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.things.page.useInherited: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("Geerbte Rolle verwenden (%s %s)", argStr(args, 0), argStr(args, 1)), nil
		}),
		"whyLine": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 3 {
				return "", fmt.Errorf("pi.things.page.whyLine: expected 3 args, got %d", len(args))
			}
			return fmt.Sprintf("%s, %s festgelegt durch %s", argStr(args, 0), argStr(args, 1), argStr(args, 2)), nil
		}),
		"whyLinkLine": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 3 {
				return "", fmt.Errorf("pi.things.page.whyLinkLine: expected 3 args, got %d", len(args))
			}
			return fmt.Sprintf("%s, %s festgelegt über einen Einladungslink von %s", argStr(args, 0), argStr(args, 1), argStr(args, 2)), nil
		}),
		"whyLimited": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.things.page.whyLimited: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("%s, hier auf %s begrenzt", argStr(args, 0), argStr(args, 1)), nil
		}),
		"whereHere":  "hier",
		"whereThing": "an diesem Ding",
		"whereAt": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.whereAt: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("bei %s", argStr(args, 0)), nil
		}),
		"byRemoved":         "eine entfernte Person",
		"bySystemOwner":     "das System als Eigentümer",
		"bySystemMaker":     "das System als Ersteller",
		"bySystemOwnAgents": "das System als eigene Agenten dieses Orts",
		"byPlugin": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.byPlugin: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("das Plugin %s", argStr(args, 0)), nil
		}),
		"privateLabel":   "Privat",
		"privateHint":    "Geerbte Rollen enden hier; geerbte Admins behalten Zugriff.",
		"privateTitle":   "Diesen Ort privat machen?",
		"privateLeaving": "Diese verlieren den Zugriff:",
		"privateNobody":  "Niemand verliert den Zugriff.",
		"privateAdmins":  "Geerbte Admins behalten Zugriff.",
		"privateGo":      "Privat machen",
		"openLinks":      "Offene Einladungslinks",
		"linkThisPlace":  "dieser Ort",
		"linkUsed": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.things.page.linkUsed: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("%s von %s", argNumStr(args, 0), argNumStr(args, 1)), nil
		}),
		"linkUnlimited": "unbegrenzt",
		"linkUsedUnlimited": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.linkUsedUnlimited: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s von unbegrenzt", argNumStr(args, 0)), nil
		}),
		"linkExpiresHours": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.linkExpiresHours: expected 1 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 0) == 1, func() string { return "läuft innerhalb einer Stunde ab" }, func() string { return fmt.Sprintf("läuft in %s Stunden ab", argNumStr(args, 0)) }), nil
		}),
		"linkExpiresTomorrow": "läuft morgen ab",
		"linkExpiresDays": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.linkExpiresDays: expected 1 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 0) == 1, func() string { return "läuft in 1 Tag ab" }, func() string { return fmt.Sprintf("läuft in %s Tagen ab", argNumStr(args, 0)) }), nil
		}),
		"linkExpiresOn": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.linkExpiresOn: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("läuft am %s ab", formatTimeOpt(lang, argFloat(args, 0), "DAY_MONTH")), nil
		}),
		"linkSheetLine": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.linkSheetLine: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Einladungslink · %s", argStr(args, 0)), nil
		}),
		"linkPointsTo": "Führt zu",
		"linkExpires":  "Läuft ab",
		"linkExpiresAt": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.linkExpiresAt: expected 1 args, got %d", len(args))
			}
			return formatTimeOpt(lang, argFloat(args, 0), "UNTIL"), nil
		}),
		"linkMadeBy":    "Erstellt von",
		"linkJoins":     "Führt in Gruppe",
		"linkCame":      "Darüber beigetreten",
		"linkShownOnce": "Der Link selbst wurde einmal angezeigt, als er erstellt wurde.",
		"revoke":        "Widerrufen",
		"revokeOpen":    "Widerrufen…",
		"revokeTitle": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.revokeTitle: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("„%s“ widerrufen?", argStr(args, 0)), nil
		}),
		"revokeText": "Niemand kann ihn mehr verwenden.",
		"revokePeople": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.revokePeople: expected 1 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 0) == 1, func() string { return "Auch die Person entfernen, die darüber beigetreten ist?" }, func() string {
				return fmt.Sprintf("Auch die %s Personen entfernen, die darüber beigetreten sind?", argNumStr(args, 0))
			}), nil
		}),
		"revokePeopleLine": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.revokePeopleLine: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Die durch den Link erhaltene Rolle entfällt für %s.", argStr(args, 0)), nil
		}),
		"revokePeopleGroupLine": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.things.page.revokePeopleGroupLine: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("Die durch den Link erhaltene Rolle und die Mitgliedschaft in %s entfallen für %s.", argStr(args, 1), argStr(args, 0)), nil
		}),
		"revokeGoesLine": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.things.page.revokeGoesLine: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("%s %s nur über diesen Link beigetreten und %s aus diesem PiG Roam entfernt. Die Anmeldungen werden beendet.", argStr(args, 0), ternaryCount(argInt(args, 1) == 1, func() string { return "ist" }, func() string { return "sind" }), ternaryCount(argInt(args, 1) == 1, func() string { return "wird" }, func() string { return "werden" })), nil
		}),
		"open":     "Öffnen",
		"hideHere": "Hier deaktivieren",
		"kindLivesIn": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.things.page.kindLivesIn: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("%s · liegt in %s", argStr(args, 0), argStr(args, 1)), nil
		}),
		"livesIn": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.livesIn: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("liegt in %s", argStr(args, 0)), nil
		}),
		"deleteTitle": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.deleteTitle: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("„%s“ löschen?", argStr(args, 0)), nil
		}),
		"deleteOpen":      "Löschen…",
		"deletePlaceText": "Alles darin wird mitgelöscht: die untergeordneten Orte und alle dort liegenden Dinge, auch diejenigen, die du nicht sehen kannst. Das lässt sich nicht rückgängig machen.",
		"deleteNote":      "Löschen entfernt es für alle, überall.",
		"hideNote": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.hideNote: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Hier deaktivieren schaltet es an diesem Ort und darunter ab; es bleibt in %s.", argStr(args, 0)), nil
		}),
		"hiddenOverride": "Hier deaktiviert: Keines davon gilt hier und darunter.",
		"hiddenHereLine": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.hiddenHereLine: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Geerbte Dinge in %s und darunter deaktiviert", argStr(args, 0)), nil
		}),
		"showNote": "Aktivieren schaltet es hier und darunter wieder ein.",
		"openPage": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.openPage: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Seite von %s öffnen", argStr(args, 0)), nil
		}),
		"roleLabel": "Rolle",
		"roleIn": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.things.page.roleIn: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("%s in %s", argStr(args, 0), argStr(args, 1)), nil
		}),
		"notHere": "Nicht hier",
		"removeNote": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.removeNote: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Entfernt die Rolle hier; %s bleibt in PiG Roam mit den Rechten an anderen Orten.", argStr(args, 0)), nil
		}),
		"removeThingNote": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.removeThingNote: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Entfernt die Rolle an diesem Ding; %s behält die Rechte an anderen Orten.", argStr(args, 0)), nil
		}),
		"notHereNote": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 3 {
				return "", fmt.Errorf("pi.things.page.notHereNote: expected 3 args, got %d", len(args))
			}
			return fmt.Sprintf("%s verliert den Zugriff auf %s und behält %s.", argStr(args, 0), argStr(args, 1), argStr(args, 2)), nil
		}),
		"ownerNote":            "Eigentümer erreichen jeden Ort.",
		"allGroups":            "Alle Gruppen",
		"allGroupsLine":        "Alle Gruppen in diesem PiG Roam mit dem Ort, der sie verwaltet",
		"noGroupsYet":          "Noch keine Gruppen. Über Teilen an einem Ort kannst du eine erstellen.",
		"managedByOwnersShort": "den Eigentümern",
		"allLinks":             "Alle Einladungslinks",
		"allLinksLine":         "Alle offenen Einladungslinks in diesem PiG Roam, nach Ort",
		"noLinksYet":           "Keine offenen Einladungslinks.",
		"allPeople":            "Alle Personen",
		"allPeopleLine":        "Alle Personen in diesem PiG Roam mit den Orten, an denen sie eine Rolle haben",
		"noPeopleYet":          "Bisher nur die Eigentümer.",
		"noRoles":              "Keine Rollen",
		"rolesCount": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.things.page.rolesCount: expected 2 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 1) == 1, func() string { return argStr(args, 0) }, func() string { return fmt.Sprintf("%s · +%s", argStr(args, 0), fmt.Sprintf("%d", argInt(args, 1)-1)) }), nil
		}),
		"signInsLine": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.things.page.signInsLine: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("%s · zuletzt verwendet %s", ternaryCount(argInt(args, 0) == 1, func() string { return "1 Anmeldung" }, func() string { return fmt.Sprintf("%s Anmeldungen", argNumStr(args, 0)) }), formatTimeOpt(lang, argFloat(args, 1), "UNTIL")), nil
		}),
		"signInsCount": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.signInsCount: expected 1 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 0) == 1, func() string { return "1 Anmeldung" }, func() string { return fmt.Sprintf("%s Anmeldungen", argNumStr(args, 0)) }), nil
		}),
		"signIns":   "Anmeldungen",
		"noSignIns": "Nicht angemeldet",
		"personSheetLine": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.personSheetLine: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Person · %s", argStr(args, 0)), nil
		}),
		"roles":    "Rollen",
		"roleNone": "Ausgeschlossen",
		"roleOnThing": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.things.page.roleOnThing: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("%s in %s", argStr(args, 1), argStr(args, 0)), nil
		}),
		"removeFromPlace": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.things.page.removeFromPlace: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("%s aus %s entfernen?", argStr(args, 0), argStr(args, 1)), nil
		}),
		"removeFromPlaceText": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.removeFromPlaceText: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Entfernt die Rolle dort; %s bleibt in diesem PiG Roam mit den Rechten an anderen Orten.", argStr(args, 0)), nil
		}),
		"endSignIns": "Anmeldungen beenden",
		"endSignInsTitle": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.endSignInsTitle: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Anmeldungen von %s beenden?", argStr(args, 0)), nil
		}),
		"endSignInsText": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.endSignInsText: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Jedes als %s angemeldete Gerät wird sofort abgemeldet. Die Person bleibt in diesem PiG Roam und kann sich über einen Einladungslink erneut anmelden.", argStr(args, 0)), nil
		}),
		"endSignInsAct": "Anmeldungen beenden",
		"removeFromPi":  "Aus diesem PiG Roam entfernen",
		"removeFromPiTitle": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.removeFromPiTitle: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s aus diesem PiG Roam entfernen?", argStr(args, 0)), nil
		}),
		"removeFromPiText": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.removeFromPiText: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Die Rollen und Gruppenmitgliedschaften von %s werden entfernt, die offenen Einladungslinks widerrufen und die Anmeldungen beendet. Was die Person erstellt hat, bleibt erhalten, ebenso die Rollen, die sie anderen gegeben hat.", argStr(args, 0)), nil
		}),
		"removeAct":        "Entfernen",
		"removeFromPiNote": "Entfernen nimmt die Person aus allen Orten; was sie erstellt hat, bleibt erhalten.",
		"ownerNotManaged":  "Eigentümer können hier nicht entfernt oder abgemeldet werden.",
		"removeFromGroup": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.removeFromGroup: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Aus %s entfernen", argStr(args, 0)), nil
		}),
		"removeMemberNote": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.things.page.removeMemberNote: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("Entfernt %s aus %s; die Person behält ihre Rechte an anderen Orten.", argStr(args, 0), argStr(args, 1)), nil
		}),
		"memberNoPage": "Die Seite dieser Person öffnet sich an einem Ort, den du mit ihr teilst.",
		"usedIn":       "Verwendet in",
		"roleInPlace": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.roleInPlace: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Rolle in %s", argStr(args, 0)), nil
		}),
		"noRole":    "Keine Rolle",
		"groupName": "Gruppe",
		"groupManagedBy": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.groupManagedBy: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Gruppe · verwaltet von %s", argStr(args, 0)), nil
		}),
		"groupNote": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.groupNote: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Die Admins von %s fügen Mitglieder hinzu und entfernen sie. Gib der Gruppe hier eine Rolle oder tritt ihr über einen Einladungslink bei.", argStr(args, 0)), nil
		}),
		"roleHere":            "Rolle hier",
		"inviteRole":          "Ihre Rolle",
		"inviteTarget":        "Nach",
		"inviteThisPlace":     "Dieser Ort",
		"inviteTargetLoading": "Wird geladen…",
		"inviteTargetGone":    "Nicht mehr verfügbar",
		"inviteTargetAgain":   "Das ausgewählte Ding ist nicht mehr verfügbar. Wähle erneut, wohin du einladen möchtest.",
		"inviteUses":          "Verwendungen",
		"usesNumber":          "Eine Anzahl",
		"usesUnlimited":       "Unbegrenzt",
		"usesCount":           "Anzahl der Verwendungen",
		"hour":                "1 Stunde",
		"inviteAdminMany":     "Alle, die diesen Link öffnen, werden hier Admin.",
		"previewTitle":        "Was sie sehen werden",
		"previewNothing":      "Mit dieser Rolle haben sie hier keinen Zugriff auf Dinge.",
		"previewLine": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.things.page.previewLine: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("%s: %s", argStr(args, 0), argStr(args, 1)), nil
		}),
		"previewAgentMachines": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.previewAgentMachines: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Der Agent dieser Sitzung arbeitet auf: %s", argStr(args, 0)), nil
		}),
		"livesHere": "Liegt hier",
		"kindIn": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.things.page.kindIn: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("%s · in %s", argStr(args, 0), argStr(args, 1)), nil
		}),
		"kindFrom": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.things.page.kindFrom: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("%s · aus %s", argStr(args, 0), argStr(args, 1)), nil
		}),
		"inPlace": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.inPlace: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("in %s", argStr(args, 0)), nil
		}),
		"fromPlace": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.fromPlace: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("aus %s", argStr(args, 0)), nil
		}),
		"readOnlyFrom": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.readOnlyFrom: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Aus %s · hier nur lesbar", argStr(args, 0)), nil
		}),
		"hideFrom": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.hideFrom: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Aus %s · Hier deaktivieren", argStr(args, 0)), nil
		}),
		"editWhereItLives": "Dort bearbeiten, wo es liegt ›",
		"manage":           "Verwalten",
		"moveOpen":         "Verschieben…",
		"move":             "Verschieben",
		"personView":       "Person",
		"groupView":        "Gruppe",
		"owner":            "Eigentümer",
		"you":              "Du",
		"throughGroup": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.throughGroup: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("über %s", argStr(args, 0)), nil
		}),
		"groups":        "Gruppen",
		"noGroups":      "In keiner Gruppe.",
		"members":       "Mitglieder",
		"noMembers":     "Noch niemand in dieser Gruppe.",
		"membersHidden": "Du kannst nicht sehen, wer in dieser Gruppe ist.",
		"addMember":     "Mitglied hinzufügen",
		"removeMember":  "Entfernen",
		"deleteGroupText": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.things.page.deleteGroupText: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("%s Die Rollen und offenen Einladungslinks von %s entfallen. Das lässt sich nicht rückgängig machen.", ternaryCount(argInt(args, 1) == 0, func() string { return fmt.Sprintf("Niemand ist in %s.", argStr(args, 0)) }, func() string {
				return ternaryCount(argInt(args, 1) == 1, func() string { return "Das Mitglied bleibt in diesem PiG Roam und verlässt die Gruppe." }, func() string {
					return fmt.Sprintf("Die %s Mitglieder bleiben in diesem PiG Roam und verlassen die Gruppe.", argNumStr(args, 1))
				})
			}), argStr(args, 0)), nil
		}),
		"account":     "Konto",
		"yourSignIns": "Deine Anmeldungen",
		"managedByNamed": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.managedByNamed: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Verwaltet von %s", argStr(args, 0)), nil
		}),
		"managedElsewhere": "Von einem anderen Arbeitsbereich verwaltet",
		"managedByOwners":  "Von den Eigentümern verwaltet",
		"managedByProvider": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.managedByProvider: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Von %s", argStr(args, 0)), nil
		}),
		"addedByHand":  "Manuell hinzugefügt",
		"throughShare": "Durch Teilen",
		"fromSource": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.fromSource: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Von %s", argStr(args, 0)), nil
		}),
		"moveTitle": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.moveTitle: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s verschieben", argStr(args, 0)), nil
		}),
		"moveTo": "Ziel",
		"moveHere": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.moveHere: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Nach %s verschieben", argStr(args, 0)), nil
		}),
		"moveUp":          "Nach oben",
		"moveConfirm":     "Verschieben",
		"moveNothingLost": "Was hier geerbt wird und wer hier ist, bleiben unverändert.",
		"moveLostThings": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.moveLostThings: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Gilt hier nicht mehr: %s", argStr(args, 0)), nil
		}),
		"moveUnseenThings": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.moveUnseenThings: expected 1 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 0) == 1, func() string { return "1 weiteres Ding, das du nicht sehen kannst" }, func() string { return fmt.Sprintf("%s weitere Dinge, die du nicht sehen kannst", argNumStr(args, 0)) }), nil
		}),
		"moveLostPeople": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.moveLostPeople: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Nicht mehr hier: %s", argStr(args, 0)), nil
		}),
		"moveUnseenPeople": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.moveUnseenPeople: expected 1 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 0) == 1, func() string { return "1 weitere Person" }, func() string { return fmt.Sprintf("%s weitere Personen", argNumStr(args, 0)) }), nil
		}),
		"moveGroupUses": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.moveGroupUses: expected 1 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 0) == 1, func() string { return "1 Verwendung einer dort nicht nutzbaren Gruppe wird entfernt" }, func() string {
				return fmt.Sprintf("%s Verwendungen dort nicht nutzbarer Gruppen werden entfernt", argNumStr(args, 0))
			}), nil
		}),
		"moveChoices": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 3 {
				return "", fmt.Errorf("pi.things.page.moveChoices: expected 3 args, got %d", len(args))
			}
			return fmt.Sprintf("%s: %s verwenden hier %s", argStr(args, 1), argNumStr(args, 0), argStr(args, 2)), nil
		}),
		"moveUnseenThing":     "ein Ding, das du nicht sehen kannst",
		"moveArchivedLeftOut": "Archivierte Orte darunter werden nicht mitgezählt.",
		"movedTo": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.things.page.movedTo: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("%s nach %s verschoben", argStr(args, 0), argStr(args, 1)), nil
		}),
		"moveUndo": "Rückgängig",
		"rowActions": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.page.rowActions: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Aktionen für %s", argStr(args, 0)), nil
		}),
	},
}
