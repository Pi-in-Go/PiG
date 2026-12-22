package things

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Message catalog ported from apps/p4/plugins/things/messages.ts:12-83.
// All 64 upstream message keys are preserved with exact key names and English text.

const MessageNamespace = ThingsPlugin

// MessageKey identifies a message in the things plugin's message catalog.
type MessageKey string

const (
	// Access & availability (7 keys: apps/p4/plugins/things/messages.ts:14-21,81)
	MsgNotGiven         MessageKey = "notGiven"
	MsgNotAvailable     MessageKey = "notAvailable"
	MsgNoView           MessageKey = "noView"
	MsgSelectionUnknown MessageKey = "selectionUnknown"
	MsgSelectionOwners  MessageKey = "selectionOwners"
	MsgCatchingUp       MessageKey = "catchingUp"
	MsgClose            MessageKey = "close"

	// Workspace & group tick labels (9 keys: apps/p4/plugins/things/messages.ts:25-33)
	MsgTickPresent      MessageKey = "tickPresent"
	MsgTickMake         MessageKey = "tickMake"
	MsgTickLink         MessageKey = "tickLink"
	MsgTickHide         MessageKey = "tickHide"
	MsgTickRename       MessageKey = "tickRename"
	MsgTickManagePeople MessageKey = "tickManagePeople"
	MsgTickManageTicks  MessageKey = "tickManageTicks"
	MsgTickSetHome      MessageKey = "tickSetHome"
	MsgTickChange       MessageKey = "tickChange"

	// Tick & grant rules (8 keys: apps/p4/plugins/things/messages.ts:22-24,63-69,80)
	MsgTickNotFor        MessageKey = "tickNotFor"
	MsgBelowLink         MessageKey = "belowLink"
	MsgGuestsCapped      MessageKey = "guestsCapped"
	MsgGuestsOut         MessageKey = "guestsOut"
	MsgManagementToNamed MessageKey = "managementToNamed"
	MsgOwnerManageTicks  MessageKey = "ownerManageTicks"
	MsgWhoMayNeedsManage MessageKey = "whoMayNeedsManage"
	MsgMakeRetired       MessageKey = "makeRetired"

	// People & groups (4 keys: apps/p4/plugins/things/messages.ts:34-36,62)
	MsgNotOffered          MessageKey = "notOffered"
	MsgMarkBelow           MessageKey = "markBelow"
	MsgGroupNotManaged     MessageKey = "groupNotManaged"
	MsgGroupOutsideSubtree MessageKey = "groupOutsideSubtree"

	// Linking, hiding & archiving (10 keys: apps/p4/plugins/things/messages.ts:37-40,44-45,47,53-54,68)
	MsgMayNotLink            MessageKey = "mayNotLink"
	MsgNotLinkedHere         MessageKey = "notLinkedHere"
	MsgFromAboveOnly         MessageKey = "fromAboveOnly"
	MsgLeafHoldsNoWorkspaces MessageKey = "leafHoldsNoWorkspaces"
	MsgLastLink              MessageKey = "lastLink"
	MsgNotWorkspaceBelow     MessageKey = "notWorkspaceBelow"
	MsgRestoreFromNearest    MessageKey = "restoreFromNearest"
	MsgFixedHereOnly         MessageKey = "fixedHereOnly"
	MsgFixedStays            MessageKey = "fixedStays"
	MsgNotHere               MessageKey = "notHere"

	// Making & requirements (7 keys: apps/p4/plugins/things/messages.ts:41-43,46,52,55-56)
	MsgMayNotMake      MessageKey = "mayNotMake"
	MsgNotMadeHere     MessageKey = "notMadeHere"
	MsgOneHere         MessageKey = "oneHere"
	MsgStillMaking     MessageKey = "stillMaking"
	MsgMakeRefused     MessageKey = "makeRefused"
	MsgRequirementLost MessageKey = "requirementLost"
	MsgModelNotOffered MessageKey = "modelNotOffered"

	// Moving (4 keys: apps/p4/plugins/things/messages.ts:48-51)
	MsgMayNotMove          MessageKey = "mayNotMove"
	MsgMayNotMoveWorkspace MessageKey = "mayNotMoveWorkspace"
	MsgNotMovedHere        MessageKey = "notMovedHere"
	MsgMoveIntoItself      MessageKey = "moveIntoItself"

	// Generic nouns & WhoMay provenance reasons (15 keys: apps/p4/plugins/things/messages.ts:57-61,70-79)
	MsgAThing             MessageKey = "aThing"
	MsgWorkspaces         MessageKey = "workspaces"
	MsgPi                 MessageKey = "pi"
	MsgPlainWorkspace     MessageKey = "plainWorkspace"
	MsgAnAgent            MessageKey = "anAgent"
	MsgWhoMayVetoed       MessageKey = "whoMayVetoed"
	MsgWhoMayMaker        MessageKey = "whoMayMaker"
	MsgWhoMayDefault      MessageKey = "whoMayDefault"
	MsgWhoMayGuestDefault MessageKey = "whoMayGuestDefault"
	MsgWhoMayOther        MessageKey = "whoMayOther"
	MsgWhoMayOwner        MessageKey = "whoMayOwner"
	MsgWhoMayEveryone     MessageKey = "whoMayEveryone"
	MsgWhoMayAgents       MessageKey = "whoMayAgents"
	MsgWhoMayGroup        MessageKey = "whoMayGroup"
	MsgWhoMayTick         MessageKey = "whoMayTick"
)

