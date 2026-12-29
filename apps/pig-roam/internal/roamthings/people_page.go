package roamthings

// Page-side hold helpers for Group, Person, and Me (`useGroup`, `usePerson`, `useMe`).
// Upstream: apps/p4/src/things/people-page.ts.

// GroupPageHold resolves a held Group reference when live, else nil.
func GroupPageHold(live bool, group *GroupObject) *GroupObject {
	if !live {
		return nil
	}
	return group
}

// PersonPageHold resolves a held Person reference when personID is non-empty and live, else nil.
func PersonPageHold(personID string, live bool, person *PersonObject) *PersonObject {
	if personID == "" || !live {
		return nil
	}
	return person
}

// MePageHold returns the watched MeValue when live, else nil (loading).
func MePageHold(live bool, me *MeValue) *MeValue {
	if !live {
		return nil
	}
	return me
}
