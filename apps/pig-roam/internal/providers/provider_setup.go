// SPDX-License-Identifier: MIT

package providers

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/Pi-in-Go/PiG/chord/delta"
)

// CompatibleAPIs are the APIs a compatible endpoint speaks.
// Upstream: apps/p4/plugins/providers/contract.ts COMPATIBLE_APIS.
var CompatibleAPIs = []string{
	"openai-completions",
	"openai-responses",
	"anthropic-messages",
	"google-generative-ai",
	"mistral-conversations",
}

// CompatibleName is what the compatible kind is called.
const CompatibleName = "Compatible endpoint"

// noRevision is the revision of a provider that has no configuration.
const noRevision = "none"

// SetupError is a refusal a person can cause: it names fields and rules, never a value from the configuration.
type SetupError struct{ Text string }

func (e *SetupError) Error() string { return e.Text }

func refuse(format string, args ...any) error { return &SetupError{Text: fmt.Sprintf(format, args...)} }

// ErrSetupChanged refuses a change made over a configuration that is no longer the one the person saw.
var ErrSetupChanged = &SetupError{Text: "Changed meanwhile: reload."}

var errKept = &SetupError{Text: "Set in models.json: edit the file to change it."}

// SetupStore keeps the providers' configuration: the entries in the agent's models.json, where the agent reads them,
// and beside the server's own data which of them this app made and what people call each provider. An entry it did not
// make is the file's: shown, never changed (upstream's kept provider). Keys are not here: an entry this app made names
// a variable, whose value the server's vault holds and gives to the agent (KeyVariable).
type SetupStore struct {
	modelsPath string
	ownPath    string
}

// setupMu serializes the changes of every store of this process: two servers may share an agent directory.
var setupMu sync.Mutex

// OpenSetup is the store over agentDir's models.json, with its own record in dataDir.
func OpenSetup(agentDir, dataDir string) *SetupStore {
	return &SetupStore{modelsPath: filepath.Join(agentDir, "models.json"), ownPath: filepath.Join(dataDir, "model-providers.json")}
}

type ownRecord struct {
	Made  []string          `json:"made"`
	Names map[string]string `json:"names"`
}

// HeaderShown is a provider's header as its settings show it: a plain value, or where the value comes from.
type HeaderShown struct {
	Name      string   `json:"name"`
	Kind      string   `json:"kind"` // plain | config-value | set
	Value     string   `json:"value,omitempty"`
	Command   bool     `json:"command,omitempty"`
	Variables []string `json:"variables,omitempty"`
}

// KeySource says where a configured key comes from, never the key.
type KeySource struct {
	Kind      string   `json:"kind"` // stored | none | config-value
	Where     string   `json:"where,omitempty"`
	Command   bool     `json:"command,omitempty"`
	Variables []string `json:"variables,omitempty"`
}

// ModelShown is one model a configuration adds.
type ModelShown struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	API           string   `json:"api,omitempty"`
	ContextWindow float64  `json:"contextWindow,omitempty"`
	MaxTokens     float64  `json:"maxTokens,omitempty"`
	Reasoning     bool     `json:"reasoning"`
	Input         []string `json:"input"`
}

// Setup is one provider's configuration as its settings show it.
type Setup struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Compatible bool   `json:"compatible"`
	// Kept is an entry of models.json this app did not make: its file changes it.
	Kept       bool           `json:"kept"`
	Key        KeySource      `json:"key"`
	BaseURL    string         `json:"baseUrl"`
	API        string         `json:"api"`
	AuthHeader bool           `json:"authHeader"`
	Headers    []HeaderShown  `json:"headers"`
	Models     []ModelShown   `json:"models"`
	Overrides  map[string]any `json:"overrides"`
	// Entry is the configuration as an entry of models.json, without the key and the headers. A file's is left out.
	Entry    json.RawMessage `json:"entry,omitempty"`
	Revision string          `json:"revision"`
}

func isBuiltIn(id string) (BuiltInProvider, bool) {
	for _, p := range BuiltInProviders {
		if p.ProviderType == id {
			return p, true
		}
	}
	return BuiltInProvider{}, false
}