// Message builds a contracts.MessageData in the p4.things namespace.
func Message(key MessageKey, params ...any) contracts.MessageData {
	if params == nil {
		params = []any{}
	}
	return contracts.MessageData{
		Namespace: MessageNamespace,
		Key:       string(key),
		Params:    params,
	}
}

// EnglishCatalog renders every key in the p4.things message catalog in English.
var EnglishCatalog = map[MessageKey]func(params ...any) string{
	MsgNotGiven:         staticMsg("You have no access to this here."),
	MsgNotAvailable:     staticMsg("Not available"),
	MsgNoView:           staticMsg("Nothing here shows this yet."),
	MsgSelectionUnknown: staticMsg("This list isn't available."),
	MsgSelectionOwners:  staticMsg("Only an owner may see this list."),
	MsgCatchingUp:       staticMsg("This was just updated. Try again in a moment."),
	MsgTickNotFor: func(params ...any) string {
		var tick, party any
		if len(params) > 0 {
			tick = params[0]
		}
		if len(params) > 1 {
			party = params[1]
		}
		return fmt.Sprintf("%v cannot be given to %v.", tick, party)
	},
	MsgBelowLink:             staticMsg("Ticks are given where this is linked; here they can only be taken away."),
	MsgTickPresent:           staticMsg("Present"),
	MsgTickMake:              staticMsg("Make"),
	MsgTickLink:              staticMsg("Link"),
	MsgTickHide:              staticMsg("Hide"),
	MsgTickRename:            staticMsg("Rename"),
	MsgTickManagePeople:      staticMsg("Manage people"),
	MsgTickManageTicks:       staticMsg("Manage ticks"),
	MsgTickSetHome:           staticMsg("Set the home for everyone"),
	MsgTickChange:            staticMsg("Change members"),
	MsgNotOffered:            staticMsg("This person can't be added here: put them in a workspace you share first, or invite them."),
	MsgMarkBelow:             staticMsg("A newer value was already saved here."),
	MsgGroupNotManaged:       staticMsg("This group's members are changed by its manager, not here."),
	MsgMayNotLink:            staticMsg("To link this here you need Link here and where it comes from above."),
	MsgNotLinkedHere:         staticMsg("This is not linked here."),
	MsgFromAboveOnly:         staticMsg("Only what comes from above can be hidden here; unlink what is linked here."),
	MsgLeafHoldsNoWorkspaces: staticMsg("This holds no workspaces."),
	MsgMayNotMake:            staticMsg("You may not make this here."),
	MsgNotMadeHere:           staticMsg("This kind of workspace can't be made here."),
	MsgOneHere:               staticMsg("There is one here already."),
	MsgLastLink:              staticMsg("This is its last place now: removing it here deletes it."),
	MsgNotWorkspaceBelow:     staticMsg("This is not a workspace below this one."),
	MsgStillMaking:           staticMsg("This is still being set up. Try again in a moment."),
	MsgRestoreFromNearest:    staticMsg("Restore this from the nearest workspace above it that isn't archived."),
	MsgMayNotMove:            staticMsg("To move this you need Link here and where it is now."),
	MsgMayNotMoveWorkspace:   staticMsg("To move this you need Link where it is now and where it goes."),
	MsgNotMovedHere:          staticMsg("This kind of workspace can't go here."),
	MsgMoveIntoItself:        staticMsg("A workspace can't move into itself or a workspace below it."),
	MsgMakeRefused:           staticMsg("This could not be made: something changed meanwhile. Try again."),
	MsgFixedHereOnly:         staticMsg("This belongs to its workspace: it can't be linked anywhere else."),
	MsgFixedStays:            staticMsg("This belongs to its workspace: it can't be removed or moved."),
	MsgRequirementLost:       staticMsg("This could not be made: something it needs is no longer available to you. Try again."),
	MsgModelNotOffered:       staticMsg("This could not be made: its model is not offered here any more. Choose another."),
	MsgAThing:                staticMsg("A thing"),
	MsgWorkspaces:            staticMsg("Workspaces"),
	MsgPi:                    staticMsg("PiG Roam"),
	MsgPlainWorkspace:        staticMsg("Workspace"),
	MsgAnAgent:               staticMsg("an agent"),
	MsgGroupOutsideSubtree:   staticMsg("This group belongs to another workspace: it can be used only there and below it."),
	MsgGuestsCapped:          staticMsg("Guests get no more than Everyone here has."),
	MsgGuestsOut:             staticMsg("Guests were taken out of here, so a guest link can't work."),
	MsgManagementToNamed:     staticMsg("Managing people and ticks goes to a person, a group or one session's agent, not to all agents."),
	MsgOwnerManageTicks:      staticMsg("An owner's Manage ticks can't be taken away."),
	MsgNotHere:               staticMsg("This is not here."),
	MsgWhoMayNeedsManage:     staticMsg("Changing this needs Manage ticks here."),
	MsgWhoMayVetoed:          staticMsg("Withheld for agents."),
	MsgWhoMayMaker:           staticMsg("Given as maker."),
	MsgWhoMayDefault:         staticMsg("Kind default."),
	MsgWhoMayGuestDefault:    staticMsg("A guest's default."),
	MsgWhoMayOther:           staticMsg("Given by another source."),
	MsgWhoMayOwner:           staticMsg("Given to owners."),
	MsgWhoMayEveryone:        staticMsg("Given to Everyone here."),
	MsgWhoMayAgents:          staticMsg("Given to all agents."),
	MsgWhoMayGroup: func(params ...any) string {
		var group any
		if len(params) > 0 {
			group = params[0]
		}
		return fmt.Sprintf("Given to %v.", group)
	},
	MsgWhoMayTick: func(params ...any) string {
		var tick any
		if len(params) > 0 {
			tick = params[0]
		}
		return fmt.Sprintf("Given by %v.", tick)
	},
	MsgMakeRetired: staticMsg("Nothing installed makes this any more: its grant can only be removed."),
	MsgClose:       staticMsg("Close"),
}

