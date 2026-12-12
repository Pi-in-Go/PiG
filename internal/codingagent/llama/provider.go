package llama

import (
	"context"
	"encoding/json"
	"maps"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/internal/jsstring"
	"github.com/Pi-in-Go/PiG/internal/lazyregexp"
	"github.com/Pi-in-Go/PiG/internal/orderedjson"
	"github.com/Pi-in-Go/PiG/internal/sortx"
)

// Ports packages/coding-agent/src/extensions/llama/provider.ts.

// LlamaProviderID mirrors LLAMA_PROVIDER_ID.
const LlamaProviderID = "llama.cpp"

// DefaultLlamaServerURL mirrors DEFAULT_LLAMA_SERVER_URL.
const DefaultLlamaServerURL = "http://127.0.0.1:9931"

const openAICompletionsAPI = "openai-completions"

// llamaCppClassifyAPI is the classifier API the provider serves (pi-ai api/llama-cpp-classify).
const llamaCppClassifyAPI = "llama-cpp-classify"

// typesafeSystemOneAPI is the classifier API of llama.cpp decision models, which answer natively through /v1/systemone
// (pi-ai api/typesafe-system-one).
const typesafeSystemOneAPI = "typesafe-system-one"

// ThinkingLevelMap mirrors the thinkingLevelMap object toPiModel builds, in
// upstream key order; nil entries serialize as null. Off is omitted when nil
// so a template without a "none" level leaves off unmapped; Max is included
// (as null when nil) when hasMax is set.
type ThinkingLevelMap struct {
	Off     *string `json:"off,omitempty"`
	Minimal *string `json:"minimal"`
	Low     *string `json:"low"`
	Medium  *string `json:"medium"`
	High    *string `json:"high"`
	XHigh   *string `json:"xhigh"`
	Max     *string `json:"max,omitempty"`

	hasMax bool
}

// MarshalJSON preserves key order and emits `"max": null` for graded templates while omitting `"off"` when unmapped.
func (m ThinkingLevelMap) MarshalJSON() ([]byte, error) {
	if m.hasMax || m.Max != nil {
		//perf:ok cold llama model serialization
		return json.Marshal(struct {
			Off     *string `json:"off,omitempty"`
			Minimal *string `json:"minimal"`
			Low     *string `json:"low"`
			Medium  *string `json:"medium"`
			High    *string `json:"high"`
			XHigh   *string `json:"xhigh"`
			Max     *string `json:"max"`
		}{m.Off, m.Minimal, m.Low, m.Medium, m.High, m.XHigh, m.Max})
	}
	//perf:ok cold llama model serialization
	return json.Marshal(struct {
		Off     *string `json:"off,omitempty"`
		Minimal *string `json:"minimal"`
		Low     *string `json:"low"`
		Medium  *string `json:"medium"`
		High    *string `json:"high"`
		XHigh   *string `json:"xhigh"`
	}{m.Off, m.Minimal, m.Low, m.Medium, m.High, m.XHigh})
}

// UnmarshalJSON restores ThinkingLevelMap including whether `"max"` was explicitly present (even as null).
func (m *ThinkingLevelMap) UnmarshalJSON(data []byte) error {
	type plain ThinkingLevelMap
	var decoded plain
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	*m = ThinkingLevelMap(decoded)
	var raw map[string]json.RawMessage
	if json.Unmarshal(data, &raw) == nil {
		_, m.hasMax = raw["max"]
	}
	return nil
}

// ModelCost mirrors Model.cost.
type ModelCost struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cacheRead"`
	CacheWrite float64 `json:"cacheWrite"`
}

// ModelCompat mirrors the openai-completions compat object toPiModel builds.
type ModelCompat struct {
	SupportsStore            bool                                 `json:"supportsStore"`
	SupportsReasoningEffort  bool                                 `json:"supportsReasoningEffort"`
	SupportsUsageInStreaming bool                                 `json:"supportsUsageInStreaming"`
	SupportsStrictMode       bool                                 `json:"supportsStrictMode"`
	MaxTokensField           string                               `json:"maxTokensField"`
	ThinkingFormat           string                               `json:"thinkingFormat,omitempty"`
	ThinkingTokenBudgetField string                               `json:"thinkingTokenBudgetField,omitempty"`
	ChatTemplateKwargs       map[string]ai.ChatTemplateKwargValue `json:"chatTemplateKwargs,omitempty"` //portlint:allow emptydrop ChatTemplateKwargs is omitted when template has no thinking kwargs
}

