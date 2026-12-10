// SPDX-License-Identifier: MIT

package ai

// Ports packages/ai/src/providers/google-ai-ultra.ts.

// GoogleAIUltraProviderID is the provider ID for the Google AI Ultra plan.
const GoogleAIUltraProviderID = string(KnownProviderGoogleAIUltra)

const googleAIUltraBaseURL = "https://generativelanguage.googleapis.com/v1beta"

// GoogleAIUltraProvider builds the Google AI Ultra plan provider for an app's own Google client.
// Not part of BuiltinProviders(): Google approves each app's client separately, so an app must
// register its own and add this provider itself.
func GoogleAIUltraProvider(client GoogleAIUltraClient) *ModelsProvider {
	catalog := GoogleAIUltraModels()
	values := catalog.Values()
	models := make([]AnyModel, 0, len(values))
	for _, m := range values {
		models = append(models, m)
	}
	return CreateProvider(CreateProviderOptions{
		ID:      GoogleAIUltraProviderID,
		Name:    new("Google AI Ultra plan"),
		BaseURL: googleAIUltraBaseURL,
		Auth: ProviderAuth{
			OAuth: LazyOAuth(LazyOAuthInput{
				Name:           "Google AI Ultra plan",
				IsSubscription: true,
				LoginLabel:     "Sign in with Google (AI Ultra)",
				SignedInLabel:  "Google AI Ultra plan connected",
				Load: func() (*OAuthAuth, error) {
					return CreateGoogleAIUltraOAuth(client), nil
				},
			}),
		},
		Models: models,
		API:    GoogleInteractionsAPI(),
	})
}
