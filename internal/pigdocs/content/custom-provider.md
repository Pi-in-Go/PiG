# Custom providers

A PiG extension can register or override model providers when a service needs custom authentication, dynamic model discovery, request handling, or streaming. If the service already speaks a supported API with static models, configure it in `~/.pig/agent/models.json` instead.

Provider registration is an extension capability. Keep provider-specific code outside Stock PiG.

## Choose the smallest integration

| Need | Use |
|---|---|
| Add models behind a supported OpenAI/Anthropic/etc. API | `~/.pig/agent/models.json` ([Models](models.md)) |
| Redirect an existing provider endpoint or headers | `models.json` or a small provider extension |
| Discover models dynamically | A provider with `refreshModels` |
| Add a `/login` flow or provider metadata | Provider extension |
| Implement an unsupported wire protocol | A provider with `stream` or `streamSimple` |
| Select the provider for one agent application | Piglet `model` preference plus the provider extension |
| Supply product credentials or endpoints | External product configuration, not portable Piglet source |

A provider extension is an [extension](extensions.md), so it follows the same loading, trust, reload, and error behavior.

## Register a provider

Create a Go extension:

```bash
pig extension init ./corporate-ai --lang go
```

PiG supports two registration forms from the extension factory (as well as TypeScript `pi.registerProvider()` and equivalent Python, Rust, and Lisp SDK calls):

- **Complete native provider (`ext.RegisterNativeProvider(&sdk.Provider{...})`)**: owns authentication, model filtering, discovery/refresh, and streaming. Prefer this for new integrations that need more than static endpoint and model metadata. PiG composes `models.json` overrides above a registered native provider.
- **Provider configuration (`ext.RegisterProvider(name, sdk.ProviderConfig{...})`)**: configures endpoint overrides, static models, OAuth, `refreshModels`, or custom `streamSimple` / `images` / `classifiers` callbacks.

Registering only `baseUrl` or `headers` for an existing provider preserves its built-in models, authentication, API implementation, and compatibility settings. Do not copy a built-in catalog just to point at a gateway or proxy:

```go
package corporateai

import sdk "github.com/Pi-in-Go/PiG/extensions/sdk"

func Extension() *sdk.Extension {
	ext := sdk.New("corporate-ai")
	ext.RegisterProvider("anthropic", sdk.ProviderConfig{
		"baseUrl": "https://gateway.example.com/anthropic",
		"headers": map[string]string{
			"X-Gateway-Key": "$GATEWAY_API_KEY",
		},
	})
	return ext
}
```

To register a new compatible endpoint with its own catalog:

```go
ext.RegisterProvider("corporate-ai", sdk.ProviderConfig{
	"name":    "Corporate AI",
	"baseUrl": "https://ai.example.com/v1",
	"apiKey":  "$CORPORATE_AI_API_KEY",
	"api":     "openai-completions",
	"models": []map[string]any{
		{
			"type":          "chat",
			"id":            "review-model",
			"name":          "Review Model",
			"reasoning":     false,
			"input":         []string{"text"},
			"cost":          map[string]any{"input": 0, "output": 0, "cacheRead": 0, "cacheWrite": 0},
			"contextWindow": 128000,
			"maxTokens":     8192,
		},
	},
})
```

Supplying `models` in `ProviderConfig` replaces that provider's models across chat, image, and classifier operations. An omitted `type` means `"chat"`; image and classifier models require explicit `"type": "image"` or `"type": "classifier"` and matching `images` or `classifiers` handlers keyed by `api` (unless using a built-in image or classifier API such as `typesafe-system-one`). Model-level `baseUrl` values override the provider `baseUrl`, and equal model IDs in different operations remain distinct.

Calls made after initial extension loading (`ctx.ModelRegistry.RegisterProvider` / `UnregisterProvider`, or `pi.registerProvider` / `pi.unregisterProvider` in TypeScript) take effect immediately. Unregistering a dynamic provider restores any built-in behavior it replaced.

Use environment interpolation for secrets. Do not place literal credentials in extension source or Piglet YAML. In PiG, registering an empty `apiKey` leaves the provider unconfigured until a stored credential, environment variable, or non-empty key supplies one (D203).

The exact provider model fields depend on the provider API implemented by the current PiG version. Validate the extension against the binary that will run it.

