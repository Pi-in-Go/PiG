package codemode

import "testing"

type namedTool struct {
	name string
	id   int
}

func TestFindToolNamed(t *testing.T) {
	t.Parallel()
	tools := []namedTool{
		{name: "delete_file", id: 1},
		{name: "list-items", id: 2},
		{name: "read_a", id: 3},
		{name: "read-a", id: 4},
	}
	nameOf := func(tool namedTool) string { return tool.name }

	t.Run("exact match wins even when comparable names collide", func(t *testing.T) {
		got, ok := FindToolNamed(tools, nameOf, "read-a")
		if !ok || got.id != 4 {
			t.Fatalf("FindToolNamed exact = (%+v, %v), want id=4", got, ok)
		}
	})

	t.Run("unique comparable match succeeds", func(t *testing.T) {
		got, ok := FindToolNamed(tools, nameOf, "DeleteFile")
		if !ok || got.id != 1 {
			t.Fatalf("FindToolNamed comparable = (%+v, %v), want id=1", got, ok)
		}
		got, ok = FindToolNamed(tools, nameOf, "listItems")
		if !ok || got.id != 2 {
			t.Fatalf("FindToolNamed listItems = (%+v, %v), want id=2", got, ok)
		}
	})

	t.Run("ambiguous comparable match returns false", func(t *testing.T) {
		got, ok := FindToolNamed(tools, nameOf, "readA")
		if ok || got != (namedTool{}) {
			t.Fatalf("FindToolNamed ambiguous = (%+v, %v), want zero/false", got, ok)
		}
	})

	t.Run("missing tool returns false", func(t *testing.T) {
		if _, ok := FindToolNamed(tools, nameOf, "missing"); ok {
			t.Fatal("expected false for missing tool")
		}
		if _, ok := FindToolNamed([]namedTool(nil), nameOf, "delete_file"); ok {
			t.Fatal("expected false for empty slice")
		}
	})
}

func TestComparableNameAndPendingNamespaceOf(t *testing.T) {
	t.Parallel()
	if got := ComparableName("Delete-File_2"); got != "deletefile2" {
		t.Fatalf("ComparableName = %q, want %q", got, "deletefile2")
	}
	ns, ok := PendingNamespaceOf("mcp__docs__search", []string{"mcp", "mcp__docs", "other"})
	if !ok || ns != "mcp__docs" {
		t.Fatalf("PendingNamespaceOf = (%q, %v), want (%q, true)", ns, ok, "mcp__docs")
	}
	if _, ok := PendingNamespaceOf("plain_tool", []string{"mcp"}); ok {
		t.Fatal("expected no pending namespace match")
	}
}
