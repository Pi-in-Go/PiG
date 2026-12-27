package ai

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/internal/coding/pigidentity"
)

func TestClientIdentityClientToken(t *testing.T) {
	baseNoClient := FormatUserAgent(&ClientIdentity{Client: new("")})
	if strings.HasSuffix(baseNoClient, " pi-ai") {
		t.Fatalf("empty client appended token: %q", baseNoClient)
	}
	if got, want := FormatUserAgent(nil), baseNoClient+" pi-ai"; got != want {
		t.Fatalf("FormatUserAgent(nil) = %q, want %q", got, want)
	}
	if got, want := FormatUserAgent(&ClientIdentity{Client: new("my-app/1.2")}), baseNoClient+" my-app/1.2"; got != want {
		t.Fatalf("FormatUserAgent(custom client) = %q, want %q", got, want)
	}
	if got, want := FormatUserAgent(&ClientIdentity{UserAgent: new(UserAgentShort), Client: new("my-app")}), pigidentity.UserAgentProduct+" my-app"; got != want {
		t.Fatalf("short with client = %q, want %q", got, want)
	}
	if got, want := FormatUserAgent(&ClientIdentity{UserAgent: new(UserAgentShort), Client: new("")}), pigidentity.UserAgentProduct; got != want {
		t.Fatalf("short with empty client = %q, want %q", got, want)
	}
	if got := FormatUserAgent(&ClientIdentity{UserAgent: new(UserAgentCustom("acme/1.0")), Client: new("my-app")}); got != "acme/1.0" {
		t.Fatalf("custom user agent should ignore client, got %q", got)
	}

	firstParty := ClientIdentityTarget{Provider: "radius", BaseURL: "https://radius.pi.dev/v1"}
	rootPiDev := ClientIdentityTarget{Provider: "custom", BaseURL: "https://pi.dev/api"}
	thirdParty := ClientIdentityTarget{Provider: "anthropic", BaseURL: "https://api.anthropic.com/v1"}
	spoofed := ClientIdentityTarget{Provider: "custom", BaseURL: "https://pi.dev.evil.example/v1"}

	id := &ClientIdentity{Client: new("pi-agent-core")}
	if got, want := GetIdentityHeaders(firstParty, id)["User-Agent"], baseNoClient+" pi-agent-core"; got != want {
		t.Fatalf("firstParty User-Agent = %q, want %q", got, want)
	}
	if got, want := GetIdentityHeaders(rootPiDev, nil)["User-Agent"], baseNoClient+" pi-ai"; got != want {
		t.Fatalf("rootPiDev User-Agent = %q, want %q", got, want)
	}
	if got := GetIdentityHeaders(thirdParty, id)["User-Agent"]; got != baseNoClient {
		t.Fatalf("thirdParty User-Agent = %q, want %q", got, baseNoClient)
	}
	if got := GetIdentityHeaders(spoofed, id)["User-Agent"]; got != baseNoClient {
		t.Fatalf("spoofed User-Agent = %q, want %q", got, baseNoClient)
	}

	merged := MergeClientIdentity(&ClientIdentity{Client: new("first")}, &ClientIdentity{Version: new("2.0.0")})
	if merged.Client == nil || *merged.Client != "first" {
		t.Fatalf("MergeClientIdentity dropped Client: %#v", merged)
	}
	merged = MergeClientIdentity(merged, &ClientIdentity{Client: new("")})
	if merged.Client == nil || *merged.Client != "" {
		t.Fatalf("MergeClientIdentity did not override Client with empty string: %#v", merged)
	}
}