var notSlug = regexp.MustCompile(`[^a-z0-9.]+`)
var notVariable = regexp.MustCompile(`[^A-Z0-9]`)

// KeyVariable is the variable an entry this app made reads its key from. Every byte that is not a letter or a digit is
// written as its code, so two providers never share one.
func KeyVariable(provider string) string {
	name := notVariable.ReplaceAllStringFunc(strings.ToUpper(provider), func(s string) string {
		return "_" + strings.ToUpper(hex.EncodeToString([]byte(s))) + "_"
	})
	return "PIG_ROAM_KEY_" + name
}

var variable = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*`)

// configVariables reads value as the agent does: a command, or a template and the variables it reads, each once.
// Upstream: apps/p4/plugins/providers/config-value.ts.
func configVariables(value string) (command bool, variables []string) {
	if strings.HasPrefix(value, "!") {
		return true, nil
	}
	for {
		at := strings.IndexByte(value, '$')
		if at < 0 {
			return false, variables
		}
		value = value[at+1:]
		name := ""
		switch {
		case strings.HasPrefix(value, "$"), strings.HasPrefix(value, "!"):
			value = value[1:]
		case strings.HasPrefix(value, "{"):
			end := strings.IndexByte(value, '}')
			if end < 0 {
				continue
			}
			if inner := value[1:end]; variable.FindString(inner) == inner {
				name = inner
			}
			value = value[end+1:]
		default:
			name = variable.FindString(value)
			value = value[len(name):]
		}
		if name != "" && !slices.Contains(variables, name) {
			variables = append(variables, name)
		}
	}
}

func isReference(value string) bool {
	command, variables := configVariables(value)
	return command || len(variables) > 0
}

// literalValue writes a plain text so that the agent reads it back as it is.
func literalValue(text string) string {
	text = strings.ReplaceAll(text, "$", "$$")
	if strings.HasPrefix(text, "!") {
		return "$" + text
	}
	return text
}

func plainValue(text string) string {
	return strings.NewReplacer("$$", "$", "$!", "!").Replace(text)
}

// stripComments takes what JSON has no place for out of models.json, which the agent reads with comments and a comma
// after a last member.
func stripComments(raw []byte) (plain []byte, had bool) {
	out := make([]byte, 0, len(raw))
	for i := 0; i < len(raw); i++ {
		switch c := raw[i]; {
		case c == '"':
			start := i
			for i++; i < len(raw) && raw[i] != '"'; i++ {
				if raw[i] == '\\' {
					i++
				}
			}
			out = append(out, raw[start:min(i+1, len(raw))]...)
		case c == '/' && i+1 < len(raw) && raw[i+1] == '/':
			had = true
			for i < len(raw) && raw[i] != '\n' {
				i++
			}
			out = append(out, '\n')
		case c == '/' && i+1 < len(raw) && raw[i+1] == '*':
			had = true
			end := bytes.Index(raw[i+2:], []byte("*/"))
			if end < 0 {
				return out, true
			}
			i += end + 3
		case c == '}' || c == ']':
			trimmed := bytes.TrimRight(out, " \t\r\n")
			if len(trimmed) > 0 && trimmed[len(trimmed)-1] == ',' {
				had = true
				out = trimmed[:len(trimmed)-1]
			}
			out = append(out, c)
		default:
			out = append(out, c)
		}
	}
	return out, had
}

type modelsFile struct {
	root      *delta.JsonObject
	providers *delta.JsonObject
	comments  bool
}

func (s *SetupStore) readModels() (modelsFile, error) {
	raw, err := os.ReadFile(s.modelsPath)
	if errors.Is(err, fs.ErrNotExist) || err == nil && len(bytes.TrimSpace(raw)) == 0 {
		providers := delta.NewJsonObject(0)
		return modelsFile{root: delta.JsonObjectOf("providers", providers), providers: providers}, nil
	}
	if err != nil {
		return modelsFile{}, err
	}
	plain, comments := stripComments(raw)
	value, err := delta.DecodeJson(plain)
	root, ok := value.(*delta.JsonObject)
	if err != nil || !ok {
		// The decoder's words can quote the file, which may hold a key.
		return modelsFile{}, refuse("models.json is not valid JSON: edit the file.")
	}
	providers, ok := root.Value("providers").(*delta.JsonObject)
	if !ok {
		if root.Has("providers") {
			return modelsFile{}, refuse("models.json lists no providers: edit the file.")
		}
		providers = delta.NewJsonObject(0)
		root.Set("providers", providers)
	}
	return modelsFile{root: root, providers: providers, comments: comments}, nil
}

func (s *SetupStore) writeModels(f modelsFile) error {
	if f.comments {
		return refuse("models.json has comments, which a change here would lose: edit the file.")
	}
	raw, err := json.Marshal(f.root)
	if err != nil {
		return err
	}
	var out bytes.Buffer
	if err := json.Indent(&out, raw, "", "  "); err != nil {
		return err
	}
	out.WriteByte('\n')
	return replaceFile(s.modelsPath, out.Bytes())
}

// replaceFile writes path whole or not at all, through a link to the file it names, readable by its owner only.
func replaceFile(path string, raw []byte) error {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(raw)
	if err == nil {
		err = tmp.Chmod(0o600)
	}
	if err := errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func (s *SetupStore) readOwn() (ownRecord, error) {
	own := ownRecord{Names: map[string]string{}}
	raw, err := os.ReadFile(s.ownPath)
	if errors.Is(err, fs.ErrNotExist) {
		return own, nil
	}
	if err == nil {
		err = json.Unmarshal(raw, &own)
	}
	if own.Names == nil {
		own.Names = map[string]string{}
	}
	return own, err
}

func (s *SetupStore) writeOwn(own ownRecord) error {
	raw, err := json.MarshalIndent(own, "", "  ")
	if err != nil {
		return err
	}
	return replaceFile(s.ownPath, append(raw, '\n'))
}

func text(o *delta.JsonObject, key string) string {
	s, _ := o.Value(key).(string)
	return s
}

func number(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int64:
		return float64(n)
	case json.Number:
		f, _ := n.Float64()
		return f
	}
	return 0
}

func revisionOf(entry *delta.JsonObject) string {
	if entry == nil {
		return noRevision
	}
	raw, _ := json.Marshal(entry)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:12])
}

// setupOf is what a page may know of an entry. A file's literal header is only said to be set.
func setupOf(id string, entry *delta.JsonObject, own ownRecord) Setup {
	builtIn, known := isBuiltIn(id)
	made := slices.Contains(own.Made, id)
	out := Setup{
		ID: id, Name: own.Names[id], Compatible: !known, Kept: entry != nil && !made, Key: KeySource{Kind: "none"},
		Headers: []HeaderShown{}, Models: []ModelShown{}, Overrides: map[string]any{}, Revision: revisionOf(entry),
	}
	if entry == nil {
		entry = delta.NewJsonObject(0)
	}
	for _, name := range []string{text(entry, "name"), builtIn.Name, id} {
		if out.Name == "" {
			out.Name = name
		}
	}
	out.BaseURL, out.API = text(entry, "baseUrl"), text(entry, "api")
	out.AuthHeader, _ = entry.Value("authHeader").(bool)
	if key := text(entry, "apiKey"); key != "" {
		command, variables := configVariables(key)
		where := "app"
		if out.Kept {
			where = "file"
		}
		out.Key = KeySource{Kind: "config-value", Where: where, Command: command, Variables: variables}
		if made && key == "$"+KeyVariable(id) {
			out.Key = KeySource{Kind: "stored"}
		}
	}
	if headers, ok := entry.Value("headers").(*delta.JsonObject); ok {
		for name, v := range headers.All() {
			value, _ := v.(string)
			shown := HeaderShown{Name: name, Kind: "set"}
			if command, variables := configVariables(value); command || len(variables) > 0 {
				shown = HeaderShown{Name: name, Kind: "config-value", Command: command, Variables: variables}
			} else if made {
				shown = HeaderShown{Name: name, Kind: "plain", Value: plainValue(value)}
			}
			out.Headers = append(out.Headers, shown)
		}
	}
	models, _ := entry.Value("models").([]any)
	for _, each := range models {
		model, ok := each.(*delta.JsonObject)
		if !ok || text(model, "id") == "" {
			continue
		}
		shown := ModelShown{
			ID: text(model, "id"), Name: text(model, "name"), API: text(model, "api"),
			ContextWindow: number(model.Value("contextWindow")), MaxTokens: number(model.Value("maxTokens")), Input: []string{},
		}
		if shown.Name == "" {
			shown.Name = shown.ID
		}
		if shown.API == "" {
			shown.API = out.API
		}
		shown.Reasoning, _ = model.Value("reasoning").(bool)
		inputs, _ := model.Value("input").([]any)
		for _, input := range inputs {
			if s, ok := input.(string); ok {
				shown.Input = append(shown.Input, s)
			}
		}
		if len(shown.Input) == 0 {
			shown.Input = []string{"text"}
		}
		out.Models = append(out.Models, shown)
	}
	if made || entry.Len() == 0 {
		plain := entry.Clone()
		for _, key := range []string{"apiKey", "headers", "name"} {
			plain.Delete(key)
		}
		out.Entry, _ = json.Marshal(plain)
		if overrides, ok := entry.Value("modelOverrides").(*delta.JsonObject); ok {
			for model, patch := range overrides.All() {
				out.Overrides[model] = patch
			}
		}
	}
	return out
}

// List is every provider with an entry in models.json or a name of its own, by id.
func (s *SetupStore) List() ([]Setup, error) {
	setupMu.Lock()
	defer setupMu.Unlock()
	file, err := s.readModels()
	if err != nil {
		return nil, err
	}
	own, err := s.readOwn()
	if err != nil {
		return nil, err
	}
	out := make([]Setup, 0, file.providers.Len())
	for id, v := range file.providers.All() {
		if entry, ok := v.(*delta.JsonObject); ok {
			out = append(out, setupOf(id, entry, own))
		}
	}
	for id := range own.Names {
		if !file.providers.Has(id) {
			out = append(out, setupOf(id, nil, own))
		}
	}
	slices.SortFunc(out, func(a, b Setup) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

// Of is provider id's configuration, empty when there is none.
func (s *SetupStore) Of(id string) (Setup, error) {
	setupMu.Lock()
	defer setupMu.Unlock()
	file, err := s.readModels()
	if err != nil {
		return Setup{}, err
	}
	own, err := s.readOwn()
	if err != nil {
		return Setup{}, err
	}
	entry, _ := file.providers.Value(id).(*delta.JsonObject)
	return setupOf(id, entry, own), nil
}

func validName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 200 || strings.ContainsFunc(name, unicode.IsControl) {
		return "", refuse("Not a provider name: 1 to 200 characters, no control characters.")
	}
	return name, nil
}

func validAddress(address string) bool {
	u, err := url.Parse(address)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// Make adds a compatible endpoint, named name or its address's host. Its key is stored by saveKey before the entry that
// reads it exists.
func (s *SetupStore) Make(address, api, name string, saveKey func(variable string) error) (Setup, error) {
	address = strings.TrimSpace(address)
	if !validAddress(address) {
		return Setup{}, refuse("An address starts with http:// or https://.")
	}
	if !slices.Contains(CompatibleAPIs, api) {
		return Setup{}, refuse("Speaks one of %s.", strings.Join(CompatibleAPIs, ", "))
	}
	if strings.TrimSpace(name) == "" {
		u, _ := url.Parse(address)
		name = u.Host
	}
	name, err := validName(name)
	if err != nil {
		return Setup{}, err
	}
	setupMu.Lock()
	defer setupMu.Unlock()
	file, err := s.readModels()
	if err != nil {
		return Setup{}, err
	}
	if file.comments {
		return Setup{}, s.writeModels(file)
	}
	own, err := s.readOwn()
	if err != nil {
		return Setup{}, err
	}
	base := strings.Trim(notSlug.ReplaceAllString(strings.ToLower(name), "-"), "-.")
	if base == "" {
		base = "endpoint"
	}
	id := base
	for n := 2; ; n++ {
		if _, builtIn := isBuiltIn(id); !builtIn && !file.providers.Has(id) {
			break
		}
		id = fmt.Sprintf("%s-%d", base, n)
	}
	if err := saveKey(KeyVariable(id)); err != nil {
		return Setup{}, err
	}
	entry := delta.JsonObjectOf("name", name, "baseUrl", address, "api", api, "apiKey", "$"+KeyVariable(id), "models", []any{})
	if err := s.commit(file, own, id, entry); err != nil {
		return Setup{}, err
	}
	return s.read(id)
}

// commit stores entry as provider id's, made here. The record goes first: an entry without it would be the file's.
func (s *SetupStore) commit(file modelsFile, own ownRecord, id string, entry *delta.JsonObject) error {
	if file.comments {
		return s.writeModels(file)
	}
	if !slices.Contains(own.Made, id) {
		own.Made = append(own.Made, id)
		if err := s.writeOwn(own); err != nil {
			return err
		}
	}
	file.providers.Set(id, entry)
	return s.writeModels(file)
}

func (s *SetupStore) read(id string) (Setup, error) {
	file, err := s.readModels()
	if err != nil {
		return Setup{}, err
	}
	own, err := s.readOwn()
	if err != nil {
		return Setup{}, err
	}
	entry, _ := file.providers.Value(id).(*delta.JsonObject)
	return setupOf(id, entry, own), nil
}

// Change edits provider id's entry, checks what comes of it and stores it. revision is what the person saw; "" is any.
func (s *SetupStore) Change(id, revision string, edit func(entry *delta.JsonObject) error) (Setup, error) {
	if _, builtIn := isBuiltIn(id); id == "radius" && builtIn {
		return Setup{}, refuse("Radius's address comes with its sign-in: baseUrl and api can't be set.")
	}
	setupMu.Lock()
	defer setupMu.Unlock()
	file, err := s.readModels()
	if err != nil {
		return Setup{}, err
	}
	own, err := s.readOwn()
	if err != nil {
		return Setup{}, err
	}
	entry, has := file.providers.Value(id).(*delta.JsonObject)
	_, builtIn := isBuiltIn(id)
	switch {
	case has && !slices.Contains(own.Made, id):
		return Setup{}, errKept
	case !has && !builtIn:
		return Setup{}, refuse("There is no such provider here.")
	case revision != "" && revision != revisionOf(entry):
		return Setup{}, ErrSetupChanged
	}
	next := delta.NewJsonObject(4)
	if has {
		next = entry.Clone()
	}
	if err := edit(next); err != nil {
		return Setup{}, err
	}
	if err := checkEntry(next, !builtIn); err != nil {
		return Setup{}, err
	}
	if builtIn && next.Len() == 0 {
		if !has {
			return setupOf(id, nil, own), nil
		}
		file.providers.Delete(id)
		if err := s.writeModels(file); err != nil {
			return Setup{}, err
		}
		own.Made = slices.DeleteFunc(own.Made, func(made string) bool { return made == id })
		if err := s.writeOwn(own); err != nil {
			return Setup{}, err
		}
	} else if err := s.commit(file, own, id, next); err != nil {
		return Setup{}, err
	}
	return s.read(id)
}

// checkEntry holds an entry to the agent's own rules, so that a change here never leaves models.json unreadable to it.
// Upstream: apps/p4/plugins/providers/check-config.ts.
func checkEntry(entry *delta.JsonObject, compatible bool) error {
	for _, key := range []string{"baseUrl", "api"} {
		if v, has := entry.Get(key); has {
			if s, ok := v.(string); !ok || s == "" {
				return refuse("Not a provider entry: %s must be text.", key)
			}
		}
	}
	if v, has := entry.Get("authHeader"); has {
		if _, ok := v.(bool); !ok {
			return refuse("Not a provider entry: authHeader must be true or false.")
		}
	}
	for _, key := range []string{"compat", "modelOverrides"} {
		if v, has := entry.Get(key); has {
			if _, ok := v.(*delta.JsonObject); !ok {
				return refuse("Not a provider entry: %s must be an object.", key)
			}
		}
	}
	base, api := text(entry, "baseUrl"), text(entry, "api")
	if base != "" && !validAddress(base) {
		return refuse("An address starts with http:// or https://.")
	}
	if compatible && api != "" && !slices.Contains(CompatibleAPIs, api) {
		return refuse("Speaks one of %s.", strings.Join(CompatibleAPIs, ", "))
	}
	var models []any
	if v, has := entry.Get("models"); has {
		var ok bool
		if models, ok = v.([]any); !ok {
			return refuse("Not a provider entry: models must be a list.")
		}
	}
	seen := map[string]bool{}
	for i, each := range models {
		model, ok := each.(*delta.JsonObject)
		if !ok {
			return refuse("Not a provider entry: model %d must be an object.", i+1)
		}
		if err := checkModel(model, fmt.Sprintf("model %d", i+1), true); err != nil {
			return err
		}
		id := text(model, "id")
		if seen[id] {
			return refuse("Model %d is listed twice.", i+1)
		}
		seen[id] = true
		at, speaks := text(model, "baseUrl"), text(model, "api")
		if at != "" && !validAddress(at) {
			return refuse("An address starts with http:// or https://.")
		}
		if compatible && at == "" && base == "" {
			return refuse("Needs an address (baseUrl), on the provider or each model.")
		}
		if speaks == "" {
			speaks = api
		}
		if compatible && !slices.Contains(CompatibleAPIs, speaks) {
			return refuse("Speaks one of %s.", strings.Join(CompatibleAPIs, ", "))
		}
	}
	if overrides, ok := entry.Value("modelOverrides").(*delta.JsonObject); ok {
		for _, each := range overrides.All() {
			override, ok := each.(*delta.JsonObject)
			if !ok {
				return refuse("Not a provider entry: each of modelOverrides must be an object.")
			}
			if err := checkModel(override, "an override", false); err != nil {
				return err
			}
		}
	}
	if compatible && len(models) == 0 {
		if api == "" {
			return refuse("Speaks one of %s.", strings.Join(CompatibleAPIs, ", "))
		}
		if base == "" {
			return refuse("Needs an address (baseUrl), on the provider or each model.")
		}
	}
	if auth, _ := entry.Value("authHeader").(bool); auth && compatible && text(entry, "apiKey") == "" {
		return refuse("The Bearer header needs a key.")
	}
	return nil
}

func checkModel(model *delta.JsonObject, where string, whole bool) error {
	if model.Has("apiKey") || model.Has("oauth") {
		return refuse("A model or an override takes no key: set it on the provider.")
	}
	if id := text(model, "id"); whole && (id == "" || strings.ContainsFunc(id, unicode.IsSpace) || strings.ContainsFunc(id, unicode.IsControl)) {
		return refuse("Not a provider entry: the id of %s must be a name without spaces.", where)
	}
	for _, key := range []string{"name", "api", "baseUrl"} {
		if v, has := model.Get(key); has {
			if s, ok := v.(string); !ok || s == "" {
				return refuse("Not a provider entry: %s of %s must be text.", key, where)
			}
		}
	}
	for _, key := range []string{"contextWindow", "maxTokens"} {
		if v, has := model.Get(key); has {
			if n := number(v); n <= 0 || n != math.Trunc(n) || n > 1<<53 {
				return refuse("A context window and a max output are whole numbers above 0, a price a number of 0 or more.")
			}
		}
	}
	if v, has := model.Get("reasoning"); has {
		if _, ok := v.(bool); !ok {
			return refuse("Not a provider entry: reasoning of %s must be true or false.", where)
		}
	}
	if v, has := model.Get("input"); has {
		inputs, ok := v.([]any)
		for _, input := range inputs {
			ok = ok && (input == "text" || input == "image")
		}
		if !ok {
			return refuse("Not a provider entry: input of %s must be a list of text and image.", where)
		}
	}
	if v, has := model.Get("cost"); has {
		cost, ok := v.(*delta.JsonObject)
		if !ok {
			return refuse("Not a provider entry: cost of %s must be an object.", where)
		}
		for _, key := range []string{"input", "output", "cacheRead", "cacheWrite"} {
			if price, has := cost.Get(key); has && (number(price) < 0 || number(price) == 0 && fmt.Sprint(price) != "0") {
				return refuse("A context window and a max output are whole numbers above 0, a price a number of 0 or more.")
			}
		}
	}
	if v, has := model.Get("headers"); has {
		headers, ok := v.(*delta.JsonObject)
		if !ok {
			return refuse("Not a provider entry: headers of %s must be an object.", where)
		}
		for _, value := range headers.All() {
			if s, ok := value.(string); !ok || isReference(s) {
				return refuse("A model's headers take plain values: a variable or a command goes on the provider.")
			}
		}
	}
	return nil
}

// Rename gives provider id the name people see. An empty one is its own again.
func (s *SetupStore) Rename(id, name string) error {
	name = strings.TrimSpace(name)
	if name != "" {
		var err error
		if name, err = validName(name); err != nil {
			return err
		}
	}
	setupMu.Lock()
	defer setupMu.Unlock()
	own, err := s.readOwn()
	if err != nil {
		return err
	}
	if name == "" {
		delete(own.Names, id)
	} else {
		own.Names[id] = name
	}
	if name != "" && slices.Contains(own.Made, id) {
		// The agent's own lists call an endpoint made here the same.
		file, err := s.readModels()
		if err != nil {
			return err
		}
		if entry, ok := file.providers.Value(id).(*delta.JsonObject); ok && !file.comments {
			entry.Set("name", name)
			if err := s.writeModels(file); err != nil {
				return err
			}
		}
	}
	return s.writeOwn(own)
}

// Remove takes out what this app made of provider id: its entry and its name. A file's entry stays, and is refused.
func (s *SetupStore) Remove(id string) error {
	setupMu.Lock()
	defer setupMu.Unlock()
	file, err := s.readModels()
	if err != nil {
		return err
	}
	own, err := s.readOwn()
	if err != nil {
		return err
	}
	if file.providers.Has(id) {
		if !slices.Contains(own.Made, id) {
			return errKept
		}
		file.providers.Delete(id)
		if err := s.writeModels(file); err != nil {
			return err
		}
	}
	own.Made = slices.DeleteFunc(own.Made, func(made string) bool { return made == id })
	delete(own.Names, id)
	return s.writeOwn(own)
}

// References are the texts of the key and the headers that read a variable or run a command, for the owner who set
// them. A key held in the vault and a plain header are not among them.
func (s *SetupStore) References(id string) (key string, headers map[string]string, err error) {
	setupMu.Lock()
	defer setupMu.Unlock()
	headers = map[string]string{}
	file, err := s.readModels()
	if err != nil {
		return "", nil, err
	}
	own, err := s.readOwn()
	if err != nil {
		return "", nil, err
	}
	entry, ok := file.providers.Value(id).(*delta.JsonObject)
	if !ok {
		return "", headers, nil
	}
	if !slices.Contains(own.Made, id) {
		return "", nil, errKept
	}
	if at := text(entry, "apiKey"); isReference(at) && at != "$"+KeyVariable(id) {
		key = at
	}
	if stored, ok := entry.Value("headers").(*delta.JsonObject); ok {
		for name, v := range stored.All() {
			if value, _ := v.(string); isReference(value) {
				headers[name] = value
			}
		}
	}
	return key, headers, nil
}

// SetConnection changes the address, the API and the Bearer header: a null one is taken out, one left out stays.
func SetConnection(patch map[string]any) func(*delta.JsonObject) error {
	return func(entry *delta.JsonObject) error {
		for key, value := range patch {
			if key != "baseUrl" && key != "api" && key != "authHeader" {
				return refuse("Not a connection's field: %s.", key)
			}
			if value == nil {
				entry.Delete(key)
			} else {
				entry.Set(key, value)
			}
		}
		return nil
	}
}

var headerName = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")

// SetHeader sets header name, or takes it out (nil). A reference reads a variable or runs a command; anything else is
// sent as it is. Header names have no case.
func SetHeader(name string, value *string, reference bool) func(*delta.JsonObject) error {
	return func(entry *delta.JsonObject) error {
		if !headerName.MatchString(name) {
			return refuse("Not a header's name.")
		}
		if value != nil && strings.ContainsFunc(*value, unicode.IsControl) {
			return refuse("A header's value is one line.")
		}
		if value != nil && reference && !isReference(*value) {
			return refuse("A header value here reads a variable or runs a command: a plain one goes in Headers.")
		}
		old, _ := entry.Value("headers").(*delta.JsonObject)
		next, placed := delta.NewJsonObject(4), value == nil
		set := func() {
			if !placed {
				placed = true
				if reference {
					next.Set(name, *value)
				} else {
					next.Set(name, literalValue(*value))
				}
			}
		}
		if old != nil {
			for each, stored := range old.All() {
				if strings.EqualFold(each, name) {
					set()
				} else {
					next.Set(each, stored)
				}
			}
		}
		set()
		if next.Len() == 0 {
			entry.Delete("headers")
		} else {
			entry.Set("headers", next)
		}
		return nil
	}
}

// SetKeyReference makes the key a variable's value or a command's output.
func SetKeyReference(value string) func(*delta.JsonObject) error {
	return func(entry *delta.JsonObject) error {
		if !isReference(value) {
			return refuse("A key value reads a variable or runs a command: type a key with Sign in.")
		}
		entry.Set("apiKey", value)
		return nil
	}
}

// UseStoredKey makes the key the one the vault holds for provider id.
func UseStoredKey(id string) func(*delta.JsonObject) error {
	return func(entry *delta.JsonObject) error {
		entry.Set("apiKey", "$"+KeyVariable(id))
		return nil
	}
}

// SetModel puts a custom model in its place, or takes it out (nil).
func SetModel(model string, definition *delta.JsonObject) func(*delta.JsonObject) error {
	return func(entry *delta.JsonObject) error {
		if definition != nil && text(definition, "id") != model {
			return refuse("The model's id must be %s.", model)
		}
		models, _ := entry.Value("models").([]any)
		next, placed := make([]any, 0, len(models)+1), definition == nil
		for _, each := range models {
			if old, ok := each.(*delta.JsonObject); !ok || text(old, "id") != model {
				next = append(next, each)
			} else if !placed {
				next, placed = append(next, definition), true
			}
		}
		if !placed {
			next = append(next, definition)
		}
		if len(next) == 0 && !entry.Has("baseUrl") {
			entry.Delete("models")
		} else {
			entry.Set("models", next)
		}
		return nil
	}
}

// SetOverride changes what a provider's own model is listed as: a null field is the catalogue's again.
func SetOverride(model string, patch *delta.JsonObject) func(*delta.JsonObject) error {
	return func(entry *delta.JsonObject) error {
		all := delta.NewJsonObject(1)
		if old, ok := entry.Value("modelOverrides").(*delta.JsonObject); ok {
			all = old.Clone()
		}
		one := delta.NewJsonObject(1)
		if old, ok := all.Value(model).(*delta.JsonObject); ok {
			one = old.Clone()
		}
		for key, value := range patch.All() {
			if value == nil {
				one.Delete(key)
			} else {
				one.Set(key, value)
			}
		}
		if one.Len() == 0 {
			all.Delete(model)
		} else {
			all.Set(model, one)
		}
		if all.Len() == 0 {
			entry.Delete("modelOverrides")
		} else {
			entry.Set("modelOverrides", all)
		}
		return nil
	}
}

// ReplaceEntry makes config the whole entry but the name, the key and the headers, which have rows of their own.
func ReplaceEntry(config *delta.JsonObject) func(*delta.JsonObject) error {
	return func(entry *delta.JsonObject) error {
		if config.Has("apiKey") || config.Has("oauth") || config.Has("headers") {
			return refuse("Set the key with Sign in, and headers in their rows: not in the configuration.")
		}
		for _, key := range entry.Keys() {
			if key != "apiKey" && key != "headers" && key != "name" {
				entry.Delete(key)
			}
		}
		for key, value := range config.All() {
			if key != "name" {
				entry.Set(key, value)
			}
		}
		return nil
	}
}
