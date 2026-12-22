package mcp

import (
	"reflect"
	"testing"
)

func TestParseAndFormatCommandLine(t *testing.T) {
	t.Run("splits at spaces, a quoted word taken whole", func(t *testing.T) {
		got, ok := ParseCommandLine("  npx -y @acme/files   /tmp ")
		if !ok || !reflect.DeepEqual(got, CommandWords{Command: "npx", Args: []string{"-y", "@acme/files", "/tmp"}}) {
			t.Fatalf("got (%+v, %v), want npx -y @acme/files /tmp", got, ok)
		}

		got, ok = ParseCommandLine(`run 'a b' "c \"d\" \\" e\ f ''`)
		if !ok || !reflect.DeepEqual(got, CommandWords{Command: "run", Args: []string{"a b", `c "d" \`, "e f", ""}}) {
			t.Fatalf("got (%+v, %v)", got, ok)
		}

		got, ok = ParseCommandLine(`a'b'"c"`)
		if !ok || !reflect.DeepEqual(got, CommandWords{Command: "abc", Args: []string{}}) {
			t.Fatalf("got (%+v, %v), want abc []", got, ok)
		}
	})

	t.Run("refuses no word, an open quote and a trailing backslash", func(t *testing.T) {
		for _, line := range []string{"", "   ", "run 'open", `run "open`, `run \`} {
			if got, ok := ParseCommandLine(line); ok {
				t.Fatalf("ParseCommandLine(%q) = (%+v, true), want false", line, got)
			}
		}
	})

	t.Run("is written back so it reads back the same", func(t *testing.T) {
		words := CommandWords{
			Command: "/opt/my tools/server",
			Args:    []string{"--name", "it's", "", `say "hi"`, `back\slash`, "plain"},
		}
		line := FormatCommandLine(words)
		want := `'/opt/my tools/server' --name 'it'"'"'s' '' 'say "hi"' 'back\slash' plain`
		if line != want {
			t.Fatalf("FormatCommandLine = %q, want %q", line, want)
		}
		back, ok := ParseCommandLine(line)
		if !ok || !reflect.DeepEqual(back, words) {
			t.Fatalf("roundtrip = (%+v, %v), want %+v", back, ok, words)
		}
	})
}