func staticMsg(s string) func(...any) string {
	return func(...any) string { return s }
}

// RenderMessage renders msg using EnglishCatalog (or an override catalog if provided).
func RenderMessage(msg contracts.MessageData, override ...map[MessageKey]func(...any) string) string {
	key := MessageKey(msg.Key)
	for _, cat := range override {
		if fn, ok := cat[key]; ok {
			return fn(msg.Params...)
		}
	}
	if fn, ok := EnglishCatalog[key]; ok {
		return fn(msg.Params...)
	}
	return msg.Key
}

// RefusalError is a structured invalid/denied error carrying an optional MessageData payload.
type RefusalError struct {
	Code    string // "args", "denied", "conflict", etc.
	Detail  string
	Message *contracts.MessageData
}

func (e *RefusalError) Error() string {
	if e.Message != nil && e.Detail == "" {
		return RenderMessage(*e.Message)
	}
	return e.Detail
}

// InvalidArgs builds a RefusalError with code "args".
func InvalidArgs(detail string, msg ...contracts.MessageData) *RefusalError {
	err := &RefusalError{Code: "args", Detail: detail}
	if len(msg) > 0 {
		m := msg[0]
		err.Message = &m
	}
	return err
}

// Denied builds a RefusalError with code "denied".
func Denied(detail string, msg ...contracts.MessageData) *RefusalError {
	err := &RefusalError{Code: "denied", Detail: detail}
	if len(msg) > 0 {
		m := msg[0]
		err.Message = &m
	}
	return err
}