// Model mirrors the pi-ai Model<"openai-completions"> the provider publishes
// and persists, in upstream field order.
type Model struct {
	ID               string            `json:"id"`
	Name             string            `json:"name"`
	API              string            `json:"api"`
	Provider         string            `json:"provider"`
	BaseURL          string            `json:"baseUrl"`
	Reasoning        bool              `json:"reasoning"`
	ThinkingLevelMap *ThinkingLevelMap `json:"thinkingLevelMap,omitempty"`
	Input            []string          `json:"input"`
	Cost             ModelCost         `json:"cost"`
	ContextWindow    int               `json:"contextWindow"`
	MaxTokens        int               `json:"maxTokens"`
	Rank             int               `json:"rank"`
	Label            string            `json:"label,omitempty"`
	Compat           ModelCompat       `json:"compat"`

	// restored is set for a model read back from the models store, whose stored compat object (restoredCompat) and presence of rank
	// (restoredRank) are kept as stored: Compat carries the members the provider reads, restoredCompat what the model is published with.
	restored       bool
	restoredCompat json.RawMessage
	restoredRank   bool
}

// MarshalJSON writes a restored model with the compat object it was stored with, as Pi publishes the stored object itself.
func (m Model) MarshalJSON() ([]byte, error) {
	type plain Model
	data, err := json.Marshal(plain(m))
	if err != nil || !m.restored {
		return data, err
	}
	object, err := orderedjson.Parse(data)
	if err != nil {
		return nil, err
	}
	if m.restoredCompat == nil {
		object.Delete("compat")
	} else {
		object.Set("compat", m.restoredCompat)
	}
	if !m.restoredRank {
		object.Delete("rank")
	}
	return object.MarshalJSON()
}

// AnyModel is a model the provider lists: Model (chat) or ClassifierModel.
type AnyModel interface{ anyModel() }

func (Model) anyModel()           {}
func (ClassifierModel) anyModel() {}

// ClassifierModel mirrors the pi-ai ClassifierModel<"llama-cpp-classify" | "typesafe-system-one"> the provider publishes and persists.
type ClassifierModel struct {
	Type          string    `json:"type"`
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	API           string    `json:"api"`
	Provider      string    `json:"provider"`
	BaseURL       string    `json:"baseUrl"`
	Input         []string  `json:"input"`
	Cost          ModelCost `json:"cost"`
	ContextWindow int       `json:"contextWindow"`
	Rank          int       `json:"rank"`
	Label         string    `json:"label,omitempty"`
	// Compat is how a System One decision model takes images (toPiClassifierModel); absent on a model that takes none.
	Compat *ai.SystemOneCompat `json:"compat,omitempty"`

	restored     bool
	restoredRank bool
}

// MarshalJSON omits rank on a restored classifier model that was stored without one, as Pi publishes the stored object itself.
func (m ClassifierModel) MarshalJSON() ([]byte, error) {
	if m.restored && !m.restoredRank {
		//perf:ok cold llama model persistence; delegates to plain struct without rank
		return json.Marshal(struct {
			Type          string              `json:"type"`
			ID            string              `json:"id"`
			Name          string              `json:"name"`
			API           string              `json:"api"`
			Provider      string              `json:"provider"`
			BaseURL       string              `json:"baseUrl"`
			Input         []string            `json:"input"`
			Cost          ModelCost           `json:"cost"`
			ContextWindow int                 `json:"contextWindow"`
			Label         string              `json:"label,omitempty"`
			Compat        *ai.SystemOneCompat `json:"compat,omitempty"`
		}{
			Type:          m.Type,
			ID:            m.ID,
			Name:          m.Name,
			API:           m.API,
			Provider:      m.Provider,
			BaseURL:       m.BaseURL,
			Input:         m.Input,
			Cost:          m.Cost,
			ContextWindow: m.ContextWindow,
			Label:         m.Label,
			Compat:        m.Compat,
		})
	}
	type plain ClassifierModel
	//perf:ok cold llama model persistence; delegates to plain struct
	return json.Marshal(plain(m))
}

// AuthContext mirrors pi-ai AuthContext. Env reports ok=false for an unset or
// blank variable, like defaultProviderAuthContext.
type AuthContext struct {
	Env func(name string) (string, bool)
}

// AuthPrompt mirrors the text and secret members of pi-ai AuthPrompt, the
// only kinds this provider asks for.
type AuthPrompt struct {
	Type        string
	Message     string
	Placeholder string
}

// AuthInteraction mirrors ProviderAuthInteraction; Ctx carries its signal.
type AuthInteraction struct {
	Ctx    context.Context
	Prompt func(AuthPrompt) (string, error)
}

// ModelAuth mirrors pi-ai ModelAuth.
type ModelAuth struct {
	APIKey  string
	BaseURL string
}

// AuthResult mirrors pi-ai AuthResult.
type AuthResult struct {
	Auth   ModelAuth
	Env    map[string]string
	Source string
}