### Validate registration

```bash
pig install ./corporate-ai --validate-only --json
```

List models after selecting the extension:

```bash
pig -e ./corporate-ai --list-models
```

Use a Piglet when the provider belongs to a named application:

```yaml
name: corporate-review
extensions:
  - name: corporate-ai
    origins: [local:./extensions/corporate-ai]
model:
  provider: corporate-ai
  name: review-model
```

## Provide authentication

Static providers resolve `apiKey` using the same syntax as `models.json`:

- `$NAME` and `${NAME}` read environment variables.
- A leading `!command` uses command stdout.
- `$$` emits a literal `$`.
- `$!` emits a literal leading `!`.

Use native provider authentication (`sdk.ProviderAuth` with `APIKeyAuth` and/or `OAuthAuth`) when the integration needs stored credentials, custom resolution, provider-scoped environment, or multiple login methods.

### OAuth providers

An extension can register an OAuth provider through `OAuthAuth` or the `oauth` field of `ProviderConfig`. The SDK exposes UI-neutral callbacks for:

- browser authorization;
- device codes;
- progress messages;
- text prompts;
- option selection;
- manual code input;
- token refresh;
- API-key derivation;
- optional extension-owned credential storage.

Honor cancellation and the supplied abort signal during network requests. For device-code login, pressing Enter (`tui.select.confirm`) can open the verification URL and copy the code; providers can disable either with `openBrowserOnConfirm: false` or `copyCodeOnConfirm: false`.

PiG inspects registration before a Session so the provider appears in:

```bash
pig login --list
pig login corporate-ai
```

Registration inspection constructs the extension but does not dispatch Session, tool, command, event, shortcut, or renderer handlers. Duplicate provider IDs fail and identify both owners. Login starts only the extension that owns the selected provider.

### Credential ownership

Use PiG's normal credential store (`~/.pig/agent/auth.json`) when the provider does not declare its own store. Use an extension-owned store only when the provider contract requires it.

An extension-owned store must:

- protect file permissions;
- avoid logging access tokens, refresh tokens, authorization headers, or full provider payloads;
- report whether credentials are present;
- delete credentials through the matching logout path;
- surface errors instead of returning false success.

Environment variables take precedence when the provider contract defines that behavior.

## Supply and refresh models

Every model needs an `id`, display `name`, `input` capabilities, and `cost` metadata. Chat and classifier models also need `contextWindow`; chat models need `maxTokens` and `reasoning`; image models declare `output` modalities. Set `api` at the provider level unless a specific model requires an override.

- **`promptCache`**: set `promptCache.short` or `promptCache.long` to the provider's best-effort cache lifetime in seconds when PiG should keep an idle prompt cache warm; omit to disable warming for that tier.
- **`rank` and `label`**: `/model` and `/scoped-models` display `label` next to the model ID and search matches it. A higher `rank` (default `0`) sorts below similar search matches across all providers on one shared scale, and fuzzy `--model` patterns prefer the lowest rank first. Assign a non-zero rank only to secondary choices such as duplicates or helper models.
- **Compatibility flags**: enable them only after verifying actual server request/response behavior, not just an endpoint's claim of compatibility.

Use `RefreshModels` (`refreshModels`) when the catalog comes from a live service, and pass `context.Signal` to blocking I/O so refreshes can be canceled:

- A complete `sdk.Provider` implements `RefreshModels(RefreshModelsContext) error`, calls `context.Publish(ModelsPublication{Update: ...})` to install provider-owned state, and exposes the latest list synchronously from `GetModels()`. Set `RefreshModelsAuth: "configured"` when the catalog endpoint needs no provider credential so a stale OAuth login does not block refresh.
- A legacy `ProviderConfig` `refreshModels` callback returns the replacement model definitions (and may call `context.Publish` when persistence is requested).

Publish persisted catalog data only when it should survive across runs (for example, a remote catalog snapshot for offline startup); leave live local catalogs in memory.

## Reuse a supported streaming API

Use one of PiG's built-in API implementations whenever the service speaks a supported wire protocol:

- `anthropic-messages`
- `openai-completions`, `openai-responses`, `openai-codex-responses`
- `azure-openai-responses`
- `google-generative-ai`, `google-vertex`
- `mistral-conversations`
- `bedrock-converse-stream`
- `pi-messages`