func TestGoogleCompatThinkingConfigAndRequiresToolCallID(t *testing.T) {
	unversioned := &Model{ID: "gemini-helium", ProviderMeta: ProviderMetadata{ProviderID: "google", API: APIGoogleGenerativeAI}}
	if UsesGoogleThinkingLevel(unversioned) {
		t.Fatal("unversioned model without compat should default to budget")
	}
	if requiresGoogleToolCallID(unversioned) {
		t.Fatal("unversioned model without compat should not require tool call id")
	}

	levelModel := &Model{
		ID: "gemini-helium",
		ProviderMeta: ProviderMetadata{
			ProviderID: "google",
			API:        APIGoogleGenerativeAI,
			Compat:     &ModelCompat{ThinkingConfig: "level", RequiresToolCallID: new(true)},
		},
	}
	if !UsesGoogleThinkingLevel(levelModel) {
		t.Fatal("compat.thinkingConfig=level should enable thinkingLevel")
	}
	if !requiresGoogleToolCallID(levelModel) {
		t.Fatal("compat.requiresToolCallId=true should require tool call id")
	}

	budgetOverride := &Model{
		ID: "gemini-3.1-pro-preview",
		ProviderMeta: ProviderMetadata{
			ProviderID: "google",
			API:        APIGoogleGenerativeAI,
			Compat:     &ModelCompat{ThinkingConfig: "budget", RequiresToolCallID: new(false)},
		},
	}
	if UsesGoogleThinkingLevel(budgetOverride) {
		t.Fatal("compat.thinkingConfig=budget should override gemini-3 model id")
	}
	if requiresGoogleToolCallID(budgetOverride) {
		t.Fatal("compat.requiresToolCallId=false should override gemini-3 model id")
	}

	transcript := NormalizeContext(Context{Messages: []Message{
		UserMessage{Content: UserText("run")},
		AssistantMessage{
			API:        APIGoogleGenerativeAI,
			Provider:   "google",
			Model:      "gemini-helium",
			Content:    []AssistantContentBlock{ToolCall{ID: "call-1", Name: "lookup", Arguments: map[string]any{}}},
			StopReason: StopReasonToolUse,
		},
		ToolResultMessage{ToolCallID: "call-1", ToolName: "lookup", Content: []ToolResultMessageContent{TextContent{Text: "ok"}}},
	}})
	contents := ConvertGoogleMessages(levelModel, transcript)
	if len(contents) < 3 || contents[1].Parts[0].FunctionCall == nil || contents[1].Parts[0].FunctionCall.ID != "call-1" {
		t.Fatalf("expected functionCall.id with compat.requiresToolCallId=true, got %+v", contents)
	}
	if contents[2].Parts[0].FunctionResponse == nil || contents[2].Parts[0].FunctionResponse.ID != "call-1" {
		t.Fatalf("expected functionResponse.id with compat.requiresToolCallId=true, got %+v", contents)
	}
}

func TestSystemOneInputLimitsMaxPerRequest(t *testing.T) {
	img := ImageContent{MimeType: "image/png", Data: "cG5n"}
	model := ClassifierModel{
		ID:          "clef-custom",
		InputLimits: &ModelInputLimits{Images: &ModelImageInputLimits{MaxPerRequest: 2}},
	}
	req := &SystemOneWireRequest{State: "s"}
	if err := addSystemOneImages("TestService", model, SystemOneImageInputImages, []ImageContent{img, img, img}, req); err == nil || err.Error() != "TestService accepts at most 2 images for clef-custom, got 3" {
		t.Fatalf("expected maxPerRequest error for images, got %v", err)
	}
	if err := addSystemOneImages("TestService", model, SystemOneImageInputAssets, []ImageContent{img, img, img}, req); err == nil || err.Error() != "TestService accepts at most 2 images for clef-custom, got 3" {
		t.Fatalf("expected maxPerRequest error for assets, got %v", err)
	}
	unlimited := ClassifierModel{ID: "clef-unlimited"}
	if err := addSystemOneImages("TestService", unlimited, SystemOneImageInputImages, []ImageContent{img, img, img, img, img}, req); err != nil {
		t.Fatalf("model without maxPerRequest should accept 5 images, got %v", err)
	}
}

func TestAnthropicSchemaEnforcementFailedStopReason(t *testing.T) {
	t.Cleanup(func() { _ = CleanupSessionResources("") })
	reason, errMsg, err := mapAnthStopReason("schema_enforcement_failed", "")
	if err != nil {
		t.Fatalf("mapAnthStopReason returned error: %v", err)
	}
	if reason != StopReasonError || errMsg != "Claude's output did not match a strict schema (schema_enforcement_failed); the request can be sent again" {
		t.Fatalf("mapAnthStopReason = (%q, %q)", reason, errMsg)
	}
	if !IsRetryableAssistantError(AssistantMessage{StopReason: StopReasonError, ErrorMessage: errMsg}) {
		t.Fatalf("schema_enforcement_failed message must be retryable: %q", errMsg)
	}
}