// AuthCheck mirrors pi-ai AuthCheck.
type AuthCheck struct {
	Source string
	Type   string
}

// APIKeyAuth mirrors pi-ai ApiKeyAuth.
type APIKeyAuth struct {
	Name    string
	Login   func(interaction AuthInteraction) (ai.Credential, error)
	Check   func(ctx context.Context, auth AuthContext, credential *ai.Credential) (*AuthCheck, error)
	Resolve func(ctx context.Context, auth AuthContext, credential *ai.Credential) (*AuthResult, error)
}

// ModelsPublication mirrors pi-ai ModelsPublication; a nil Persist leaves
// storage unchanged.
type ModelsPublication struct {
	Persist *ai.ModelsStoreEntry
	Update  func()
}

// RefreshModelsContext mirrors pi-ai RefreshModelsContext.
type RefreshModelsContext struct {
	Ctx          context.Context
	Credential   *ai.Credential
	Stored       *ai.ModelsStoreEntry
	Publish      func(ModelsPublication) (bool, error)
	AllowNetwork bool
}

// Provider mirrors the pi-ai Provider object createLlamaProvider returns.
// Streaming uses the host's openai-completions implementation for API.
type Provider struct {
	ID           string
	Name         string
	BaseURL      string
	API          string
	APIKey       APIKeyAuth
	GetModels    func() []Model
	GetAllModels func() []AnyModel
	// Classify is the provider object's classifier operation. upstream: provider.ts:262 (classify)
	Classify      func(ctx context.Context, model ClassifierModel, request ai.ClassifierContext, options ai.ClassifierOptions) ai.ClassifierResult
	RefreshModels func(refresh RefreshModelsContext) error
}

// LlamaProviderController mirrors LlamaProviderController.
type LlamaProviderController struct {
	Provider *Provider

	mu          sync.Mutex
	models      []Model
	classifiers []ClassifierModel
}

func credentialServerURL(credential *ai.Credential) (string, error) {
	if credential == nil {
		return "", nil
	}
	value := credential.Env["LLAMA_BASE_URL"]
	if jsstring.Trim(value) == "" {
		return "", nil
	}
	return NormalizeLlamaServerURL(value)
}

// configuredServerURL returns the server URL from the stored credential, else from LLAMA_BASE_URL.
func configuredServerURL(credential *ai.Credential, envServerURL string) (string, error) {
	configured, err := credentialServerURL(credential)
	if err != nil {
		return "", err
	}
	if configured == "" {
		configured = jsstring.Trim(envServerURL)
	}
	if configured == "" {
		return "", nil
	}
	return NormalizeLlamaServerURL(configured)
}

func resolveServerURL(auth AuthContext, credential *ai.Credential) (string, error) {
	envServerURL, _ := auth.Env("LLAMA_BASE_URL")
	return configuredServerURL(credential, envServerURL)
}

func modelIsSelectable(model LlamaModelInfo, routerAutoload bool) bool {
	switch model.Status.Value {
	case LlamaModelStatusLoaded:
		return true
	case LlamaModelStatusSleeping:
		// llama.cpp reports idle-slept models as "sleeping"; requests wake them automatically.
		return true
	}
	return routerAutoload && model.Status.Value == LlamaModelStatusUnloaded && !model.Status.Failed
}

func routerAutoloadEnabled(ctx context.Context, client *LlamaClient, catalog []LlamaModelInfo) bool {
	if !slices.ContainsFunc(catalog, func(model LlamaModelInfo) bool {
		return model.Status.Value == LlamaModelStatusUnloaded
	}) {
		return false
	}
	props, err := client.Props(ctx, "")
	return err == nil && props.ModelsAutoload
}

var decimalNumber = lazyregexp.New(`^[+-]?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?$`)

// serverArgNumber mirrors Number(text) for the strings a llama-server argument list holds. A base-prefixed literal above Number.MAX_SAFE_INTEGER or the platform's int range reports no value: its only caller keeps positive safe integers (provider.ts configuredContextWindow, Number.isSafeInteger), and bounding the uint64 before conversion keeps the later int conversion in range.
func serverArgNumber(text string) (float64, bool) {
	text = jsstring.Trim(text)
	if text == "" {
		return 0, true
	}
	if len(text) > 2 && text[0] == '0' {
		base := map[byte]int{'x': 16, 'X': 16, 'o': 8, 'O': 8, 'b': 2, 'B': 2}[text[1]]
		if base != 0 {
			value, err := strconv.ParseUint(text[2:], base, 64)
			if err != nil || value > 1<<53-1 || value > math.MaxInt {
				return 0, false
			}
			return float64(value), true
		}
	}
	if !decimalNumber.MatchString(text) {
		return 0, false
	}
	value, err := strconv.ParseFloat(text, 64)
	return value, err == nil
}

