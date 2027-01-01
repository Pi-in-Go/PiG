# Custom providers

A PiG extension can register or override model providers. Use this mechanism when an OpenAI-compatible `models.json` entry is not sufficient or when the provider needs custom authentication, refresh, or request behavior.

Provider registration is an extension capability. Keep provider-specific code outside Stock PiG.

<a id="choose-the-smallest-mechanism"></a>
## Choose the smallest integration

| Need | Use |
|---|---|
| Add models behind a supported API | `~/.pig/agent/models.json` |
| Change an existing provider endpoint or headers | `models.json` or a small provider extension |
| Discover models dynamically | A provider extension with `refreshModels` |
| Add provider metadata or a `/login` OAuth flow | Provider extension |
| Implement an unsupported wire protocol | A provider extension with `stream` or `streamSimple` |
| Select the provider for one agent application | Piglet `model` preference plus the provider extension |
| Supply product credentials or endpoints | External product configuration, not portable Piglet source |

A provider extension is an [extension](/docs/latest/extensions), so it follows the same loading, trust, reload, and error behavior. See [Models](/docs/latest/models) before you create a provider extension.

## Worked example: a local model with `models.json`

Most local servers (Ollama, LM Studio, vLLM, llama.cpp's server) speak the OpenAI chat API. You add one with a JSON file and no code. Save this as `~/.pig/agent/models.json`, with your server's address and the model name it serves:

```json
{
  "providers": {
    "ollama": {
      "baseUrl": "http://localhost:11434/v1",
      "api": "openai-completions",
      "apiKey": "ollama",
      "models": [
        { "id": "llama3.2", "name": "Llama 3.2 (local)", "contextWindow": 128000, "maxTokens": 4096 }
      ]
    }
  }
}
```

| Field | Meaning |
|---|---|
| `providers.<name>` | The provider name. You use it in `--model <name>/<id>`. |
| `baseUrl` | The server address of the API. An OpenAI-compatible server usually ends the address with a `v1` path part. |
| `api` | The protocol. `openai-completions` is the OpenAI chat API. A custom model needs an `api` on the model or on its provider, unless it replaces a built-in model of that provider. Without one, PiG reports `no "api" specified. Set at provider or model level.` and ignores the provider's entry, as Pi does. PiG 0.4.x defaulted it. |
| `apiKey` | The key to send. A local server usually ignores it, but PiG requires some value: without `apiKey`, the provider's models are left out of the list with no error, and PiG says `No models available`. |
| `models[].id` | The model's name on the server. Spell it as the server lists it. |
| `models[].contextWindow`, `maxTokens` | How much the model can hold, and the longest reply to ask for. They drive the footer percentage and compaction. |

Check that PiG sees the model. The table lists every model PiG can use, yours included:

```bash
pig --list-models
```

```text
provider  model     context  max-out  thinking  images
ollama    llama3.2  128K     4.1K     no        no
```

Run it:

```bash
pig --model ollama/llama3.2 -p "Say hello"
```

PiG sends the request to `baseUrl`. If the server is not running, the command prints this and exits 1:

```text
Connection error.
```

Start the server and run it again. A model chosen with `/model` or `Ctrl+L` lists under its provider name. `Ctrl+S` in the selector makes it the default.

A mistake in the file is reported with the file's path, and the rest of PiG still starts. This is the message for a file that is not valid JSON:

```text
Warning: errors loading models.json:
Failed to parse models.json: Expected property name or '}' in JSON at position 16 (line 2 column 1)

File: /home/you/.pig/agent/models.json
No models available. Use /login to log into a provider via OAuth or API key. ...
```

Edit the file and start PiG again. For a model that does not exist on the server, the server's own error comes back, so check the model name first. [Models](/docs/latest/models) covers sampling options for this file and [Providers](/docs/latest/providers) lists the built-in providers.

## Register a provider

Create a Go extension:

```bash
pig extension init ./corporate-ai --lang go
```

Register provider configuration from its factory:

```go
package corporateai

import sdk "github.com/Pi-in-Go/PiG/extensions/sdk"

func Extension() *sdk.Extension {
    ext := sdk.New("corporate-ai")
    ext.RegisterProvider("corporate-ai", sdk.ProviderConfig{
        "name":    "Corporate AI",
        "baseUrl": "https://ai.example.com/v1",
        "apiKey":  "$CORPORATE_AI_API_KEY",
        "api":     "openai-completions",
    })
    return ext
}
```

Use environment interpolation for a secret. Do not place a literal credential in extension source or Piglet YAML.

There are two registration forms:

- **Complete `Provider` object:** `ext.RegisterNativeProvider(*sdk.Provider)` in the Go SDK, `extension.API.RegisterNativeProvider` in in-process Go, or `pi.registerProvider(provider)` in Node. Prefer this form for new integrations that own authentication, filtering, discovery, refresh, or streaming. PiG composes `models.json` overrides above a registered native provider.
- **Configuration object (`ProviderConfig`):** `ext.RegisterProvider(name, sdk.ProviderConfig{...})` in Go or `pi.registerProvider(name, config)` in Node for static endpoint/header overrides or legacy integrations.

Registering only `baseUrl` or `headers` for an existing provider preserves its built-in models, authentication, and compatibility settings—use this for a proxy or gateway instead of copying the built-in catalog. Supplying `models` in the configuration form replaces that provider's models across chat, image, and classifier operations. An omitted `type` means `"chat"`; `"image"` and `"classifier"` models require explicit discriminants, with implementations supplied in `images` and `classifiers` keyed by `api` (or a built-in API such as `typesafe-system-one`). Equal model IDs in different operations remain distinct. Model-level `baseUrl` values take precedence over the provider endpoint.

Use `ext.UnregisterProvider(name)` (or `ctx.ModelRegistry().UnregisterProvider(name)` after startup, `pi.unregisterProvider(name)` in Node) to remove a dynamic provider and restore any built-in behavior it replaced.

### When a registration takes effect

A provider that an extension registers while it loads, as a configuration or as a `Provider` object, takes effect after every extension has loaded, as in Pi. If the model registry rejects the registration, for example because a model has no `api`, PiG reports `Extension "<path>" error: <message>` and the extension stays loaded. A rejected registration leaves nothing behind: a registration of the same provider by another extension stays as it was, and the rejected one's login and model list are not shown. At startup, this error ends the run. A provider that an extension registers after it loaded takes effect at once, and the error returns to the extension.

## Provide authentication

Static providers resolve an API key from a literal, environment interpolation, or a command using the same syntax as `models.json`:

- `$NAME` and `${NAME}` read environment variables.
- A leading `!command` uses command output.
- `$$` emits a literal `$`.
- `$!` emits a literal leading `!`.

Use native provider authentication when the integration needs stored credentials, custom resolution, provider-scoped environment, or multiple login methods. Never write access tokens, refresh tokens, authorization headers, or complete provider responses to ordinary logs.

### OAuth providers

An extension can register an OAuth provider through the same provider declaration. The language SDK exposes callbacks for:

- browser authorization;
- device codes;
- progress messages;
- text prompts;
- option selection;
- manual code input;
- token refresh;
- API-key derivation;
- optional extension-owned credential storage.

PiG inspects registration before a Session so the provider can appear in:

```bash
pig login --list
pig login corporate-ai
```

Registration inspection constructs the extension but does not dispatch Session, tool, command, event, shortcut, or renderer handlers.

Duplicate provider IDs fail and identify both owners. Login starts only the extension that owns the selected provider.

In interactive `/login`, an option-selection prompt opens a selector in the login dialog. Cancelling the selector cancels the login.

A provider object logs in with the methods its `auth` declares, as in Pi. Node extensions pass it to Pi's `registerProvider(provider)` overload. The Go SDK takes it with `ext.RegisterNativeProvider(*sdk.Provider)`, and in-process Go code with `extension.API.RegisterNativeProvider`. `/login` lists an account sign-in when `auth.oauth` is declared, labelled with its `loginLabel`. The API-key login runs the provider's own `auth.apiKey.login` and its prompts. A provider without its own API-key login gets the generic API-key prompt. A provider object can declare no auth method at all, as Pi's `ProviderAuth` allows.

An `auth.oauth` login receives the app's login options as its second argument, as in Pi: `func(sdk.AuthInteraction, sdk.LoginOptions) (*sdk.Credential, error)` in Go, `login(interaction, options)` in Python and `Fn(AuthInteraction, LoginOptions)` in Rust. `LoginOptions.GetDeviceID` is nil in Go when the app supplies no device ID. An `info` event of the login shows in the login dialog with its message and links, and a `secret` prompt follows the **Mask secret input** setting.

A Go provider's credential is an ordered `*sdk.Credential`. Build one with `sdk.NewCredential("type", "api_key", "key", key)`, read it with `Get`, `String` and `Keys`, and refresh it with `Clone` and `Set`. `auth.json` stores the credential's keys in the order the provider gave them, as Pi does. `pig extension upgrade` rewrites a Go provider written for the earlier `map[string]any` credential and login signature where it can, and names the change where it cannot (see [Extensions](/docs/latest/extensions)).

In device-code flows, pressing Enter (`tui.select.confirm`) opens the verification URL and copies the code by default; a provider can disable either action with `OpenBrowserOnConfirm` / `openBrowserOnConfirm: false` or `CopyCodeOnConfirm` / `copyCodeOnConfirm: false` on its device-code notification.

### Credential ownership

Use PiG's normal credential store when the provider does not declare its own store. Use an extension-owned store only when the provider contract requires it.

An extension-owned store must:

- protect file permissions;
- avoid logging tokens;
- report whether credentials are present;
- delete credentials through the matching logout path;
- surface errors instead of returning false success.

Environment variables take precedence when the provider contract defines that behavior.

## Dynamic provider state

Provider registrations belong to the live extension generation. PiG removes them when the extension shuts down or a replacement fails to register.

A successful atomic reload replaces provider state with the new validated extension set. A failed replacement keeps the previous working set.

## Supply and refresh models

Every model needs an ID, display name, input capabilities, and cost metadata. Chat and classifier models also need `contextWindow`; chat models need `maxTokens` and `reasoning`; image models declare their `output` modalities. Set `api` at the provider level unless one model requires an override.

Set `promptCache.short` or `promptCache.long` to the provider's best-effort cache lifetime in seconds when PiG should keep an idle prompt cache warm, or leave them unset to disable cache warming for that retention tier.

Set `rank` and `label` when a catalog lists the same model more than once or includes entries users rarely want. `/model` and `/scoped-models` show `label` next to the model ID, and search matches it. A higher `rank` (default `0`) moves the model below similar search matches, `--list-models` sorts by rank within each provider, and a fuzzy `--model` pattern picks the lowest rank first. `rank` is a single scale across all providers, so assign a nonzero rank only to secondary choices such as duplicates or helper models.

Compatibility flags describe verified differences in an otherwise supported API. Confirm request fields and response behavior against the actual server before enabling them.

Use `refreshModels` when the catalog comes from a live service, and pass `context.Signal` to blocking I/O so callers can cancel refreshes:

- A complete `Provider` implements `RefreshModels(sdk.RefreshModelsContext) error` (void in Node) and calls `context.Publish(...)` to install provider-owned model state, after which `getModels()` exposes the latest list.
- Legacy `ProviderConfig` uses `sdk.ProviderRefreshModelsFunc` (`refreshModels` in Node), which returns mixed-operation model definitions that replace that registration's live models and apply any requested persistence.

Publish persisted catalog data only when it should survive across runs. A live local service can update its in-memory list without persisting it; a remote catalog can retain a snapshot for offline startup.

## Reuse a supported streaming API

Use one of PiG's built-in API implementations whenever the provider protocol matches it: `anthropic-messages`, `openai-completions`, `openai-responses`, `openai-codex-responses`, `google-generative-ai`, `google-vertex`, `azure-openai-responses`, `mistral-conversations`, `bedrock-converse-stream`, or `pi-messages`.

A provider extension can customize authentication, base URLs, headers, model filtering, and discovery while delegating request conversion and streaming to an existing API implementation. This preserves message conversion, tool handling, usage accounting, cancellation, and compatibility behavior without maintaining a second stream parser.

## Implement custom streaming

Implement `stream` or `streamSimple` only when no existing API implementation can represent the service.

The stream receives a normalized `TranscriptContext`. System prompts and tool declarations live in transcript system messages, so read them with `sdk.GetCurrentSystemPrompt` / `getCurrentSystemPrompt` and `sdk.GetCurrentTools` / `getCurrentTools` rather than expecting top-level `systemPrompt` or `tools` fields. If the model does not support mid-conversation system messages, call `sdk.CollapseSystemMessages` / `collapseSystemMessages` to fold later system messages into the leading one.

A custom stream must:

1. Create an assistant message with provider, model, timestamp, pending stop reason, content, and zeroed usage.
2. After request setup succeeds, emit one `start` event before any content events.
3. Update each content block before emitting events whose `partial` field exposes that state, keeping text, thinking, and tool-call events balanced and producing valid parsed tool-call arguments by `toolcall_end`.
4. Finalize usage, cost, content, and stop reason.
5. Emit exactly one terminal `done` or `error` event and close the stream.
6. Convert cancellation into an aborted result.

Request setup can fail before `start` and terminate directly with `error`; missing request authentication may also fail before a stream is returned.

Honor the instrumentation callbacks supplied on `sdk.ProviderStreamOptions` (or `SimpleStreamOptions` in Node):

- Call `OnPayload` / `onPayload` before sending the request and use any replacement payload it returns.
- Call `OnResponse` / `onResponse` after receiving the response and before consuming its body.
- Call `OnProviderStreamEvent` / `onProviderStreamEvent` for each parsed provider event before normalizing it.
- Pass through `Signal` and provider-scoped environment values (`Values`).

`sdk.ProviderStreamOptions` has no `TransformHeaders`: the model runtime applies `transformHeaders` itself and never passes it to a provider's stream.

### Per-request HTTP transport

Node extensions can pass Pi's `fetch` option to model requests. PiG calls that function in the originating extension process. It sends the request URL, method, headers, and serialized body unchanged and reads the response body on demand. Cancellation, response-read errors, and transport errors remain on that request. Closing the response or shutting down the extension releases its reader. The native Go equivalent is `ai.StreamOptions.Fetch`.

This option applies to HTTP, not WebSocket connections. Google Generative AI and Google Vertex reject custom fetch functions, as in Pi. For Cloudflare binding routes, use the binding auth sentinel and explicit `Authorization: null` and `x-api-key: null` headers so placeholder credentials do not override gateway-managed credentials.

## Connection failure

A provider extension can hold live state even when no tool call is active. PiG keeps heartbeat active while the connection owns that state.

If the connection fails, PiG cancels pending calls and removes state owned by the failed generation. It does not replay a provider request automatically.

## Report failures and usage

Set a concrete terminal stop reason on every assistant message. Error and aborted messages need an `errorMessage`; successful messages need accurate input, output, cache, total-token, and cost values.

PiG compacts and retries after recognized context-overflow errors. If a service uses an unrecognized overflow message, normalize only that provider's overflow response to `context_length_exceeded` in a guarded `message_end` handler. Do not rewrite rate limits or transient provider failures as context overflow; those use PiG's normal retry behavior.

## Test the integration

### Validate registration

Validate the extension against the `pig` binary that will run it:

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

Test at least:

- ordinary and empty text responses;
- tool calls and tool results;
- image input and image tool results when supported;
- usage and cost accounting;
- abort behavior and cancellation;
- context overflow;
- malformed or partial streams;
- Unicode boundaries;
- cross-provider session handoff;
- authentication refresh and cancellation.

For deterministic Go tests, `ai.NewFauxProvider` and the provider suites under `ai/` show the stream lifecycle expected of built-in providers. Run the extension directly with `pig -e` while developing, then move it to a discovered extension location or distribute it in a [Package](/docs/latest/packages); use `/reload` after changing a discovered provider extension in an active session.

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

## Pi reference

Pi exposes its provider API to in-process TypeScript extensions. PiG maps the same behavior through its extension SDKs and host contract.

See [upstream Pi's custom provider documentation](https://pi.dev/docs/latest/custom-provider) for the reference implementation.

## Related documentation

- [Models](/docs/latest/models)
- [Providers](/docs/latest/providers)
- [Extensions](/docs/latest/extensions)
- [Piglets](/docs/latest/piglets)
