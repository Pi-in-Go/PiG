package configschema

// Mirrors packages/coding-agent/src/core/model-config.ts.

func samplingParams() *Schema { return Record(Unknown()) }

func samplingParamsByThinkingLevel() *Schema {
	var props []Prop
	for _, level := range modelThinkingLevels {
		props = append(props, Optional(level, samplingParams()))
	}
	return Object(props, D("samplingParams per thinking level, merged over samplingParams."))
}

func samplingParamsField() *Schema {
	return Record(Unknown(), D("Fields merged into every request body. Applies only to OpenAI-compatible APIs."))
}

func headersSchema() *Schema {
	return Record(String(), D("Request headers. Values resolve like apiKey."))
}

// Model fields shared by models entries and modelOverrides entries (ModelFieldDescriptions); defaults apply only to models entries.
const (
	modelNameDescription          = "Display name, also matched by --model patterns."
	modelReasoningDescription     = "Whether the model supports thinking."
	modelContextWindowDescription = "Context window in tokens."
	modelMaxTokensDescription     = "Maximum output tokens."
	modelOutputDescription        = `Output modalities. Must include "image"; "text" means the model can also return text.`
)

func nonEmptyString(opts ...Opt) *Schema {
	return nodeWithOpts(opts, Opt{"type", "string"}, Opt{"minLength", 1})
}

func modelOutputSchema(defaultValue []any) *Schema {
	opts := []Opt{
		{"contains", Literal("image")},
		D(modelOutputDescription),
	}
	if defaultValue != nil {
		opts = append(opts, Default(defaultValue))
	}
	return Array(Union([]*Schema{StringLiteral("text"), StringLiteral("image")}), opts...)
}

func modelIdentityProps() []Prop {
	return []Prop{
		P("id", nonEmptyString(D("Model ID sent to the API."))),
		Optional("name", nonEmptyString(D(modelNameDescription))),
	}
}

func modelDefinitionCommonProps(parts modelSchemaParts) []Prop {
	return []Prop{
		Optional("baseUrl", nonEmptyString(D("Overrides the provider baseUrl."))),
		Optional("input", Array(ModelInputModalitySchema(), Default([]any{"text"}))),
		Optional("inputLimits", parts.inputLimits),
		Optional("cost", parts.cost),
		Optional("headers", parts.headers),
	}
}

func nonChatAPISchema() *Schema {
	return nonEmptyString(D("API for this model. Required unless the entry replaces the provider's model of the same type and ID, whose api it then keeps; the provider api applies to chat models only."))
}

// modelSchemaParts holds the model-config.ts module constants that several schemas reference. Pi builds each once and the
// schemas share it; ModelsConfigSchema does the same, so the tree holds one ProviderCompatSchema (about 750 objects) instead of
// three. Validation and Render only read the tree.
type modelSchemaParts struct {
	compat, systemOneCompat, thinkingLevelMap, inputLimits, cost, partialCost, promptCache, samplingParams, samplingParamsByThinkingLevel, headers *Schema
}

func newModelSchemaParts() modelSchemaParts {
	return modelSchemaParts{
		compat:                        ProviderCompatSchema(),
		systemOneCompat:               SystemOneCompatSchema(),
		thinkingLevelMap:              ThinkingLevelMapSchema(),
		inputLimits:                   ModelInputLimitsSchema(),
		cost:                          ModelCostSchema(),
		partialCost:                   PartialModelCostSchema(),
		promptCache:                   ModelPromptCacheSchema(),
		samplingParams:                samplingParamsField(),
		samplingParamsByThinkingLevel: samplingParamsByThinkingLevel(),
		headers:                       headersSchema(),
	}
}

func chatModelDefinitionSchema(parts modelSchemaParts) *Schema {
	props := []Prop{Optional("type", Literal("chat", Default("chat"), D("A chat model.")))}
	props = append(props, modelIdentityProps()...)
	props = append(props, Optional("api", nonEmptyString(D("Overrides the provider api."))))
	props = append(props, modelDefinitionCommonProps(parts)...)
	props = append(props,
		Optional("reasoning", Boolean(Default(false), D(modelReasoningDescription))),
		Optional("thinkingLevelMap", parts.thinkingLevelMap),
		Optional("promptCache", parts.promptCache),
		Optional("contextWindow", Number(Opt{"exclusiveMinimum", 0}, Default(128000), D(modelContextWindowDescription))),
		Optional("maxTokens", Number(Opt{"exclusiveMinimum", 0}, Default(16384), D(modelMaxTokensDescription))),
		Optional("samplingParams", parts.samplingParams),
		Optional("samplingParamsByThinkingLevel", parts.samplingParamsByThinkingLevel),
		Optional("compat", parts.compat),
	)
	return Object(props)
}

func imageModelDefinitionSchema(parts modelSchemaParts) *Schema {
	props := []Prop{P("type", Literal("image", D("An image generation model.")))}
	props = append(props, modelIdentityProps()...)
	props = append(props, Optional("api", nonChatAPISchema()))
	props = append(props, modelDefinitionCommonProps(parts)...)
	props = append(props, Optional("output", modelOutputSchema([]any{"image"})))
	return Object(props)
}

func classifierModelDefinitionSchema(parts modelSchemaParts) *Schema {
	props := []Prop{P("type", Literal("classifier", D("A decision model.")))}
	props = append(props, modelIdentityProps()...)
	props = append(props, Optional("api", nonChatAPISchema()))
	props = append(props, modelDefinitionCommonProps(parts)...)
	props = append(props,
		P("contextWindow", Number(Opt{"exclusiveMinimum", 0}, D(modelContextWindowDescription))),
		Optional("compat", parts.systemOneCompat),
	)
	return Object(props)
}