// configuredContextWindow reads --ctx-size, -c or -ctx from the server arguments of a model llama.cpp has not loaded (provider.ts configuredContextWindow).
func configuredContextWindow(model LlamaModelInfo) int {
	args := model.Status.Args
	for index := 0; index < len(args)-1; index++ {
		if flag := args[index]; flag != "--ctx-size" && flag != "-c" && flag != "-ctx" {
			continue
		}
		if value, ok := serverArgNumber(args[index+1]); ok {
			if window, ok := positiveSafeInt(value, math.MaxInt); ok {
				return window
			}
		}
	}
	return 0
}

// positiveSafeInt is value as an int when it is a positive integer no larger than Number.MAX_SAFE_INTEGER (provider.ts Number.isSafeInteger) and no larger than the platform's int range (math.MaxInt, which static analysis reads as the bound) and than limit, so the conversion cannot wrap.
func positiveSafeInt(value float64, limit int) (int, bool) {
	if value != math.Trunc(value) || value <= 0 || value > 1<<53-1 || value > math.MaxInt || value > float64(limit) {
		return 0, false
	}
	return int(value), true
}

// contextWindowOf is the context window of a model: the loaded size, the configured size, the cached size, the training size, then 128000 (provider.ts contextWindowOf).
func contextWindowOf(model LlamaModelInfo, cachedContextWindow int) int {
	if model.Meta != nil && model.Meta.NCtx != nil && *model.Meta.NCtx > 0 {
		return int(*model.Meta.NCtx) //portlint:allow numbers llama model n_ctx integer context window
	}
	if configured := configuredContextWindow(model); configured > 0 {
		return configured
	}
	if cachedContextWindow > 0 {
		return cachedContextWindow
	}
	// Unloaded models have no `meta`; the router reports their trained context as `context_length`.
	var trainingContextWindow *float64
	if model.Meta != nil && model.Meta.NCtxTrain != nil {
		trainingContextWindow = model.Meta.NCtxTrain
	} else {
		trainingContextWindow = model.ContextLength
	}
	if trainingContextWindow != nil && *trainingContextWindow > 0 {
		return int(*trainingContextWindow) //portlint:allow numbers llama model training context window integer
	}
	return 128000
}

// isDecisionModel reports whether llama.cpp reports a native decision model. Since llama.cpp 0.6.0, GET /models lists
// `decisions` in architecture.output_modalities for these models, including unloaded and sleeping ones. Older servers
// report ["text"] or omit architecture, so their models are treated as chat models (provider.ts isDecisionModel).
func isDecisionModel(model LlamaModelInfo) bool {
	return model.Architecture.includesOutput("decisions")
}

// isChatModel reports whether the model is listed for chat: decision-only models cannot generate text (provider.ts isChatModel).
func isChatModel(model LlamaModelInfo) bool {
	return !isDecisionModel(model) || model.Architecture.includesOutput("text")
}

// toPiClassifierModel is a llama.cpp model used as a classifier. Decision models answer natively through llama.cpp's
// System One endpoint (/v1/systemone). Chat models fall back to llama-cpp-classify, which reads answers from next-token
// label probabilities and take no images. llama.cpp reads System One images from the images list of data URLs, not from
// TypeSafe's assets (provider.ts toPiClassifierModel).
func toPiClassifierModel(entry LlamaCatalogEntry, serverURL string, cachedContextWindow int) ClassifierModel {
	model := entry.Model
	api, baseURL := llamaCppClassifyAPI, serverURL
	if isDecisionModel(model) {
		inferenceURL, _ := LlamaInferenceURL(serverURL)
		api, baseURL = typesafeSystemOneAPI, inferenceURL
	}
	result := ClassifierModel{
		Type:          "classifier",
		ID:            model.ID,
		Name:          model.ID,
		API:           api,
		Provider:      LlamaProviderID,
		BaseURL:       baseURL,
		Input:         []string{"text"},
		ContextWindow: contextWindowOf(model, cachedContextWindow),
		Rank:          LlamaModelRank(entry.Kind),
		Label:         LlamaModelLabel(entry.Kind),
	}
	// Ports provider.ts toPiClassifierModel at Pi 5799e217e (#12282): a decision model that reports image input takes images as data URLs.
	if isDecisionModel(model) && model.Architecture.includesInput("image") {
		sendImageOptInHeader := false
		result.Input = []string{"text", "image"}
		result.Compat = &ai.SystemOneCompat{ImageInput: ai.SystemOneImageInputImages, SendImageOptInHeader: &sendImageOptInHeader}
	}
	return result
}

