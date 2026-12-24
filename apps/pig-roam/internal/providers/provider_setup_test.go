// SPDX-License-Identifier: MIT

package providers

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/chord/delta"
)

func setupFixture(t *testing.T, models string) (*SetupStore, string) {
	t.Helper()
	agent := t.TempDir()
	path := filepath.Join(agent, "models.json")
	if models != "" {
		if err := os.WriteFile(path, []byte(models), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return OpenSetup(agent, t.TempDir()), path
}

func object(t *testing.T, text string) *delta.JsonObject {
	t.Helper()
	v, err := delta.DecodeJson([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return v.(*delta.JsonObject)
}

func noKey(string) error { return nil }

func TestMakeCompatibleEndpointKeepsTheFileAndHidesTheKey(t *testing.T) {
	s, path := setupFixture(t, `{"other":1,"providers":{"localhost-11434":{"baseUrl":"http://x/v1","api":"openai-completions","apiKey":"sk-literal","headers":{"X-Secret":"hush"},"models":[{"id":"a"}]}}}`)
	var saved string
	made, err := s.Make("http://localhost:11434/v1", "openai-completions", "", func(v string) error { saved = v; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if made.ID != "localhost-11434-2" || made.Name != "localhost:11434" || made.Kept || made.Key.Kind != "stored" || saved != KeyVariable(made.ID) {
		t.Fatalf("made = %+v, key saved as %q", made, saved)
	}
	raw, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(raw), "{\n  \"other\": 1,") || !strings.Contains(string(raw), `"apiKey": "$`+saved+`"`) {
		t.Fatalf("models.json = %s", raw)
	}
	list, err := s.List()
	if err != nil || len(list) != 2 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	shown, _ := json.Marshal(list)
	if strings.Contains(string(shown), "sk-literal") || strings.Contains(string(shown), "hush") {
		t.Fatalf("a file's key or header is shown: %s", shown)
	}
	if file := list[0]; !file.Kept || file.Key.Where != "file" || file.Headers[0].Kind != "set" || file.Entry != nil {
		t.Fatalf("the file's provider = %+v", file)
	}
}

func TestAFilesProviderIsNotChangedHere(t *testing.T) {
	s, path := setupFixture(t, `{"providers":{"box":{"baseUrl":"http://x/v1","api":"openai-completions","models":[{"id":"a"}]}}}`)
	before, _ := os.ReadFile(path)
	if _, err := s.Change("box", "", SetConnection(map[string]any{"baseUrl": "http://y/v1"})); err == nil {
		t.Error("a file's address was changed")
	}
	if err := s.Remove("box"); err == nil {
		t.Error("a file's provider was removed")
	}
	if _, _, err := s.References("box"); err == nil {
		t.Error("a file's references were read")
	}
	if err := s.Rename("box", " My box "); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Errorf("models.json changed: %s", after)
	}
	if of, _ := s.Of("box"); of.Name != "My box" {
		t.Errorf("name = %q", of.Name)
	}
}

func TestChangeChecksTheEntryAndTheRevision(t *testing.T) {
	s, _ := setupFixture(t, "")
	made, err := s.Make("http://127.0.0.1:9/v1", "openai-completions", "Box", noKey)
	if err != nil {
		t.Fatal(err)
	}
	one := "Bearer $5 !"
	after, err := s.Change(made.ID, made.Revision, SetHeader("X-A", &one, false))
	if err != nil || !reflect.DeepEqual(after.Headers, []HeaderShown{{Name: "X-A", Kind: "plain", Value: one}}) {
		t.Fatalf("headers = %+v, %v", after.Headers, err)
	}
	if _, err := s.Change(made.ID, made.Revision, SetHeader("X-A", nil, false)); !errors.Is(err, ErrSetupChanged) {
		t.Errorf("a stale change = %v", err)
	}
	ref := "$BOX_KEY"
	if _, err := s.Change(made.ID, "", SetHeader("x-a", &ref, true)); err != nil {
		t.Fatal(err)
	}
	if key, headers, _ := s.References(made.ID); key != "" || !reflect.DeepEqual(headers, map[string]string{"x-a": ref}) {
		t.Errorf("references = %q %v", key, headers)
	}
	for name, edit := range map[string]func(*delta.JsonObject) error{
		"address":        SetConnection(map[string]any{"baseUrl": "ftp://x"}),
		"no address":     SetConnection(map[string]any{"baseUrl": nil}),
		"api":            SetConnection(map[string]any{"api": "telnet"}),
		"field":          SetConnection(map[string]any{"apiKey": "sk"}),
		"key in json":    ReplaceEntry(object(t, `{"apiKey":"sk","baseUrl":"http://x","api":"openai-completions"}`)),
		"literal key":    SetKeyReference("sk-typed"),
		"model with key": SetModel("m", object(t, `{"id":"m","apiKey":"sk"}`)),
		"model's id":     SetModel("m", object(t, `{"id":"n"}`)),
		"model size":     SetModel("m", object(t, `{"id":"m","contextWindow":1.5}`)),
		"header name":    SetHeader("X A", &ref, true),
	} {
		var refusal *SetupError
		if _, err := s.Change(made.ID, "", edit); !errors.As(err, &refusal) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.Change(made.ID, "", SetModel("m", object(t, `{"id":"m","name":"Em","reasoning":true}`))); err != nil {
		t.Fatal(err)
	}
	after, _ = s.Change(made.ID, "", ReplaceEntry(object(t, `{"baseUrl":"http://y/v1","api":"openai-responses"}`)))
	if after.BaseURL != "http://y/v1" || len(after.Models) != 0 || after.Key.Kind != "stored" || len(after.Headers) != 1 {
		t.Errorf("replaced = %+v", after)
	}
	if err := s.Remove(made.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.List(); len(list) != 0 {
		t.Errorf("left = %+v", list)
	}
}

func TestBuiltInProviderGetsAnEntryOnlyWhileItSaysSomething(t *testing.T) {
	s, path := setupFixture(t, "")
	of, err := s.Change("anthropic", "none", SetOverride("m", object(t, `{"contextWindow":5000}`)))
	if err != nil || of.Name != "Anthropic" || of.Compatible || of.Kept || of.Overrides["m"] == nil {
		t.Fatalf("anthropic = %+v, %v", of, err)
	}
	if _, err := s.Change("anthropic", "", SetOverride("m", object(t, `{"contextWindow":null}`))); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), "anthropic") {
		t.Errorf("an empty entry stayed: %s", raw)
	}
}

func TestCommentsInModelsFileAreReadAndNotLost(t *testing.T) {
	text := "{\n // mine\n \"providers\": {\"box\": {\"baseUrl\": \"http://x/v1\", \"api\": \"openai-completions\", \"models\": [{\"id\": \"a\"},]}, /* end */ }\n}"
	s, path := setupFixture(t, text)
	list, err := s.List()
	if err != nil || len(list) != 1 || list[0].BaseURL != "http://x/v1" {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if _, err := s.Make("http://y/v1", "openai-completions", "", noKey); err == nil {
		t.Error("the comments were dropped")
	}
	if after, _ := os.ReadFile(path); string(after) != text {
		t.Errorf("models.json changed: %s", after)
	}
}

func TestConfigVariables(t *testing.T) {
	for value, want := range map[string][]string{
		"sk-abc": nil, "$A": {"A"}, "${A}x$B$A": {"A", "B"}, "$$A": nil, "$!x": nil, "a$": nil, "${a b}": nil, "${A": nil,
	} {
		if command, got := configVariables(value); command || !reflect.DeepEqual(got, want) {
			t.Errorf("%q reads %v %v, want %v", value, command, got, want)
		}
	}
	if command, _ := configVariables("!cat key"); !command {
		t.Error("a command is not read as one")
	}
	for _, text := range []string{"a", "$A", "!run", "$$", "a$!b", "${X}"} {
		if got := plainValue(literalValue(text)); got != text || isReference(literalValue(text)) {
			t.Errorf("%q is written %q and read %q", text, literalValue(text), got)
		}
	}
	if KeyVariable("a-b") == KeyVariable("a.b") || KeyVariable("a_b") == KeyVariable("a-b") {
		t.Error("two providers share a variable")
	}
}
