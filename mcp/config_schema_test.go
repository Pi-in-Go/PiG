package mcp_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/Pi-in-Go/PiG/mcp"
	"github.com/Pi-in-Go/PiG/schema"
)

func compileSchema(t *testing.T, s schema.Schema) *schema.Validator {
	t.Helper()
	v, err := schema.Compile(s, schema.CompileOptions{})
	if err != nil {
		t.Fatalf("schema.Compile failed: %v", err)
	}
	return v
}

func decodeJSON(t *testing.T, raw string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		t.Fatalf("json.Unmarshal(%q): %v", raw, err)
	}
	return v
}

func checkJSON(t *testing.T, v *schema.Validator, raw string) (bool, []schema.ValidationError) {
	t.Helper()
	val := decodeJSON(t, raw)
	ok, err := v.Check(val)
	if err != nil {
		t.Fatalf("v.Check(%s): %v", raw, err)
	}
	if ok {
		return true, nil
	}
	errs, err := v.Errors(val)
	if err != nil {
		t.Fatalf("v.Errors(%s): %v", raw, err)
	}
	return false, errs
}

func TestMcpOAuthSchemaValidation(t *testing.T) {
	v := compileSchema(t, mcp.McpOAuthSchema)

	valid := []string{
		`{}`,
		`{"clientId":"cid","clientSecret":"sec","callbackPort":8080,"callbackUrl":"http://127.0.0.1:8080/callback","scope":"read write","clientName":"pi","clientRegistration":"auto","authServerMetadataUrl":"https://auth.example.com/.well-known/oauth-authorization-server"}`,
		`{"callbackUrl":"http://localhost/cb","clientRegistration":"dcr","authServerMetadataUrl":"http://[::1]:9000/meta"}`,
		`{"clientRegistration":"cimd"}`,
	}
	for _, raw := range valid {
		if ok, errs := checkJSON(t, v, raw); !ok {
			t.Fatalf("McpOAuthSchema rejected valid %s: %+v", raw, errs)
		}
	}

	invalid := []string{
		`{"callbackPort":0}`,
		`{"callbackPort":65536}`,
		`{"callbackPort":8080.5}`,
		`{"callbackUrl":"https://127.0.0.1:8080/callback"}`,
		`{"callbackUrl":"http://example.com/callback"}`,
		`{"callbackUrl":"http://localhost/cb?foo=1"}`,
		`{"clientName":"   "}`,
		`{"clientRegistration":"invalid"}`,
		`{"authServerMetadataUrl":"http://example.com/.well-known"}`,
		`{"unknownField":true}`,
	}
	for _, raw := range invalid {
		if ok, _ := checkJSON(t, v, raw); ok {
			t.Fatalf("McpOAuthSchema accepted invalid %s", raw)
		}
	}
}

func TestMcpStdioServerSchemaValidation(t *testing.T) {
	v := compileSchema(t, mcp.McpStdioServerSchema)

	valid := []string{
		`{"command":"node"}`,
		`{"type":"stdio","command":"npx","args":["-y","server"],"env":{"A":"1"},"cwd":"/tmp","description":"Files","enabled":false,"timeout":30,"protocol":"auto"}`,
		`{"command":"server","protocol":"2026-07-28"}`,
	}
	for _, raw := range valid {
		if ok, errs := checkJSON(t, v, raw); !ok {
			t.Fatalf("McpStdioServerSchema rejected valid %s: %+v", raw, errs)
		}
	}

	invalid := []string{
		`{}`,
		`{"type":"http","command":"node"}`,
		`{"command":"node","timeout":0}`,
		`{"command":"node","timeout":-5}`,
		`{"command":"node","protocol":"2025-11-25"}`,
		`{"command":"node","extra":1}`,
	}
	for _, raw := range invalid {
		if ok, _ := checkJSON(t, v, raw); ok {
			t.Fatalf("McpStdioServerSchema accepted invalid %s", raw)
		}
	}
}