A provider can customize authentication, base URLs, headers, model filtering, and discovery while delegating request conversion and streaming to a built-in API. This preserves PiG's message conversion, tool handling, usage accounting, cancellation, and compatibility behavior.

## Implement custom streaming

Implement `StreamSimple` (`streamSimple`) only when no built-in API can represent the service.

The stream receives a normalized transcript context. System prompts and tool declarations live in transcript system messages rather than top-level `systemPrompt` or `tools` fields; collapse mid-conversation system messages into the leading system message if the backend does not support them in place.

A custom stream must:

1. Create an assistant message with provider, model, timestamp, pending stop reason, content, and zeroed usage.
2. After request setup succeeds, emit one `start` event before content events.
3. Update each content block before emitting events whose `partial` snapshot exposes it, emitting balanced text, thinking, and tool-call events with valid parsed tool-call arguments by `toolcall_end`.
4. Finalize usage, cost, content, and stop reason.
5. Emit exactly one terminal `done` or `error` event and close the stream.
6. Convert cancellation (`Signal`) into an aborted result.

Request setup may fail before `start` and terminate directly with `error`, and missing request authentication may fail synchronously before returning a stream.

Honor the request instrumentation hooks in `ProviderStreamOptions` (or TypeScript `SimpleStreamOptions`):

- Call `OnPayload` (`onPayload`) before sending the request and use any replacement payload it returns.
- Call `OnResponse` (`onResponse`) after receiving the response and before consuming its body.
- Invoke `OnProviderStreamEvent` (`onProviderStreamEvent`) for each parsed provider event before normalizing it.
- Pass through the abort signal and provider-scoped environment.

## Report failures and usage

Set a concrete terminal stop reason on every final assistant message. Error and aborted messages need an `errorMessage`; successful messages need accurate input, output, cache, total-token, and cost values.

PiG compacts and retries automatically on recognized context-overflow errors. If a custom service reports overflow with an unrecognized message, normalize only that provider's overflow response to `context_length_exceeded` in a guarded `message_end` handler. Never rewrite rate limits or transient failures as context overflow; those use PiG's normal retry path.

## Test the integration

Test at least:

- ordinary and empty text responses;
- tool calls and tool results;
- image input and image tool results when supported;
- usage and cost accounting;
- abort behavior;
- context overflow;
- malformed or partial streams;
- Unicode boundaries;
- cross-provider session handoff;
- authentication refresh and cancellation.

Validate during development with `pig install <path> --validate-only --json` and `pig -e <path>`, use `/reload` after editing a discovered provider extension in an active session, and distribute through [Packages](packages.md) or [Piglets](piglets.md).

## Dynamic provider state

Provider registrations belong to the live extension generation. PiG removes them when the extension shuts down or a replacement fails to register.

A successful atomic reload replaces provider state with the new validated extension set. A failed replacement keeps the previous working set.

## Connection failure

A provider extension can hold live state even when no tool call is active. PiG keeps heartbeat active while the connection owns that state.

If the connection fails, PiG cancels pending calls and removes state owned by the failed generation. It does not replay a provider request automatically.

## Fused providers

A compatible Go provider extension can be fused into a Piglet Binary. Fusion does not change registration or credential semantics.

PiG Standard requires all selected extensions to fuse. A provider added to Standard must therefore be a compatible Go factory and pass source and fused lifecycle tests.

## Security

A provider extension can receive prompts, model responses, headers, and credentials. Review it as security-sensitive code.

Do not:

- hardcode credentials;
- send PiG or user data to an undeclared endpoint;
- hide certificate failures;
- retry non-idempotent requests without a defined policy;
- retain tokens after logout;
- claim an upstream provider identity for a different service.

## Upstream distinction

Upstream Pi exposes its provider API to in-process TypeScript extensions. PiG maps equivalent behavior through its extension SDKs and host contract.

Use [upstream Pi's custom provider documentation](https://pi.dev/docs/latest/custom-provider) when you are writing an extension for Pi itself.

## Related documentation

- [Models](models.md)
- [Providers](providers.md)
- [Extensions](extensions.md)
- [Packages](packages.md)
- [Piglets](piglets.md)