func TestOAuthPageHTMLAndStyle(t *testing.T) {
	html := OAuthPageHTML(OAuthPageOptions{
		Title:   "Custom <Title>",
		Heading: "Heading & More",
		Message: "Done",
		Details: "detail",
	})
	if !strings.Contains(html, `<meta name="color-scheme" content="light dark" />`) {
		t.Fatal("missing color-scheme meta tag")
	}
	if !strings.Contains(html, "<style>"+OAuthPageStyle+"</style>") {
		t.Fatal("page style does not match OAuthPageStyle")
	}
	if !strings.Contains(OAuthPageStyle, "@media (prefers-color-scheme: dark)") {
		t.Fatal("OAuthPageStyle missing dark media query")
	}
	if !strings.Contains(html, "<title>Custom &lt;Title&gt;</title>") || !strings.Contains(html, "<h1>Heading &amp; More</h1>") {
		t.Fatal("page did not escape options")
	}
}

func TestAuthorizationCodeFromRedirectAndCatchInApp(t *testing.T) {
	state := "s-123"
	code, err := AuthorizationCodeFromRedirect("http://127.0.0.1:9999/cb?code=abc&state=s-123", "Radius", &state)
	if err != nil || code != "abc" {
		t.Fatalf("got (%q, %v), want (abc, nil)", code, err)
	}
	if _, err := AuthorizationCodeFromRedirect("not a url", "Radius", &state); err == nil || err.Error() != "Expected the full address from the browser's address bar" {
		t.Fatalf("invalid url err = %v", err)
	}
	if _, err := AuthorizationCodeFromRedirect("http://127.0.0.1/cb?code=abc&state=wrong", "Radius", &state); err == nil || err.Error() != "State mismatch" {
		t.Fatalf("state mismatch err = %v", err)
	}
	if _, err := AuthorizationCodeFromRedirect("http://127.0.0.1/cb?error=access_denied&error_description=User+denied&state=s-123", "Radius", &state); err == nil || err.Error() != "Radius authorization failed: User denied" {
		t.Fatalf("provider error err = %v", err)
	}
	if _, err := AuthorizationCodeFromRedirect("http://127.0.0.1/cb?state=s-123", "Radius", &state); err == nil || err.Error() != "Missing authorization code" {
		t.Fatalf("missing code err = %v", err)
	}

	var gotCode, gotRedirectURI string
	caught, err := CatchOAuthRedirectInApp(t.Context(), func(_ context.Context, req AuthRedirectRequest) (*AuthRedirect, error) {
		if req.Accepts.Type != "loopback" || req.State == nil || *req.State != state {
			t.Errorf("unexpected redirect request: %+v", req)
		}
		return &AuthRedirect{
			URI: "http://127.0.0.1:54321/app-cb",
			Wait: func(context.Context) (string, error) {
				return "http://127.0.0.1:54321/app-cb?code=caught-code&state=s-123", nil
			},
		}, nil
	}, AppOAuthRedirectOptions[string]{
		ProviderName: "Radius",
		Accepts:      AuthRedirectAccepts{Type: "loopback"},
		State:        &state,
		Complete: func(_ context.Context, code, redirectURI string) (string, error) {
			gotCode, gotRedirectURI = code, redirectURI
			return code + "@" + redirectURI, nil
		},
	})
	if err != nil || caught == nil {
		t.Fatalf("CatchOAuthRedirectInApp = (%v, %v)", caught, err)
	}
	defer caught.Close()
	val, ok, err := caught.Wait()
	if err != nil || !ok || val != "caught-code@http://127.0.0.1:54321/app-cb" || gotCode != "caught-code" || gotRedirectURI != "http://127.0.0.1:54321/app-cb" {
		t.Fatalf("caught.Wait() = (%q, %v, %v)", val, ok, err)
	}
}

