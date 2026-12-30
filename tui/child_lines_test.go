package tui

import (
	"context"
	"slices"
	"testing"
)

// TestContainerRenderChildLinesAndRenderedChildLines verifies upstream
// Container[RENDER_CHILD_LINES] (packages/tui/src/tui.ts:707) and
// Container[RENDERED_CHILD_LINES] (packages/tui/src/tui.ts:713).
func TestContainerRenderChildLinesAndRenderedChildLines(t *testing.T) {
	c := NewContainer()
	if got := c.RenderedChildLines(); got != nil {
		t.Fatalf("RenderedChildLines before render = %+v, want nil", got)
	}

	first := NewText("alpha")
	nested := NewContainer()
	nested.AddChild(NewText("beta"))
	nested.AddChild(NewText("gamma"))
	c.AddChild(first)
	c.AddChild(nested)

	cl := c.RenderChildLines(20)
	if cl == nil {
		t.Fatal("RenderChildLines returned nil")
	}
	if cl.Width != 20 {
		t.Fatalf("ChildLines.Width = %d, want 20", cl.Width)
	}
	if cl.Height != 3 {
		t.Fatalf("ChildLines.Height = %d, want 3", cl.Height)
	}
	if got, want := cl.JoinLines(), c.Render(20); !slices.Equal(got, want) {
		t.Fatalf("JoinLines() = %q, want %q", got, want)
	}
	if got, want := cl.JoinLines(), []string{"alpha               ", "beta                ", "gamma               "}; !slices.Equal(got, want) {
		t.Fatalf("JoinLines() = %q, want %q", got, want)
	}
	if got := c.RenderedChildLines(); got != cl {
		t.Fatalf("RenderedChildLines() = %p, want %p", got, cl)
	}
	if got := GetRenderedChildLines(c); got != cl {
		t.Fatalf("GetRenderedChildLines(c) = %p, want %p", got, cl)
	}

	// Subclasses embedding Container inherit RenderChildLines and RenderedChildLines.
	v := NewVStack([]StackChild{{Component: NewText("top")}}, StackOptions{})
	vcl := v.RenderChildLines(16)
	if vcl == nil || vcl.Width != 16 {
		t.Fatalf("VStack.RenderChildLines = %+v, want width 16", vcl)
	}
	if v.RenderedChildLines() != vcl {
		t.Fatalf("VStack.RenderedChildLines() did not return last RenderChildLines snapshot")
	}
}

// TestCombinedProviderAutocompleteItemTrigger verifies upstream
// CombinedAutocompleteProvider constructor accepting (SlashCommand | AutocompleteItem)[]
// including AutocompleteItem.trigger (packages/tui/src/autocomplete.ts:326).
func TestCombinedProviderAutocompleteItemTrigger(t *testing.T) {
	p := NewCombinedProvider([]SlashCommand{
		{Value: "review", Label: "review", Description: "Run review", Trigger: "/"},
	}, t.TempDir(), "")
	got := p.GetSuggestions(context.Background(), []string{"/rev"}, 0, 4, AutocompleteSuggestionOptions{})
	if got == nil || len(got.Items) != 1 {
		t.Fatalf("GetSuggestions = %+v, want 1 item", got)
	}
	if got.Items[0].Value != "review" || got.Items[0].Trigger != "/" {
		t.Fatalf("item = %+v, want Value=review Trigger=/", got.Items[0])
	}
}