// llamaThinking holds the fields of a chat model that say whether it thinks and how Pi asks for it.
type llamaThinking struct {
	reasoning                bool
	thinkingLevelMap         *ThinkingLevelMap
	supportsReasoningEffort  bool
	thinkingFormat           string
	thinkingTokenBudgetField string
	chatTemplateKwargs       map[string]ai.ChatTemplateKwargValue
}

// effortLevels are Pi's thinking levels above `off`, spelled as llama.cpp's `reasoning_effort` values.
var effortLevels = []string{"minimal", "low", "medium", "high", "xhigh", "max"}

// effortKwargs returns template kwargs for a template with effort levels, as llama-ui sends them.
// `enable_thinking` is explicit, so a level turns thinking on even where the server or preset sets
// `reasoning = off`; llama.cpp's top-level `reasoning_effort` only ever turns it off. The effort is
// the level mapped through `thinkingLevelMap`, and absent for off unless the map gives one.
func effortKwargs() map[string]ai.ChatTemplateKwargValue {
	return map[string]ai.ChatTemplateKwargValue{
		"enable_thinking":  map[string]any{"$var": "thinking.enabled"},
		"reasoning_effort": map[string]any{"$var": "thinking.effort"},
	}
}

// thinkingFromProps derives how a model thinks from its `/props`. A template that renders distinct
// effort levels gets exactly those levels through `chat_template_kwargs`. For off it gets
// `reasoning_effort: "none"` only when it renders "none" as a level of its own, which is what
// llama.cpp does for a top-level "none". A template that only reads `enable_thinking` gets on and
// off (and budgeted levels per D90). Older servers report no effort levels, so their thinking
// models also take this path.
func thinkingFromProps(props LlamaServerProps) llamaThinking {
	var levels []string
	if props.ChatTemplateCaps != nil {
		levels = props.ChatTemplateCaps.ReasoningEffortLevels
	}
	hasEffort := slices.ContainsFunc(effortLevels, func(level string) bool {
		return slices.Contains(levels, level)
	})
	if hasEffort {
		levelPtr := func(name string) *string {
			if slices.Contains(levels, name) {
				return new(name)
			}
			return nil
		}
		// `off: null` would hide off, so a template without a "none" level leaves off unmapped.
		m := &ThinkingLevelMap{
			Off:     levelPtr("none"),
			Minimal: levelPtr("minimal"),
			Low:     levelPtr("low"),
			Medium:  levelPtr("medium"),
			High:    levelPtr("high"),
			XHigh:   levelPtr("xhigh"),
			Max:     levelPtr("max"),
			hasMax:  true,
		}
		return llamaThinking{
			reasoning:               true,
			thinkingLevelMap:        m,
			supportsReasoningEffort: false,
			thinkingFormat:          "chat-template",
			chatTemplateKwargs:      effortKwargs(),
		}
	}
	if strings.Contains(props.ChatTemplate, "enable_thinking") {
		// pig divergence (D90): Pi maps only off and medium and sends no budget. Every budgeted level is offered and sends its thinking_budget_tokens; xhigh would send high's budget, so it stays unsupported.
		off, minimal, low, medium, high := "off", "minimal", "low", "medium", "high"
		return llamaThinking{
			reasoning:                true,
			thinkingLevelMap:         &ThinkingLevelMap{Off: &off, Minimal: &minimal, Low: &low, Medium: &medium, High: &high},
			supportsReasoningEffort:  false,
			thinkingFormat:           "qwen-chat-template",
			thinkingTokenBudgetField: "thinking_budget_tokens",
		}
	}
	return llamaThinking{}
}

// storedThinking extracts the thinking fields of a stored catalog entry.
func storedThinking(model Model) llamaThinking {
	var levelMap *ThinkingLevelMap
	if model.ThinkingLevelMap != nil {
		copied := *model.ThinkingLevelMap
		levelMap = &copied
	}
	return llamaThinking{
		reasoning:                model.Reasoning,
		thinkingLevelMap:         levelMap,
		supportsReasoningEffort:  model.Compat.SupportsReasoningEffort,
		thinkingFormat:           model.Compat.ThinkingFormat,
		thinkingTokenBudgetField: model.Compat.ThinkingTokenBudgetField,
		chatTemplateKwargs:       maps.Clone(model.Compat.ChatTemplateKwargs),
	}
}

