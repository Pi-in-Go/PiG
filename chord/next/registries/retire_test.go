package registries_test

import (
	"errors"
	"testing"

	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

func TestUsableAndCascadingRetirement(t *testing.T) {
	t.Run("Usable matches value and failure-with-last only", func(t *testing.T) {
		if !registries.Usable(state.NativeStart[string]{Kind: state.StartValue, Value: "ok"}) {
			t.Fatal("StartValue should be Usable")
		}
		if !registries.Usable(state.NativeStart[string]{Kind: state.StartFailed, Error: errors.New("e"), HasLast: true, Last: "old"}) {
			t.Fatal("StartFailed with HasLast should be Usable")
		}
		if registries.Usable(state.NativeStart[string]{Kind: state.StartFailed, Error: errors.New("e"), HasLast: false}) {
			t.Fatal("StartFailed without HasLast should not be Usable")
		}
	})

	t.Run("removing an input of A retires B derived from A via ContributionRegistry", func(t *testing.T) {
		A := mustDefine[string, string](t, "app.a", 1)
		B := mustDefine[string, string](t, "app.b", 1)
		e := newEnv(t)

		failB := false
		recA := serve(e, A, registries.RegistryProvider[string, string]{
			Compose: func(table registries.RegistryTable[string], _ registries.ComposeContext) (string, error) {
				out := ""
				for _, entry := range table {
					out += entry.Value
				}
				return out, nil
			},
		})
		recB := serve(e, B, registries.RegistryProvider[string, string]{
			Compose: func(table registries.RegistryTable[string], _ registries.ComposeContext) (string, error) {
				if failB {
					return "", errors.New("b failed")
				}
				out := "B:"
				for _, entry := range table {
					out += entry.Value
				}
				return out, nil
			},
		})

		cA := contribute(e, A, "@test/p1", "", registries.ContributionContent{Kind: registries.ContributionPlain, Value: "hello"})
		valA := recA.Value(A.Version)
		contribute(e, B, "@test/p2", "", registries.ContributionContent{Kind: registries.ContributionRegistry, Registry: valA})

		valB := recB.Value(B.Version)
		if got, err := readSourceValue(valB); err != nil || got != "B:hello" {
			t.Fatalf("initial B = %v, %v; want B:hello", got, err)
		}

		// Now make B fail when recomposed, and remove cA from A:
		// B's last good composition was derived from cA, so retiring cA drops B's last good composition too!
		failB = true
		e.change(func() { recA.Remove(cA) })

		if got, err := readSourceValue(valB); err == nil || err.Error() != "b failed" {
			t.Fatalf("B after removing cA with failing B = %v, %v; want error 'b failed'", got, err)
		}
	})

	t.Run("cyclic ContributionRegistry A <-> B terminates Retire without infinite recursion", func(t *testing.T) {
		A := mustDefine[string, string](t, "app.ring-a", 1)
		B := mustDefine[string, string](t, "app.ring-b", 1)
		e := newEnv(t)

		recA := serve(e, A, registries.RegistryProvider[string, string]{
			Compose: func(registries.RegistryTable[string], registries.ComposeContext) (string, error) { return "a", nil },
		})
		recB := serve(e, B, registries.RegistryProvider[string, string]{
			Compose: func(registries.RegistryTable[string], registries.ComposeContext) (string, error) { return "b", nil },
		})
		c1 := contribute(e, A, "@test/p1", "", registries.ContributionContent{Kind: registries.ContributionRegistry, Registry: recB.Value(B.Version)})
		contribute(e, B, "@test/p2", "", registries.ContributionContent{Kind: registries.ContributionRegistry, Registry: recA.Value(A.Version)})

		// Removing c1 walks A -> B -> A and terminates cleanly.
		e.change(func() { recA.Remove(c1) })
	})
}