func TestMcpHttpServerSchemaValidation(t *testing.T) {
	v := compileSchema(t, mcp.McpHttpServerSchema)

	valid := []string{
		`{"url":"https://mcp.example.com"}`,
		`{"type":"http","url":"http://127.0.0.1:8080/mcp","headers":{"X-Key":"val"},"oauth":{"clientId":"abc"},"description":"Docs","enabled":true,"timeout":12.5,"protocol":"2026-07-28"}`,
		`{"type":"streamable-http","url":"https://mcp.example.com/v1","protocol":"auto"}`,
	}
	for _, raw := range valid {
		if ok, errs := checkJSON(t, v, raw); !ok {
			t.Fatalf("McpHttpServerSchema rejected valid %s: %+v", raw, errs)
		}
	}

	invalid := []string{
		`{}`,
		`{"url":"ftp://example.com"}`,
		`{"type":"stdio","url":"https://mcp.example.com"}`,
		`{"url":"https://mcp.example.com","oauth":{"callbackPort":0}}`,
		`{"url":"https://mcp.example.com","unknown":1}`,
	}
	for _, raw := range invalid {
		if ok, _ := checkJSON(t, v, raw); ok {
			t.Fatalf("McpHttpServerSchema accepted invalid %s", raw)
		}
	}
}

func TestMcpServerPropertyMapsCompose(t *testing.T) {
	// Applications spread the exported property maps into their own schemas with custom fields.
	extended := schema.Obj(append(
		append(slices.Clone(mcp.McpHttpServerProperties), mcp.McpServerBaseProperties...),
		schema.Opt("customTag", schema.Str()),
	))
	v := compileSchema(t, extended)
	if ok, errs := checkJSON(t, v, `{"url":"https://mcp.example.com","customTag":"team-a","enabled":true}`); !ok {
		t.Fatalf("extended schema rejected valid entry: %+v", errs)
	}
	if len(mcp.McpServerBaseProperties) != 4 || len(mcp.McpOAuthProperties) != 8 || len(mcp.McpStdioServerProperties) != 5 || len(mcp.McpHttpServerProperties) != 4 {
		t.Fatalf("unexpected property map lengths: base=%d oauth=%d stdio=%d http=%d",
			len(mcp.McpServerBaseProperties), len(mcp.McpOAuthProperties), len(mcp.McpStdioServerProperties), len(mcp.McpHttpServerProperties))
	}
}

func TestMcpServerConfigTypesAndUnion(t *testing.T) {
	enabled := true
	timeout := 15.0
	port := 8080

	var stdio mcp.McpServerConfig = mcp.McpStdioServerConfig{
		Type:        "stdio",
		Command:     "node",
		Args:        []string{"server.js"},
		Env:         map[string]string{"NODE_ENV": "test"},
		Cwd:         "/tmp",
		Description: "local",
		Enabled:     &enabled,
		Timeout:     &timeout,
		Protocol:    mcp.McpProtocolModeAuto,
	}
	var httpCfg mcp.McpServerConfig = mcp.McpHttpServerConfig{
		Type:    "streamable-http",
		URL:     "https://mcp.example.com",
		Headers: map[string]string{"Authorization": "Bearer tok"},
		OAuth: &mcp.McpOAuthConfig{
			ClientID:              "cid",
			CallbackPort:          &port,
			CallbackURL:           "http://127.0.0.1:8080/callback",
			ClientRegistration:    "auto",
			AuthServerMetadataURL: "https://auth.example.com/meta",
		},
		Protocol: mcp.McpProtocolModeStateless,
	}

	rawStdio, err := json.Marshal(stdio)
	if err != nil {
		t.Fatal(err)
	}
	if ok, errs := checkJSON(t, compileSchema(t, mcp.McpStdioServerSchema), string(rawStdio)); !ok {
		t.Fatalf("marshaled McpStdioServerConfig did not match McpStdioServerSchema: %s (%+v)", rawStdio, errs)
	}

	rawHTTP, err := json.Marshal(httpCfg)
	if err != nil {
		t.Fatal(err)
	}
	if ok, errs := checkJSON(t, compileSchema(t, mcp.McpHttpServerSchema), string(rawHTTP)); !ok {
		t.Fatalf("marshaled McpHttpServerConfig did not match McpHttpServerSchema: %s (%+v)", rawHTTP, errs)
	}
}