func toPiModel(entry LlamaCatalogEntry, serverURL string, thinking llamaThinking, cachedContextWindow int) Model {
	model := entry.Model
	contextWindow := contextWindowOf(model, cachedContextWindow)
	inferenceURL, _ := LlamaInferenceURL(serverURL)
	input := []string{"text"}
	if model.Architecture.includesInput("image") {
		input = []string{"text", "image"}
	}
	return Model{
		ID:               model.ID,
		Name:             model.ID,
		API:              openAICompletionsAPI,
		Provider:         LlamaProviderID,
		BaseURL:          inferenceURL,
		Reasoning:        thinking.reasoning,
		ThinkingLevelMap: thinking.thinkingLevelMap,
		Input:            input,
		ContextWindow:    contextWindow,
		MaxTokens:        contextWindow,
		Rank:             LlamaModelRank(entry.Kind),
		Label:            LlamaModelLabel(entry.Kind),
		Compat: ModelCompat{
			SupportsStore:            false,
			SupportsReasoningEffort:  thinking.supportsReasoningEffort,
			SupportsUsageInStreaming: true,
			SupportsStrictMode:       false,
			MaxTokensField:           "max_tokens",
			ThinkingFormat:           thinking.thinkingFormat,
			ThinkingTokenBudgetField: thinking.thinkingTokenBudgetField,
			ChatTemplateKwargs:       maps.Clone(thinking.chatTemplateKwargs),
		},
	}
}

// SetCatalog mirrors LlamaProviderController.setCatalog.
func (c *LlamaProviderController) SetCatalog(catalog []LlamaModelInfo, serverURL string, routerAutoload bool) {
	selectable := selectableEntries(catalog, routerAutoload)
	var models []Model
	classifiers := make([]ClassifierModel, 0, len(selectable))
	for _, entry := range selectable {
		if isChatModel(entry.Model) {
			models = append(models, toPiModel(entry, serverURL, llamaThinking{}, 0))
		}
		classifiers = append(classifiers, toPiClassifierModel(entry, serverURL, 0))
	}
	c.setModels(models, classifiers)
}

func (c *LlamaProviderController) setModels(models []Model, classifiers []ClassifierModel) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.models = models
	c.classifiers = classifiers
}

func (c *LlamaProviderController) getModels() []Model {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.models)
}

// getAllModels lists the chat models, then the classifier models (provider.ts getAllModels).
func (c *LlamaProviderController) getAllModels() []AnyModel {
	c.mu.Lock()
	defer c.mu.Unlock()
	all := make([]AnyModel, 0, len(c.models)+len(c.classifiers))
	for _, model := range c.models {
		all = append(all, model)
	}
	for _, model := range c.classifiers {
		all = append(all, model)
	}
	return all
}

// CreateLlamaProvider mirrors createLlamaProvider.
func CreateLlamaProvider() *LlamaProviderController {
	controller := &LlamaProviderController{}
	defaultBaseURL, _ := LlamaInferenceURL(DefaultLlamaServerURL)
	controller.Provider = &Provider{
		ID:      LlamaProviderID,
		Name:    "llama.cpp",
		BaseURL: defaultBaseURL,
		API:     openAICompletionsAPI,
		APIKey: APIKeyAuth{
			Name:    "llama.cpp server",
			Login:   login,
			Check:   check,
			Resolve: resolve,
		},
		GetModels:     controller.getModels,
		GetAllModels:  controller.getAllModels,
		RefreshModels: controller.refreshModels,
		Classify:      classify,
	}
	return controller
}

// classify sends decision models to llama-server's System One endpoint and reads the answers of chat models from
// next-token label probabilities through the shared llama-cpp-classify implementation (provider.ts classify).
func classify(ctx context.Context, model ClassifierModel, request ai.ClassifierContext, options ai.ClassifierOptions) ai.ClassifierResult {
	classifier := fallbackClassifier
	if model.API == typesafeSystemOneAPI {
		classifier = decisionClassifier
	}
	target := model.aiModel()
	result, err := classifier.Classify(ctx, &target, request, options)
	if err != nil {
		result.StopReason = ai.ClassifierStopReasonError
		result.ErrorMessage = err.Error()
	}
	return result
}

// decisionClassifier answers decision models natively and fallbackClassifier reads chat models' next-token label probabilities.
// upstream: provider.ts decisionClassifier = createTypesafeSystemOneApi(), fallbackClassifier = createLlamaCppClassifyApi()
var (
	decisionClassifier = ai.TypesafeSystemOneAPI()
	fallbackClassifier = ai.LlamaCppClassifyAPI()
)

func (m ClassifierModel) aiModel() ai.ClassifierModel {
	return ai.ClassifierModel{
		ID:            m.ID,
		Name:          m.Name,
		API:           ai.ClassifierAPI(m.API),
		Provider:      m.Provider,
		BaseURL:       m.BaseURL,
		Input:         m.Input,
		Cost:          ai.ModelCost{Input: m.Cost.Input, Output: m.Cost.Output, CacheRead: m.Cost.CacheRead, CacheWrite: m.Cost.CacheWrite},
		ContextWindow: m.ContextWindow,
		Compat:        m.Compat,
		Rank:          float64(m.Rank),
		Label:         m.Label,
	}
}