func modelDefinitionSchema(parts modelSchemaParts) *Schema {
	return Union([]*Schema{
		chatModelDefinitionSchema(parts),
		imageModelDefinitionSchema(parts),
		classifierModelDefinitionSchema(parts),
	})
}

func modelOverrideSchema(parts modelSchemaParts) *Schema {
	return Object([]Prop{
		Optional("name", nonEmptyString(D(modelNameDescription))),
		Optional("reasoning", Boolean(D(modelReasoningDescription))),
		Optional("thinkingLevelMap", parts.thinkingLevelMap),
		Optional("input", Array(ModelInputModalitySchema())),
		Optional("inputLimits", parts.inputLimits),
		Optional("cost", parts.partialCost),
		Optional("promptCache", parts.promptCache),
		Optional("contextWindow", Number(Opt{"exclusiveMinimum", 0}, D(modelContextWindowDescription))),
		Optional("maxTokens", Number(Opt{"exclusiveMinimum", 0}, D(modelMaxTokensDescription))),
		Optional("samplingParams", parts.samplingParams),
		Optional("samplingParamsByThinkingLevel", parts.samplingParamsByThinkingLevel),
		Optional("headers", parts.headers),
		Optional("compat", parts.compat),
	})
}

func imageModelOverrideSchema(parts modelSchemaParts) *Schema {
	return Object([]Prop{
		Optional("name", nonEmptyString(D(modelNameDescription))),
		Optional("input", Array(ModelInputModalitySchema())),
		Optional("inputLimits", parts.inputLimits),
		Optional("cost", parts.partialCost),
		Optional("headers", parts.headers),
		Optional("output", modelOutputSchema(nil)),
	})
}

func classifierModelOverrideSchema(parts modelSchemaParts) *Schema {
	return Object([]Prop{
		Optional("name", nonEmptyString(D(modelNameDescription))),
		Optional("input", Array(ModelInputModalitySchema())),
		Optional("inputLimits", parts.inputLimits),
		Optional("cost", parts.partialCost),
		Optional("headers", parts.headers),
		Optional("contextWindow", Number(Opt{"exclusiveMinimum", 0}, D(modelContextWindowDescription))),
		Optional("compat", parts.systemOneCompat),
	})
}

func providerConfigSchema(parts modelSchemaParts) *Schema {
	return Object([]Prop{
		Optional("name", nonEmptyString(D("Display name."))),
		Optional("baseUrl", nonEmptyString(D("API base URL. Also applies to the provider's built-in models."))),
		Optional("apiKey", nonEmptyString(D(`Literal key, "$NAME" environment interpolation, or "!command" output.`))),
		Optional("api", nonEmptyString(D(`API for the provider's chat models, such as "openai-completions", "openai-responses", "anthropic-messages", or "google-generative-ai".`))),
		Optional("oauth", Literal("radius", D("OAuth login flow. Requires baseUrl."))),
		Optional("headers", parts.headers),
		Optional("compat", parts.compat),
		Optional("authHeader", Boolean(Default(false), D("Whether to send the resolved API key as Authorization: Bearer."))),
		Optional("models", Array(modelDefinitionSchema(parts))),
		Optional("modelOverrides", Record(modelOverrideSchema(parts))),
		Optional("imageModelOverrides", Record(imageModelOverrideSchema(parts))),
		Optional("classifierModelOverrides", Record(classifierModelOverrideSchema(parts))),
	})
}

func ModelsConfigSchema() *Schema {
	return Object([]Prop{Optional("$schema", String()), P("providers", Record(providerConfigSchema(newModelSchemaParts())))})
}

func modelsArtifact() Artifact {
	return Artifact{
		Path:   "schemas/models.schema.json",
		Schema: ModelsConfigSchema(),
		Definitions: []Definition{
			{"ModelCost", ModelCostSchema()},
			{"ModelInputLimits", ModelInputLimitsSchema()},
			{"ModelPromptCache", ModelPromptCacheSchema()},
			{"ProviderCompat", ProviderCompatSchema()},
			{"ThinkingLevelMap", ThinkingLevelMapSchema()},
		},
	}
}

// KeybindingsArtifactPath is the path of the keybindings artifact, which the caller supplies to Render and ArtifactPaths.
const KeybindingsArtifactPath = "schemas/keybindings.schema.json"

func artifacts(keybindings Artifact) []Artifact {
	return []Artifact{modelsArtifact(), settingsArtifact(), keybindings, themeArtifact(), mcpArtifact()}
}

// ArtifactPaths lists the artifact paths in generation order (generate-schemas.ts schemaArtifacts).
func ArtifactPaths() []string {
	var paths []string
	for _, a := range artifacts(Artifact{Path: KeybindingsArtifactPath}) {
		paths = append(paths, a.Path)
	}
	return paths
}

// Render returns the rendered artifacts by path; keybindings is the keybindings artifact (codingagent.KeybindingsSchemaArtifact).
func Render(keybindings Artifact) (map[string]string, error) {
	out := map[string]string{}
	for _, a := range artifacts(keybindings) {
		text, err := a.Render()
		if err != nil {
			return nil, err
		}
		out[a.Path] = text
	}
	return out, nil
}
