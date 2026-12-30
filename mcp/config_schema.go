package mcp

// Ports packages/mcp/src/config-schema.ts.
//
// The shared `mcpServers` shape as a JSON Schema (pi-schema builders): the source of this package's
// configuration types, and the parts an application composes into a published schema for its own
// config file, as pi does for `mcp.json`.

import (
	"slices"

	"github.com/Pi-in-Go/PiG/schema"
)

const mcpLoopbackURL = `(localhost|127\.0\.0\.1|\[::1\])`

// McpServerBaseProperties are the fields every server entry may have.
var McpServerBaseProperties = schema.Properties{
	schema.Opt("description", schema.Str(schema.Description("What the server offers, in a sentence."))),
	schema.Opt("enabled", schema.Bool(schema.Description("Set to false to keep the entry without connecting."), schema.Default(true))),
	schema.Opt("timeout", schema.Num(schema.ExclusiveMinimum(0), schema.Description("Per-request timeout in seconds."))),
	schema.Opt("protocol", schema.Union(
		[]schema.Schema{
			schema.Lit("auto", schema.Description("initialize, and the stateless revision only for servers that reject it (default).")),
			schema.Lit(StatelessProtocolVersion, schema.Description("Only the stateless revision, also for servers that speak both.")),
		},
		schema.Description("MCP protocol revision to use."),
		schema.Default("auto"),
	)),
}

// McpOAuthProperties are OAuth client settings for servers that do not support dynamic client registration.
var McpOAuthProperties = schema.Properties{
	schema.Opt("clientId", schema.Str(schema.Description(
		"Pre-registered client id. Without it, the application registers a client with the authorization server.",
	))),
	schema.Opt("clientSecret", schema.Str(schema.Description(
		"As configured; the application decides whether it may reference variables.",
	))),
	schema.Opt("callbackPort", schema.Int(
		schema.Minimum(1),
		schema.Maximum(65535),
		schema.Description(
			"Port of the loopback callback server, for clients registered with a fixed redirect URI. Without callbackUrl, the redirect URI is http://127.0.0.1:<port>/callback.",
		),
	)),
	schema.Opt("callbackUrl", schema.Str(
		schema.Pattern(`^http://`+mcpLoopbackURL+`(:[0-9]+)?(/[^?#]*)?$`),
		schema.Description(
			"Redirect URI registered for clientId: an http URI on localhost, 127.0.0.1, or [::1] without query or fragment. Without a port, the callback server listens on callbackPort or a free port, which is added to the URI; when both name a port, they must match.",
		),
	)),
	schema.Opt("scope", schema.Str(schema.Description(
		"Scopes to request, separated by spaces. Default: the scopes the server advertises.",
	))),
	schema.Opt("clientName", schema.Str(
		schema.Pattern(`\S`),
		schema.Description("client_name sent with dynamic client registration. Default: the application's name."),
	)),
	schema.Opt("clientRegistration", schema.Union(
		[]schema.Schema{
			schema.Lit("auto", schema.Description(
				"The application's Client ID Metadata Document when the authorization server supports them for public clients, otherwise dynamic client registration (default).",
			)),
			schema.Lit("dcr", schema.Description("Always dynamic client registration.")),
			schema.Lit("cimd", schema.Description(
				"Always the Client ID Metadata Document; sign-in fails without support. Cannot be combined with clientId or clientName.",
			)),
		},
		schema.Description("How the application identifies itself without clientId."),
	)),
	schema.Opt("authServerMetadataUrl", schema.Str(
		schema.Pattern(`^(https://\S|http://`+mcpLoopbackURL+`([:/]|$))`),
		schema.Description(
			"Authorization server metadata document (RFC 8414 or OpenID Connect discovery) to use instead of discovery through the server, for servers that advertise a wrong authorization server or none. The document is trusted as configured. Must use https, except on loopback hosts.",
		),
	)),
}

// McpOAuthSchema is the closed JSON Schema for OAuth client settings.
var McpOAuthSchema = schema.Obj(
	McpOAuthProperties,
	schema.Description("OAuth client settings for servers that do not support dynamic client registration."),
)