func login(interaction AuthInteraction) (ai.Credential, error) {
	envURL, envSet := os.LookupEnv("LLAMA_BASE_URL")
	placeholder := DefaultLlamaServerURL
	if envSet {
		placeholder = envURL
	}
	enteredURL, err := interaction.Prompt(AuthPrompt{Type: "text", Message: "llama.cpp server URL", Placeholder: placeholder})
	if err != nil {
		return ai.Credential{}, err
	}
	candidate := jsstring.Trim(enteredURL)
	if candidate == "" {
		candidate = envURL
	}
	if candidate == "" {
		candidate = DefaultLlamaServerURL
	}
	serverURL, err := NormalizeLlamaServerURL(candidate)
	if err != nil {
		return ai.Credential{}, err
	}
	enteredKey, err := interaction.Prompt(AuthPrompt{Type: "secret", Message: "API key (optional)"})
	if err != nil {
		return ai.Credential{}, err
	}
	apiKey := jsstring.Trim(enteredKey)
	client, err := NewLlamaClient(serverURL, apiKey)
	if err != nil {
		return ai.Credential{}, err
	}
	if _, err := client.List(interaction.Ctx, false); err != nil {
		return ai.Credential{}, err
	}
	return ai.Credential{Type: ai.CredentialAPIKey, Key: apiKey, Env: map[string]string{"LLAMA_BASE_URL": serverURL}}, nil
}

func authSource(credential *ai.Credential) string {
	if credential != nil {
		return "stored credential"
	}
	return "LLAMA_BASE_URL"
}

func check(_ context.Context, auth AuthContext, credential *ai.Credential) (*AuthCheck, error) {
	serverURL, err := resolveServerURL(auth, credential)
	if err != nil || serverURL == "" {
		return nil, err
	}
	return &AuthCheck{Type: "api_key", Source: authSource(credential)}, nil
}

func resolve(_ context.Context, auth AuthContext, credential *ai.Credential) (*AuthResult, error) {
	serverURL, err := resolveServerURL(auth, credential)
	if err != nil || serverURL == "" {
		return nil, err
	}
	apiKey := "local"
	if credential != nil && credential.Key != "" {
		apiKey = credential.Key
	} else if value, ok := auth.Env("LLAMA_API_KEY"); ok {
		apiKey = value
	}
	env := map[string]string{}
	if credential != nil {
		maps.Copy(env, credential.Env)
	}
	env["LLAMA_BASE_URL"] = serverURL
	inferenceURL, _ := LlamaInferenceURL(serverURL)
	return &AuthResult{Auth: ModelAuth{APIKey: apiKey, BaseURL: inferenceURL}, Env: env, Source: authSource(credential)}, nil
}

// restoredModels mirrors the stored-model filters: chat models with the openai-completions API and classifier models with the llama-cpp-classify or typesafe-system-one API. Entries that do not decode as a model are skipped.
func restoredModels(stored *ai.ModelsStoreEntry) ([]Model, []ClassifierModel) {
	var models []Model
	var classifiers []ClassifierModel
	for _, stored := range stored.Models {
		raw, err := ai.EncodeStoredModel(stored)
		if err != nil {
			continue
		}
		var kind struct {
			Type, Provider string
			Compat         json.RawMessage `json:"compat"`
			Rank           json.RawMessage `json:"rank"`
		}
		if json.Unmarshal(raw, &kind) != nil || kind.Provider != LlamaProviderID {
			continue
		}
		switch kind.Type {
		case "", "chat":
			var model Model
			if json.Unmarshal(raw, &model) == nil && model.API == openAICompletionsAPI {
				model.restored, model.restoredCompat, model.restoredRank = true, kind.Compat, len(kind.Rank) > 0
				models = append(models, model)
			}
		case "classifier":
			var model ClassifierModel
			if json.Unmarshal(raw, &model) == nil && (model.API == llamaCppClassifyAPI || model.API == typesafeSystemOneAPI) {
				model.restored, model.restoredRank = true, len(kind.Rank) > 0
				classifiers = append(classifiers, model)
			}
		}
	}
	return models, classifiers
}

