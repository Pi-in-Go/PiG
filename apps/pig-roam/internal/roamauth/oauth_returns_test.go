package roamauth

import (
	"context"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

const (
	testOAuthOrigin = "https://pi.example.test:8443"
	testOAuthPath   = "/callback"
)

var testAttemptAuth = OAuthAuthorization{
	State:       "attempt",
	RedirectURL: testOAuthOrigin + testOAuthPath,
}

func oauthReturned(rawQuery string) OAuthReturnRequest {
	return OAuthReturnRequest{
		Origin:   testOAuthOrigin,
		Path:     testOAuthPath,
		RawQuery: rawQuery,
	}
}

// Ports apps/p4/plugins/auth/test/oauth-returns.test.ts.
func TestOAuthReturns(t *testing.T) {
	t.Run("delivers the code and issuer once", func(t *testing.T) {
		returns := NewOAuthReturns()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		wait, err := returns.Expect(ctx, testAttemptAuth)
		if err != nil {
			t.Fatalf("Expect: %v", err)
		}
		res := oauthReturned("state=attempt&code=one%2Btwo&iss=https%3A%2F%2Fissuer.example.test&extension=ignored")
		if got := returns.Receive(res); got != OAuthReturnReceived {
			t.Fatalf("first Receive = %q, want received", got)
		}
		if got := returns.Receive(res); got != OAuthReturnInvalid {
			t.Fatalf("second Receive = %q, want invalid", got)
		}
		got := wait.Wait()
		want := &OAuthReturn{Code: "one+two", State: "attempt", ISS: "https://issuer.example.test"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("Wait = %+v, want %+v", got, want)
		}
	})

	t.Run("uses exact transport origin and pathname and registered state", func(t *testing.T) {
		returns := NewOAuthReturns()
		wait, err := returns.Expect(context.Background(), testAttemptAuth)
		if err != nil {
			t.Fatalf("Expect: %v", err)
		}
		res := oauthReturned("state=attempt&code=once")
		wrongs := []OAuthReturnRequest{
			{Origin: "http://pi.example.test:8443", Path: res.Path, RawQuery: res.RawQuery},
			{Origin: "https://another.example.test:8443", Path: res.Path, RawQuery: res.RawQuery},
			{Origin: "https://pi.example.test", Path: res.Path, RawQuery: res.RawQuery},
			{Origin: res.Origin, Path: "/%63allback", RawQuery: res.RawQuery},
			{Origin: res.Origin, Path: "/callback/", RawQuery: res.RawQuery},
			oauthReturned("state=unknown&code=once"),
		}
		for i, wrong := range wrongs {
			if got := returns.Receive(wrong); got != OAuthReturnInvalid {
				t.Errorf("wrong[%d] = %q, want invalid", i, got)
			}
		}
		if got := returns.Receive(res); got != OAuthReturnReceived {
			t.Fatalf("Receive = %q, want received", got)
		}
		if got := wait.Wait(); !reflect.DeepEqual(got, &OAuthReturn{Code: "once", State: "attempt"}) {
			t.Fatalf("Wait = %+v", got)
		}
	})

	t.Run("does not claim a return with duplicate parameters", func(t *testing.T) {
		returns := NewOAuthReturns()
		wait, err := returns.Expect(context.Background(), testAttemptAuth)
		if err != nil {
			t.Fatalf("Expect: %v", err)
		}
		queries := []string{
			"state=attempt&st%61te=attempt&code=once",
			"state=attempt&code=once&code=once",
			"state=attempt&code=once&iss=one&iss=two",
			"state=attempt&code=once&extension=one&extension=two",
			"state=attempt&error=access_denied&error=access_denied",
			"state=attempt&error=access_denied&error_description=one&error_description=two",
			"state=attempt&error=access_denied&error_uri=/one&error_uri=/two",
		}
		for _, q := range queries {
			if got := returns.Receive(oauthReturned(q)); got != OAuthReturnInvalid {
				t.Errorf("%q = %q, want invalid", q, got)
			}
		}
		if got := returns.Receive(oauthReturned("state=attempt&code=once")); got != OAuthReturnReceived {
			t.Fatalf("Receive = %q, want received", got)
		}
		if got := wait.Wait(); !reflect.DeepEqual(got, &OAuthReturn{Code: "once", State: "attempt"}) {
			t.Fatalf("Wait = %+v", got)
		}
	})

	t.Run("does not claim a malformed success or error", func(t *testing.T) {
		returns := NewOAuthReturns()
		wait, err := returns.Expect(context.Background(), testAttemptAuth)
		if err != nil {
			t.Fatalf("Expect: %v", err)
		}
		queries := []string{
			"code=once",
			"state=&code=once",
			"state=attempt",
			"state=attempt&code=",
			"state=attempt&code=once&iss=",
			"state=attempt&error=",
			"state=attempt&error=%20",
			"state=attempt&error=%00",
			"state=attempt&code=once&error=access_denied",
			"state=attempt&code=once&error_description=Denied",
			"state=attempt&code=once&error_uri=/help",
			"state=attempt&error=access_denied&error_description=",
			"state=attempt&error=access_denied&error_description=%0A",
			"state=attempt&error=access_denied&error_uri=",
			"state=attempt&error=access_denied&error_uri=not%20a%20URI",
		}
		for _, q := range queries {
			if got := returns.Receive(oauthReturned(q)); got != OAuthReturnInvalid {
				t.Errorf("%q = %q, want invalid", q, got)
			}
		}
		// Also reject invalid percent-encoding and pre-populated url.Values with duplicates.
		if got := returns.Receive(oauthReturned("state=attempt&code=%ZZ")); got != OAuthReturnInvalid {
			t.Errorf("invalid escape = %q, want invalid", got)
		}
		if got := returns.Receive(OAuthReturnRequest{
			Origin: testOAuthOrigin,
			Path:   testOAuthPath,
			Query:  url.Values{"state": {"attempt"}, "code": {"a", "b"}},
		}); got != OAuthReturnInvalid {
			t.Errorf("duplicate url.Values = %q, want invalid", got)
		}

		if got := returns.Receive(oauthReturned("state=attempt&code=once")); got != OAuthReturnReceived {
			t.Fatalf("Receive = %q, want received", got)
		}
		if got := wait.Wait(); !reflect.DeepEqual(got, &OAuthReturn{Code: "once", State: "attempt"}) {
			t.Fatalf("Wait = %+v", got)
		}
	})

	t.Run("claims a valid denial once without passing on provider text", func(t *testing.T) {
		returns := NewOAuthReturns()
		wait, err := returns.Expect(context.Background(), testAttemptAuth)
		if err != nil {
			t.Fatalf("Expect: %v", err)
		}
		res := oauthReturned("state=attempt&error=access_denied&error_description=Not+approved&error_uri=/help")
		if got := returns.Receive(res); got != OAuthReturnDenied {
			t.Fatalf("Receive = %q, want denied", got)
		}
		if got := returns.Receive(res); got != OAuthReturnInvalid {
			t.Fatalf("second Receive = %q, want invalid", got)
		}
		if got := returns.Receive(oauthReturned("state=attempt&code=once")); got != OAuthReturnInvalid {
			t.Fatalf("third Receive = %q, want invalid", got)
		}
		if got := wait.Wait(); got != nil {
			t.Fatalf("Wait = %+v, want nil", got)
		}
	})

	t.Run("rejects registration of a state already pending without replacing its wait", func(t *testing.T) {
		returns := NewOAuthReturns()
		wait, err := returns.Expect(context.Background(), testAttemptAuth)
		if err != nil {
			t.Fatalf("Expect: %v", err)
		}
		if _, err := returns.Expect(context.Background(), testAttemptAuth); err == nil || !strings.Contains(err.Error(), "already pending") {
			t.Fatalf("duplicate Expect err = %v, want already pending", err)
		}
		if got := returns.Receive(oauthReturned("state=attempt&code=once")); got != OAuthReturnReceived {
			t.Fatalf("Receive = %q, want received", got)
		}
		if got := wait.Wait(); !reflect.DeepEqual(got, &OAuthReturn{Code: "once", State: "attempt"}) {
			t.Fatalf("Wait = %+v", got)
		}
	})

	t.Run("rejects redirect URL without origin", func(t *testing.T) {
		returns := NewOAuthReturns()
		if _, err := returns.Expect(context.Background(), OAuthAuthorization{State: "s", RedirectURL: "about:blank"}); err == nil {
			t.Fatal("expected error for about:blank")
		}
	})

	t.Run("closes only the handle own wait even after entry removed", func(t *testing.T) {
		returns := NewOAuthReturns()
		old, err := returns.Expect(context.Background(), testAttemptAuth)
		if err != nil {
			t.Fatalf("Expect old: %v", err)
		}
		old.Close()
		if got := old.Wait(); got != nil {
			t.Fatalf("old.Wait = %+v, want nil", got)
		}
		if got := returns.Receive(oauthReturned("state=attempt&code=once")); got != OAuthReturnInvalid {
			t.Fatalf("Receive = %q, want invalid", got)
		}
		next, err := returns.Expect(context.Background(), testAttemptAuth)
		if err != nil {
			t.Fatalf("Expect next: %v", err)
		}
		old.Close()
		if got := returns.Receive(oauthReturned("state=attempt&code=once")); got != OAuthReturnReceived {
			t.Fatalf("Receive = %q, want received", got)
		}
		if got := next.Wait(); !reflect.DeepEqual(got, &OAuthReturn{Code: "once", State: "attempt"}) {
			t.Fatalf("next.Wait = %+v", got)
		}
	})

	t.Run("aborts a pending wait and refuses return as soon as context cancels", func(t *testing.T) {
		returns := NewOAuthReturns()
		ctx, cancel := context.WithCancel(context.Background())
		wait, err := returns.Expect(ctx, testAttemptAuth)
		if err != nil {
			t.Fatalf("Expect: %v", err)
		}
		cancel()
		if got := wait.Wait(); got != nil {
			t.Fatalf("Wait = %+v, want nil", got)
		}
		if got := returns.Receive(oauthReturned("state=attempt&code=once")); got != OAuthReturnInvalid {
			t.Fatalf("Receive = %q, want invalid", got)
		}
	})

	t.Run("does not register an already-aborted wait", func(t *testing.T) {
		returns := NewOAuthReturns()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		wait, err := returns.Expect(ctx, testAttemptAuth)
		if err != nil {
			t.Fatalf("Expect: %v", err)
		}
		if got := wait.Wait(); got != nil {
			t.Fatalf("Wait = %+v, want nil", got)
		}
		if got := returns.Receive(oauthReturned("state=attempt&code=once")); got != OAuthReturnInvalid {
			t.Fatalf("Receive = %q, want invalid", got)
		}
		wait.Close()
	})

	t.Run("keeps each receiver pending state private to its facet", func(t *testing.T) {
		returns := NewOAuthReturns()
		wait, err := returns.Expect(context.Background(), testAttemptAuth)
		if err != nil {
			t.Fatalf("Expect: %v", err)
		}
		if got := NewOAuthReturns().Receive(oauthReturned("state=attempt&code=once")); got != OAuthReturnInvalid {
			t.Fatalf("other Receive = %q, want invalid", got)
		}
		if got := returns.Receive(oauthReturned("state=attempt&code=once")); got != OAuthReturnReceived {
			t.Fatalf("Receive = %q, want received", got)
		}
		if got := wait.Wait(); !reflect.DeepEqual(got, &OAuthReturn{Code: "once", State: "attempt"}) {
			t.Fatalf("Wait = %+v", got)
		}
	})

	t.Run("ComposeOAuthReturnReceiver keeps first and reports duplicate", func(t *testing.T) {
		r1 := NewOAuthReturns()
		r2 := NewOAuthReturns()
		var conflicts []registries.RegistryConflict
		got, err := ComposeOAuthReturnReceiver(
			registries.RegistryTable[OAuthReturnHandler]{
				{Plugin: "pi.auth", Value: r1},
				{Plugin: "other", Value: r2},
			},
			registries.ComposeContext{Report: func(c registries.RegistryConflict) { conflicts = append(conflicts, c) }},
		)
		if err != nil {
			t.Fatalf("ComposeOAuthReturnReceiver: %v", err)
		}
		if got != r1 {
			t.Fatalf("got = %v, want r1", got)
		}
		if len(conflicts) != 1 || len(conflicts[0].Plugins) != 2 {
			t.Fatalf("conflicts = %+v, want 1 conflict with 2 plugins", conflicts)
		}
	})
}