// McpStdioServerProperties are the fields of a server started as a local program that speaks MCP over stdin and stdout.
var McpStdioServerProperties = schema.Properties{
	schema.Opt("type", schema.Lit("stdio")),
	schema.Prop("command", schema.Str(schema.Description("One executable, not a shell command string; its arguments go in args."))),
	schema.Opt("args", schema.Arr(schema.Str(), schema.Description("Arguments passed to command."))),
	schema.Opt("env", schema.Map(schema.Str(), schema.Description(
		"Added to the environment. The application decides whether values may reference variables (${NAME}).",
	))),
	schema.Opt("cwd", schema.Str(schema.Description("The application decides what relative paths resolve against."))),
}

// McpHttpServerProperties are the fields of a server reached over Streamable HTTP.
var McpHttpServerProperties = schema.Properties{
	schema.Opt("type", schema.Union([]schema.Schema{schema.Lit("http"), schema.Lit("streamable-http")})),
	schema.Prop("url", schema.Str(
		schema.Pattern(`^https?://\S`),
		schema.Description("Streamable HTTP endpoint. The legacy SSE transport is not supported."),
	)),
	schema.Opt("headers", schema.Map(schema.Str(), schema.Description(
		"Sent with every request. The application decides whether values may reference variables.",
	))),
	schema.Opt("oauth", McpOAuthSchema),
}

// McpStdioServerSchema is the closed JSON Schema for a stdio MCP server entry.
var McpStdioServerSchema = schema.Obj(
	append(slices.Clone(McpStdioServerProperties), McpServerBaseProperties...),
	schema.Description("A server started as a local program that speaks MCP over stdin and stdout."),
)

// McpHttpServerSchema is the closed JSON Schema for a Streamable HTTP MCP server entry.
var McpHttpServerSchema = schema.Obj(
	append(slices.Clone(McpHttpServerProperties), McpServerBaseProperties...),
	schema.Description("A server reached over Streamable HTTP."),
)

// McpOAuthConfig holds OAuth client settings for servers that do not support dynamic client registration.
type McpOAuthConfig struct {
	ClientID              string `json:"clientId,omitempty"`
	ClientSecret          string `json:"clientSecret,omitempty"`
	CallbackPort          *int   `json:"callbackPort,omitempty"`
	CallbackURL           string `json:"callbackUrl,omitempty"`
	Scope                 string `json:"scope,omitempty"`
	ClientName            string `json:"clientName,omitempty"`
	ClientRegistration    string `json:"clientRegistration,omitempty"`
	AuthServerMetadataURL string `json:"authServerMetadataUrl,omitempty"`
}

// McpStdioServerConfig is a server started as a local program that speaks MCP over stdin and stdout.
type McpStdioServerConfig struct {
	Type    string `json:"type,omitempty"`
	Command string `json:"command"`
	//portlint:allow emptydrop optional MCP stdio config field; omitted when empty
	Args []string `json:"args,omitempty"`
	//portlint:allow emptydrop optional MCP stdio config field; omitted when empty
	Env         map[string]string `json:"env,omitempty"`
	Cwd         string            `json:"cwd,omitempty"`
	Description string            `json:"description,omitempty"`
	Enabled     *bool             `json:"enabled,omitempty"`
	Timeout     *float64          `json:"timeout,omitempty"`
	Protocol    McpProtocolMode   `json:"protocol,omitempty"`
}

// McpHttpServerConfig is a server reached over Streamable HTTP.
type McpHttpServerConfig struct {
	Type string `json:"type,omitempty"`
	URL  string `json:"url"`
	//portlint:allow emptydrop optional MCP http config field; omitted when empty
	Headers     map[string]string `json:"headers,omitempty"`
	OAuth       *McpOAuthConfig   `json:"oauth,omitempty"`
	Description string            `json:"description,omitempty"`
	Enabled     *bool             `json:"enabled,omitempty"`
	Timeout     *float64          `json:"timeout,omitempty"`
	Protocol    McpProtocolMode   `json:"protocol,omitempty"`
}

// McpServerConfig is one entry of the `mcpServers` shape: a stdio or a Streamable HTTP server.
type McpServerConfig interface {
	mcpServerConfig()
}

func (McpStdioServerConfig) mcpServerConfig() {}
func (McpHttpServerConfig) mcpServerConfig()  {}