func TestRadiusGatewayMismatchDefaultModelAndProduct(t *testing.T) {
	var seenProduct string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/oauth/device":
			body, _ := io.ReadAll(r.Body)
			if strings.Contains(string(body), "product=pi-roam") {
				seenProduct = "pi-roam"
			}
			writeRadiusJSON(w, 200, map[string]any{
				"device_code":               "dev-1",
				"user_code":                 "USER-1",
				"verification_uri":          "https://radius.example/pair",
				"verification_uri_complete": "https://radius.example/pair?code=USER-1",
				"expires_in":                600,
				"interval":                  1,
			})
		case "/v1/oauth/token":
			writeRadiusJSON(w, 200, map[string]any{
				"access_token":  "tok-1",
				"refresh_token": "ref-1",
				"expires_in":    3600,
			})
		case "/v1/config":
			writeRadiusJSON(w, 200, map[string]any{
				"baseUrl":      "https://radius.example/v1",
				"defaultModel": "claude-opus-4-6",
				"models": []map[string]any{
					{"id": "claude-opus-4-6", "name": "Claude Opus 4.6", "reasoning": true, "input": []string{"text"}, "cost": map[string]any{"input": 1, "output": 2, "cacheRead": 0, "cacheWrite": 0}, "contextWindow": 200000, "maxTokens": 8192},
				},
			})
		}
	}))
	defer server.Close()

	oauth := CreateRadiusOAuth(RadiusOAuthOptions{ID: "radius", Name: "Radius", Gateway: server.URL, Product: "pi-roam"})
	var gotCompleteURI string
	creds, err := oauth.LoginContext(t.Context(), OAuthLoginCallbacks{
		OnSelect: selectRadiusMethod(RadiusLoginMethodDeviceCode),
		OnDeviceCode: func(info OAuthDeviceCodeInfo) {
			gotCompleteURI = info.VerificationURIComplete
		},
	})
	if err != nil {
		t.Fatalf("device login failed: %v", err)
	}
	if seenProduct != "pi-roam" {
		t.Fatalf("product param not sent, got %q", seenProduct)
	}
	if gotCompleteURI != "https://radius.example/pair?code=USER-1" {
		t.Fatalf("VerificationURIComplete = %q", gotCompleteURI)
	}

	// Gateway mismatch on another gateway must fail RefreshToken and ToAuth.
	otherOAuth := CreateRadiusOAuth(RadiusOAuthOptions{ID: "radius", Name: "Radius", Gateway: "https://other.radius.example"})
	if _, err := otherOAuth.RefreshTokenContext(t.Context(), creds); err == nil || !strings.Contains(err.Error(), "This Radius sign-in is from") {
		t.Fatalf("expected gateway mismatch on RefreshToken, got %v", err)
	}
	cred, err := credentialFromOAuth(creds)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := otherOAuth.ToAuth(cred); err == nil || !strings.Contains(err.Error(), "This Radius sign-in is from") {
		t.Fatalf("expected gateway mismatch on ToAuth, got %v", err)
	}

	// Provider refresh sets DefaultModelID, persists Source, and rejects wrong-gateway stored catalog.
	provider := NewRadiusProvider(RadiusProviderOptions{ID: "radius", Name: "Radius", Gateway: server.URL, Product: "pi-roam"})
	if !reflect.DeepEqual(provider.ChatAPIs, []API{APIPiMessages}) ||
		!reflect.DeepEqual(provider.ClassifierAPIs, []ClassifierAPI{ClassifierAPIPiDecision}) ||
		!reflect.DeepEqual(provider.ImageAPIs, []ImageAPI{APIImagesPiImage}) {
		t.Fatalf("unexpected Radius APIs: chat=%v cls=%v img=%v", provider.ChatAPIs, provider.ClassifierAPIs, provider.ImageAPIs)
	}
	var persisted *ModelsStoreEntry
	err = provider.RefreshModels(RefreshModelsContext{
		Credential:   &cred,
		AllowNetwork: true,
		Signal:       t.Context(),
		Publish: func(pub ModelsPublication) (bool, error) {
			if pub.Update != nil {
				pub.Update()
			}
			if pub.Persist != nil {
				persisted = pub.Persist
			}
			return true, nil
		},
	})
	if err != nil {
		t.Fatalf("RefreshModels failed: %v", err)
	}
	if got := provider.GetDefaultModelID(); got != "claude-opus-4-6" {
		t.Fatalf("GetDefaultModelID() = %q, want claude-opus-4-6", got)
	}
	if persisted == nil || persisted.Source != radiusGatewayOrigin(server.URL) {
		t.Fatalf("persisted source = %+v, want %q", persisted, radiusGatewayOrigin(server.URL))
	}
}