func (c *LlamaProviderController) refreshModels(refresh RefreshModelsContext) error {
	cachedContextWindows := map[string]int{}
	cachedThinking := map[string]llamaThinking{}
	if refresh.Stored != nil {
		restored, restoredClassifiers := restoredModels(refresh.Stored)
		for _, model := range restored {
			cachedContextWindows[model.ID] = model.ContextWindow
			cachedThinking[model.ID] = storedThinking(model)
		}
		for _, model := range restoredClassifiers {
			cachedContextWindows[model.ID] = model.ContextWindow
		}
		published, err := refresh.Publish(ModelsPublication{Update: func() { c.setModels(restored, restoredClassifiers) }})
		if err != nil || !published {
			return err
		}
	}
	ctx := refresh.Ctx
	if !refresh.AllowNetwork || ctx.Err() != nil {
		return nil
	}
	var credential *ai.Credential
	if refresh.Credential != nil && refresh.Credential.Type == ai.CredentialAPIKey {
		credential = refresh.Credential
	}
	// Refreshes get no AuthContext; Pi's default one, which resolve() reads, is process.env.
	serverURL, err := configuredServerURL(credential, os.Getenv("LLAMA_BASE_URL")) //perf:ok cold network refresh path
	if err != nil || serverURL == "" {
		return err
	}
	apiKey := os.Getenv("LLAMA_API_KEY") //perf:ok cold network refresh path
	if credential != nil && credential.Key != "" {
		apiKey = credential.Key
	}
	client, err := NewLlamaClient(serverURL, apiKey)
	if err != nil {
		return err
	}
	catalog, err := client.List(ctx, false)
	if err != nil || ctx.Err() != nil {
		return err
	}
	routerAutoload := routerAutoloadEnabled(ctx, client, catalog)
	if ctx.Err() != nil {
		return nil
	}
	selectable := selectableEntries(catalog, routerAutoload)
	chat := slices.DeleteFunc(slices.Clone(selectable), func(entry LlamaCatalogEntry) bool { return !isChatModel(entry.Model) })
	refreshed, err := classifyModels(ctx, client, chat, serverURL, cachedContextWindows, cachedThinking)
	if err != nil || ctx.Err() != nil {
		return err
	}
	refreshedClassifiers := make([]ClassifierModel, len(selectable))
	for index, entry := range selectable {
		refreshedClassifiers[index] = toPiClassifierModel(entry, serverURL, cachedContextWindows[entry.Model.ID])
	}
	encoded := make([]ai.AnyModel, 0, len(refreshed)+len(refreshedClassifiers))
	persist := func(model any) error {
		raw, err := json.Marshal(model)
		if err != nil {
			return err
		}
		stored, known, err := ai.DecodeStoredModel(raw)
		if err != nil {
			return err
		}
		if known {
			encoded = append(encoded, stored)
		}
		return nil
	}
	for _, model := range refreshed {
		if err := persist(model); err != nil {
			return err
		}
	}
	for _, model := range refreshedClassifiers {
		if err := persist(model); err != nil {
			return err
		}
	}
	checkedAt := float64(time.Now().UnixMilli())
	_, err = refresh.Publish(ModelsPublication{
		Persist: &ai.ModelsStoreEntry{Models: encoded, CheckedAt: &checkedAt},
		Update:  func() { c.setModels(refreshed, refreshedClassifiers) },
	})
	return err
}

// selectableEntries returns selectable entries in list order. Kinds come from the whole catalog: an unselectable preset still claims its repos.
func selectableEntries(catalog []LlamaModelInfo, routerAutoload bool) []LlamaCatalogEntry {
	var selectable []LlamaCatalogEntry
	for _, entry := range ClassifyLlamaModels(catalog) {
		if modelIsSelectable(entry.Model, routerAutoload) {
			selectable = append(selectable, entry)
		}
	}
	sortx.Stable(selectable, CompareLlamaEntries)
	return selectable
}

// classifyModels mirrors the Promise.all over selectable models: one joined
// request per loaded model, results in catalog order, first rejection wins.
func classifyModels(ctx context.Context, client *LlamaClient, selectable []LlamaCatalogEntry, serverURL string, cachedContextWindows map[string]int, cachedThinking map[string]llamaThinking) ([]Model, error) {
	results := make([]Model, len(selectable))
	groupCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var group sync.WaitGroup
	var once sync.Once
	var firstErr error
	for index, entry := range selectable {
		// Loaded and sleeping models report their chat template without loading anything: a sleeping
		// model answers `/props` from the props it cached when it fell asleep, and stays asleep. Unloaded
		// models would have to load, so they keep the thinking support found while they last ran (#10702).
		// Decision models need no template, and llama.cpp reports them in the catalog regardless of status.
		if entry.Model.Status.Value != LlamaModelStatusLoaded && entry.Model.Status.Value != LlamaModelStatusSleeping {
			results[index] = toPiModel(entry, serverURL, cachedThinking[entry.Model.ID], cachedContextWindows[entry.Model.ID])
			continue
		}
		group.Go(func() {
			props, err := client.Props(groupCtx, entry.Model.ID)
			if err != nil {
				once.Do(func() { firstErr = err; cancel(err) })
				return
			}
			results[index] = toPiModel(entry, serverURL, thinkingFromProps(props), cachedContextWindows[entry.Model.ID])
		})
	}
	group.Wait()
	return results, firstErr
}
