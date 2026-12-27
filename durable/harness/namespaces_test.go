package harness

import (
	"slices"
	"testing"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/durable"
)

func TestDeclaredAndPendingNamespaces(t *testing.T) {
	extensions := []*durable.Extension{
		{
			Name:      "ext-b",
			Namespace: &durable.ToolNamespace{Name: "zeta", Description: "first zeta", Pending: true},
			Namespaces: []*durable.ToolNamespace{
				nil,
				{Name: "alpha", Description: "first alpha", Pending: false},
			},
			Tools: []*durable.ToolRegistration{
				{
					ToolSchema: ai.ToolSchema{Name: "tool1"},
					Namespace:  &durable.ToolNamespace{Name: "beta", Description: "from tool", Pending: true},
				},
				{
					ToolSchema: ai.ToolSchema{Name: "tool2"},
					Namespace:  &durable.ToolNamespace{Name: "zeta", Description: "duplicate zeta", Pending: false},
				},
			},
		},
		{
			Name:      "ext-a",
			Namespace: &durable.ToolNamespace{Name: "alpha", Description: "duplicate alpha", Pending: true},
		},
	}

	declared := DeclaredNamespaces(extensions)
	if len(declared) != 3 {
		t.Fatalf("len(declared) = %d, want 3", len(declared))
	}
	names := []string{declared[0].Name, declared[1].Name, declared[2].Name}
	if !slices.Equal(names, []string{"alpha", "beta", "zeta"}) {
		t.Fatalf("declared names = %v, want [alpha beta zeta]", names)
	}
	// First declaration wins for duplicates.
	if declared[0].Description != "first alpha" || declared[0].Pending {
		t.Fatalf("alpha = %+v, want first declaration with Pending=false", declared[0])
	}
	if declared[2].Description != "first zeta" || !declared[2].Pending {
		t.Fatalf("zeta = %+v, want first declaration with Pending=true", declared[2])
	}

	pending := PendingNamespaces(extensions)
	if !slices.Equal(pending, []string{"beta", "zeta"}) {
		t.Fatalf("pending = %v, want [beta zeta]", pending)
	}

	if got := PendingNamespaces(nil); len(got) != 0 {
		t.Fatalf("PendingNamespaces(nil) = %v, want empty", got)
	}
}