func TestClassifierAndImageBuiltInRegistriesAndPreferredProviders(t *testing.T) {
	RegisterBuiltInClassifierAPIProviders()
	for _, api := range []ClassifierAPI{
		ClassifierAPITypesafeSystemOne,
		ClassifierAPICloudflareWorkersAISystemOne,
		ClassifierAPILlamaCppClassify,
		ClassifierAPIOpenAIDecisions,
		ClassifierAPIPiDecision,
	} {
		if _, ok := GetClassifierAPIProvider(api); !ok {
			t.Errorf("built-in classifier API %q not registered", api)
		}
	}
	RegisterBuiltInImagesAPIProviders()
	if _, ok := GetImagesAPIProvider(APIImagesPiImage); !ok {
		t.Error("built-in image API pi-image not registered")
	}

	if !IsPreferredProvider("radius") || !IsPreferredProvider("openrouter") || IsPreferredProvider("openai") {
		t.Fatal("IsPreferredProvider mismatch")
	}
	if CompareProviders(ProviderSummary{ID: "radius", Name: "Radius"}, ProviderSummary{ID: "openrouter", Name: "OpenRouter"}) >= 0 {
		t.Fatal("radius should sort before openrouter")
	}
	if CompareProviders(ProviderSummary{ID: "openrouter", Name: "OpenRouter"}, ProviderSummary{ID: "anthropic", Name: "Anthropic"}) >= 0 {
		t.Fatal("openrouter should sort before non-preferred anthropic")
	}
	if CompareProviders(ProviderSummary{ID: "anthropic", Name: "Anthropic"}, ProviderSummary{ID: "openai", Name: "OpenAI"}) >= 0 {
		t.Fatal("non-preferred providers should sort alphabetically by name")
	}
}

func TestCheckAuthDoesNotRefreshExpiredOAuthWrittenMeanwhile(t *testing.T) {
	refreshed := false
	store := NewInMemoryCredentialStore()
	provider := CreateProvider(CreateProviderOptions{
		ID: "race-check",
		API: ProviderAPIMap{
			APIOpenAICompletions: &ProviderStreams{Stream: func(context.Context, *Model, TranscriptContext, StreamOptions) (*AssistantMessageEventStream, error) {
				return nil, nil
			}},
		},
		Auth: ProviderAuth{
			APIKey: &APIKeyAuth{
				Name: "API key",
				Resolve: func(ctx context.Context, input APIKeyAuthInput) (*AuthResult, error) {
					// Simulate an expired OAuth credential arriving in the store while Resolve runs.
					_, _ = store.Modify(ctx, "race-check", func(*Credential) (*Credential, error) {
						return &Credential{
							Type:    CredentialOAuth,
							Access:  "expired",
							Refresh: "ref",
							Expires: time.Now().Add(-time.Hour).UnixMilli(),
						}, nil
					})
					return nil, nil
				},
			},
			OAuth: &OAuthAuth{
				Name: "OAuth",
				Refresh: func(context.Context, Credential) (Credential, error) {
					refreshed = true
					return Credential{}, errors.New("must not refresh during CheckAuth")
				},
				ToAuth: func(c Credential) (ModelAuth, error) { return ModelAuth{APIKey: c.Access}, nil },
			},
		},
	})
	if !reflect.DeepEqual(provider.ChatAPIs, []API{APIOpenAICompletions}) {
		t.Fatalf("ChatAPIs = %v, want [%s]", provider.ChatAPIs, APIOpenAICompletions)
	}
	models := CreateModels(CreateModelsOptions{
		Credentials: store,
	})
	models.SetProvider(provider)
	check, err := models.CheckAuth(t.Context(), "race-check")
	if err != nil || check != nil {
		t.Fatalf("CheckAuth = (%+v, %v), want (nil, nil)", check, err)
	}
	if refreshed {
		t.Fatal("CheckAuth triggered OAuth refresh")
	}
}
