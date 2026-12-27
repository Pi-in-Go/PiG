package coding

import (
	"context"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/builtin/codemode"
)

func TestHandleBillingResponseAndGetBillingLabel(t *testing.T) {
	sess := &Session{}
	radiusModel := &ai.Model{
		ID:           "claude-opus-4-6",
		ProviderMeta: ai.ProviderMetadata{ProviderID: "radius", API: ai.APIPiMessages},
	}

	// Non-2xx response does nothing.
	if w := HandleBillingResponse(sess, radiusModel, ai.ProviderResponse{Status: 429, Headers: map[string]string{"x-radius-credit-pool": "payg"}}); w != "" {
		t.Fatalf("non-2xx warning = %q, want empty", w)
	}

	// First 2xx with plan sets label to (sub) with no warning.
	if w := HandleBillingResponse(sess, radiusModel, ai.ProviderResponse{Status: 200, Headers: map[string]string{"x-radius-credit-pool": "plan"}}); w != "" {
		t.Fatalf("plan warning = %q, want empty", w)
	}
	if got := sess.BillingLabel(radiusModel); got != "(sub)" {
		t.Fatalf("BillingLabel(plan) = %q, want (sub)", got)
	}

	// Transition plan -> payg emits warning and updates label to (payg).
	w := HandleBillingResponse(sess, radiusModel, ai.ProviderResponse{Status: 200, Headers: map[string]string{"x-radius-credit-pool": "payg"}})
	if !strings.Contains(w, "pay-as-you-go credits") {
		t.Fatalf("plan->payg warning = %q, want payg warning", w)
	}
	if got := sess.BillingLabel(radiusModel); got != "(payg)" {
		t.Fatalf("BillingLabel(payg) = %q, want (payg)", got)
	}

	// Repeated payg does not warn again.
	if w2 := HandleBillingResponse(sess, radiusModel, ai.ProviderResponse{Status: 200, Headers: map[string]string{"x-radius-credit-pool": "payg"}}); w2 != "" {
		t.Fatalf("second payg warning = %q, want empty", w2)
	}

	// Kimi Coding is subscription-backed even without Radius pool.
	kimiModel := &ai.Model{ID: "kimi-for-coding", ProviderMeta: ai.ProviderMetadata{ProviderID: "kimi-coding", API: ai.APIOpenAICompletions}}
	if got := sess.BillingLabel(kimiModel); got != "(sub)" {
		t.Fatalf("BillingLabel(kimi-coding) = %q, want (sub)", got)
	}

	// Clears PAYG marker when switching to BYOK (empty headers).
	HandleBillingResponse(sess, radiusModel, ai.ProviderResponse{Status: 200, Headers: map[string]string{}})
	if got := sess.BillingLabel(radiusModel); got != "" {
		t.Fatalf("BillingLabel after BYOK = %q, want empty", got)
	}

	// Keeps last Radius response local to its session.
	otherSess := &Session{}
	HandleBillingResponse(sess, radiusModel, ai.ProviderResponse{Status: 200, Headers: map[string]string{"x-radius-credit-pool": "plan"}})
	if got := otherSess.BillingLabel(radiusModel); got != "" {
		t.Fatalf("otherSess.BillingLabel = %q, want empty", got)
	}

	// Forgets previous Radius label after a response from another model, provider, or API.
	for _, other := range []*ai.Model{
		{ID: "other-model", ProviderMeta: radiusModel.ProviderMeta},
		{ID: radiusModel.ID, ProviderMeta: ai.ProviderMetadata{ProviderID: "radius-dev", API: radiusModel.ProviderMeta.API}},
		{ID: radiusModel.ID, ProviderMeta: ai.ProviderMetadata{ProviderID: radiusModel.ProviderMeta.ProviderID, API: ai.APIOpenAIResponses}},
	} {
		HandleBillingResponse(sess, radiusModel, ai.ProviderResponse{Status: 200, Headers: map[string]string{"x-radius-credit-pool": "plan"}})
		if got := sess.BillingLabel(radiusModel); got != "(sub)" {
			t.Fatalf("BillingLabel(plan) = %q, want (sub)", got)
		}
		HandleBillingResponse(sess, other, ai.ProviderResponse{Status: 200, Headers: map[string]string{"x-radius-credit-pool": "plan"}})
		if got := sess.BillingLabel(radiusModel); got != "" {
			t.Fatalf("BillingLabel after other (%s/%s/%s) = %q, want empty", other.ProviderMeta.ProviderID, other.ID, other.ProviderMeta.API, got)
		}
	}

	// Follows overflow and replenishment (502 keeps payg, 200 plan restores sub).
	HandleBillingResponse(sess, radiusModel, ai.ProviderResponse{Status: 200, Headers: map[string]string{"x-radius-credit-pool": "payg"}})
	HandleBillingResponse(sess, radiusModel, ai.ProviderResponse{Status: 502, Headers: map[string]string{}})
	if got := sess.BillingLabel(radiusModel); got != "(payg)" {
		t.Fatalf("BillingLabel after 502 = %q, want (payg)", got)
	}
	HandleBillingResponse(sess, radiusModel, ai.ProviderResponse{Status: 200, Headers: map[string]string{"x-radius-credit-pool": "plan"}})
	if got := sess.BillingLabel(radiusModel); got != "(sub)" {
		t.Fatalf("BillingLabel after replenishment = %q, want (sub)", got)
	}
}

func TestCodemodeDirectCallError(t *testing.T) {
	def := codemode.Definition(codemode.Options{})
	if def.DirectCallError == nil {
		t.Fatal("codemode Definition missing DirectCallError")
	}
	loadout := extension.ToolLoadout{
		Declared: []extension.AgentTool{{Name: "codemode"}, {Name: "read"}},
		Callable: []extension.AgentTool{{Name: "mcp__github__list_issues"}},
	}
	if msg, ok := def.DirectCallError("read", loadout); ok || msg != "" {
		t.Fatalf("declared tool should decline, got (%q, %v)", msg, ok)
	}
	if msg, ok := def.DirectCallError("nonexistent", loadout); ok || msg != "" {
		t.Fatalf("unknown tool should decline, got (%q, %v)", msg, ok)
	}
	msg, ok := def.DirectCallError("mcp__github__list_issues", loadout)
	if !ok || !strings.Contains(msg, "await tools.mcp__github__list_issues(args)") {
		t.Fatalf("callable tool directCallError = (%q, %v)", msg, ok)
	}
}

func TestClientIdentityIncludesCodingAgentClient(t *testing.T) {
	id := getClientIdentity()
	if id == nil || id.Client == nil || *id.Client != "pi-coding-agent" {
		t.Fatalf("getClientIdentity().Client = %v, want pi-coding-agent", id)
	}
}

func TestModelRuntimeDisposeAbortsRefresh(t *testing.T) {
	dir := t.TempDir()
	services, err := CreateAgentSessionServices(CreateAgentSessionServicesOptions{CWD: dir, AgentDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer services.Close()
	rt := services.ModelRuntime()
	done := rt.Dispose()
	<-done
	res := rt.Refresh(context.Background())
	if !res.Aborted {
		t.Fatalf("Refresh after Dispose should return Aborted=true, got %+v", res)
	}
}
