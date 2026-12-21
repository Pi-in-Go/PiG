package runtime

import (
	"context"
	"errors"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/signin"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// MySignInItem is one row of GET /api/me/sign-ins
// (upstream apps/p4/plugins/sign-in/contract.ts:27-35, chrome/me-page.tsx:116-144).
type MySignInItem struct {
	ID       string `json:"id"`
	Provider string `json:"provider"`
	Via      string `json:"via,omitempty"`
	Label    string `json:"label"`
	Kind     string `json:"kind"`
	Created  int64  `json:"created"`
	LastUsed int64  `json:"lastUsed"`
}

// MySignInsPage is the response of GET /api/me/sign-ins.
type MySignInsPage struct {
	Me        *things.MeInfo `json:"me"`
	OwnSignIn string         `json:"ownSignIn,omitempty"`
	Rows      []MySignInItem `json:"rows"`
	MoreAfter bool           `json:"moreAfter"`
	Next      string         `json:"next,omitempty"`
}

// ListMySignIns returns a page of personID's own sign-ins ordered by lastUsed DESC, id DESC
// (upstream apps/p4/plugins/sign-in/contract.ts:46-56, sign-ins.ts:154-170).
func (r *Runtime) ListMySignIns(ctx context.Context, personID, ownSignIn string, limit int, after string) (MySignInsPage, error) {
	if r == nil {
		return MySignInsPage{}, errors.New("runtime not initialized")
	}
	w := r.ThingsWorld()
	if w == nil {
		return MySignInsPage{}, errors.New("things world not initialized")
	}
	if personID == "" {
		personID = w.MachineOwner()
	}
	me, err := w.Me(things.PersonCaller(personID))
	if err != nil {
		return MySignInsPage{}, err
	}
	if limit <= 0 || limit > 50 {
		limit = 50
	}
	page := MySignInsPage{
		Me:        me,
		OwnSignIn: ownSignIn,
		Rows:      []MySignInItem{},
	}
	client := r.SignInsClient()
	if client == nil {
		return page, nil
	}
	rows, next, err := client.RowsOfPersonByLastUse(ctx, personID, limit, after)
	if err != nil {
		return MySignInsPage{}, err
	}
	providers := r.SignInProviders().Snapshot()
	for _, row := range rows {
		via := ""
		if p, ok := providers[row.Provider]; ok {
			if s, ok := signin.EnglishMessages[p.Title.Key]; ok {
				via = s
			} else if p.Title.Key != "" {
				via = p.Title.Key
			}
		}
		page.Rows = append(page.Rows, MySignInItem{
			ID:       string(row.SignIn),
			Provider: row.Provider,
			Via:      via,
			Label:    row.Label,
			Kind:     string(row.Kind),
			Created:  row.CreatedAt,
			LastUsed: row.LastUsedAt,
		})
	}
	page.Next = next
	page.MoreAfter = next != ""
	return page, nil
}

// RevokeMySignIn revokes signInID owned by personID via SignInsController.Revoke,
// which deletes the row and closes all SignInLinks (terminals, tickets, runs, WS links)
// exactly as POST /_p4/sign-out does (upstream apps/p4/plugins/sign-in/contract.ts:54).
func (r *Runtime) RevokeMySignIn(ctx context.Context, personID string, signInID base.SignInId) (bool, error) {
	if r == nil {
		return false, errors.New("runtime not initialized")
	}
	ctrl := r.SignInController()
	if ctrl == nil {
		return false, errors.New("sign-in controller unavailable")
	}
	if personID == "" {
		if w := r.ThingsWorld(); w != nil {
			personID = w.MachineOwner()
		}
	}
	if personID == "" || signInID == "" {
		return false, nil
	}
	return ctrl.Revoke(ctx, personID, signInID)
}

// RevokeAllSignInsOf ends every sign-in of personID and closes all their SignInLinks
// (terminals, tickets, runs, WS links) via SignIns.revokeOf
// (upstream apps/p4/plugins/things/sign-outs.ts:30-73, sign-in/sign-ins.ts:252-301).
func (r *Runtime) RevokeAllSignInsOf(ctx context.Context, personID string) error {
	if r == nil || personID == "" {
		return nil
	}
	client := r.SignInsClient()
	if client == nil {
		return nil
	}
	return client.RevokeOf(ctx, []string{personID})
}

// WhoMaySnapshot is the REST projection of WhoMay
// (upstream apps/p4/plugins/things/who-may.ts:107-117, who-may-page.ts:48).
type WhoMaySnapshot struct {
	Workspace      string                               `json:"workspace"`
	Thing          string                               `json:"thing"`
	CanManage      bool                                 `json:"canManage"`
	Columns        []things.WhoMayColumn                `json:"columns"`
	Lines          []things.WhoMayLine                  `json:"lines"`
	MoreAfter      bool                                 `json:"moreAfter"`
	Kinds          map[string]things.KindView           `json:"kinds,omitempty"`
	WorkspaceKinds map[string]things.WorkspaceKindView  `json:"workspaceKinds,omitempty"`
	Interfaces     map[string]things.InterfaceOwnerView `json:"interfaces,omitempty"`
}

// GetWhoMay returns the WhoMay permission matrix for thingID in workspace
// (defaulting to Pi and thing=workspace).
func (r *Runtime) GetWhoMay(caller things.Caller, workspace, thingID string, limit int) (WhoMaySnapshot, error) {
	w := r.ThingsWorld()
	if w == nil {
		return WhoMaySnapshot{}, errors.New("things world not initialized")
	}
	ws := strings.TrimSpace(workspace)
	if ws == "" {
		ws = w.Pi()
	}
	th := strings.TrimSpace(thingID)
	if th == "" {
		th = ws
	}
	cols, lines, moreAfter, err := w.WhoMayPaged(caller, ws, th, limit)
	if err != nil {
		return WhoMaySnapshot{}, err
	}
	canManage := false
	if ans := w.Answers(ws, caller)[ws]; ans != nil {
		for _, t := range ans.Ticks {
			if t == things.TickManageTicks {
				canManage = true
				break
			}
		}
	}
	kv := w.KindsView()
	return WhoMaySnapshot{
		Workspace:      ws,
		Thing:          th,
		CanManage:      canManage,
		Columns:        cols,
		Lines:          lines,
		MoreAfter:      moreAfter,
		Kinds:          kv.Kinds,
		WorkspaceKinds: kv.WorkspaceKinds,
		Interfaces:     kv.Interfaces,
	}, nil
}

// WorkspacePeopleSnapshot is the REST projection of WhoIsHere
// (upstream apps/p4/plugins/things/who-is-here.tsx:57-140).
type WorkspacePeopleSnapshot struct {
	Workspace    string             `json:"workspace"`
	Name         string             `json:"name"`
	ShowsPeople  bool               `json:"showsPeople"`
	CanManage    bool               `json:"canManage"`
	CanHide      bool               `json:"canHide"`
	People       []things.PartyRow  `json:"people"`
	PickerPeople []things.PickerRow `json:"pickerPeople,omitempty"`
	InviteGroups []things.PickerRow `json:"inviteGroups,omitempty"`
}

// GetWorkspacePeople returns workspace people, showsPeople flag, and picker lists.
func (r *Runtime) GetWorkspacePeople(caller things.Caller, workspace string) (WorkspacePeopleSnapshot, error) {
	w := r.ThingsWorld()
	if w == nil {
		return WorkspacePeopleSnapshot{}, errors.New("things world not initialized")
	}
	ws := strings.TrimSpace(workspace)
	if ws == "" {
		ws = w.Pi()
	}
	info, err := w.WorkspaceInfo(caller, ws)
	if err != nil {
		return WorkspacePeopleSnapshot{}, err
	}
	people, err := w.PeopleList(caller, ws)
	if err != nil {
		return WorkspacePeopleSnapshot{}, err
	}
	canManage := false
	canHide := false
	if ans := w.Answers(ws, caller)[ws]; ans != nil {
		for _, t := range ans.Ticks {
			if t == things.TickManagePeople {
				canManage = true
			}
			if t == things.TickHide {
				canHide = true
			}
		}
	}
	snap := WorkspacePeopleSnapshot{
		Workspace:   ws,
		Name:        info.Name,
		ShowsPeople: info.ShowsPeople,
		CanManage:   canManage,
		CanHide:     canHide,
		People:      people,
	}
	if canManage {
		if rows, err := w.PickerList(caller, ws, "people"); err == nil {
			snap.PickerPeople = rows
		}
		if rows, err := w.PickerList(caller, ws, "inviteGroup"); err == nil {
			snap.InviteGroups = rows
		}
	}
	return snap, nil
}
