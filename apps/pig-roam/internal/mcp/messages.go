package mcp

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// Messages holds the mcp plugin's English message catalog (`pi.mcp`).
// Upstream: apps/p4/plugins/mcp/messages.ts:8-85.
var Messages = mustDefineMessages()

func mustDefineMessages() *surfaces.Messages {
	m, err := surfaces.DefineMessages(
		PluginName,
		surfaces.LocaleCatalog{
			Locale: "en",
			Catalog: surfaces.Catalog{
				"plugin":             "MCP servers",
				"kindTitle":          "MCP server",
				"tickRead":           "See its status and tools",
				"tickUse":            "Use its tools",
				"tickEdit":           "Change and reconnect it",
				"connectsThrough":    "Connects through",
				"http":               "Web address",
				"stdio":              "Program on This device",
				"url":                "Address",
				"urlPlaceholder":     "https://example.com/mcp",
				"command":            "Command",
				"commandPlaceholder": "npx -y @modelcontextprotocol/server-everything",
				"folder":             "Folder",
				"folderPlaceholder":  "Home folder",
				"stdioLine":          "PiG Roam starts the program on This device, as the account PiG Roam runs as, and talks to it over its input and output.",
				"missingUrl":         "Enter the server's address (http:// or https://).",
				"missingCommand":     "Enter the command that starts the server.",
				"badFolder":          "Enter a full folder path, such as /work or C:\\work.",
				"save":               "Save",
				"reconnect":          "Reconnect",
				"tools":              "Tools",
				"noTools":            "The server offers no tools.",
				"connecting":         "Connecting…",
				"connected":          "Connected",
				"connectedTools": surfaces.MessageFunc(func(_ *surfaces.Language, params ...any) (string, error) {
					if len(params) == 0 {
						return "", fmt.Errorf("connectedTools requires count")
					}
					count := fmt.Sprint(params[0])
					if count == "1" {
						return "Connected · 1 tool", nil
					}
					return fmt.Sprintf("Connected · %s tools", count), nil
				}),
				"signIn":      "Needs you to sign in",
				"failed":      "Can't connect",
				"retrying":    "PiG Roam tries again in a moment.",
				"details":     "Details",
				"copied":      "Copied",
				"unreachable": "The server can't be reached. Check the address, and that the server is running.",
				"httpStatus": surfaces.MessageFunc(func(_ *surfaces.Language, params ...any) (string, error) {
					if len(params) == 0 {
						return "", fmt.Errorf("httpStatus requires status")
					}
					return fmt.Sprintf("The server answered HTTP %v. Check the address.", params[0]), nil
				}),
				"notMcp":            "The server didn't answer as an MCP server.",
				"serverError":       "The server answered with an error.",
				"noProgram":         "The program wasn't found. Check the command, and the folder if you gave one.",
				"exited":            "The program ended before it answered.",
				"closed":            "The server ended the connection.",
				"timedOut":          "The server didn't answer in time.",
				"connectFailed":     "PiG Roam couldn't connect to the server.",
				"signInNeeded":      "The server asks you to sign in.",
				"signInAgainNeeded": "The server needs you to sign in again.",
				"signInBrowser":     "Sign in in the browser",
				"signInLoopback":    "Use a local return address instead",
				"signInStartFailed": "PiG Roam couldn't start signing in. Try again or use a local return address.",
				"signInAction":      "Sign in",
				"signInAgainAction": "Sign in again",
				"signOut":           "Sign out",
				"addressChanged":    "The server's address changed while you were signing in. Sign in again.",
				"stdioNeedsDevice":  "Only people who may use This device can run a program on it.",
				"notConnected":      "The server isn't connected.",
				"sourceFixed":       "This server's address and how PiG Roam signs in to it come from another part of PiG Roam, and can't be changed here.",
				"sourceGoneLabel":   "an account no longer here",
				"sourceGoneProblem": "The account PiG Roam signs in to this server with is no longer in PiG Roam.",
				"signedInThrough": surfaces.MessageFunc(func(_ *surfaces.Language, params ...any) (string, error) {
					if len(params) == 0 {
						return "", fmt.Errorf("signedInThrough requires label")
					}
					return fmt.Sprintf("Signed in through %v", params[0]), nil
				}),
				"filesTitle":    "mcp.json",
				"filesTickRead": "See which files' servers run",
				"filesTickEdit": "Change which files' servers run",
				"filesNote":     "Runs the MCP servers of mcp.json files where the agents work, as programs on the session's machine.",
				"machineFile":   "The machine's file (~/.pig-roam/mcp.json)",
				"projectFile":   "The project's file (.pi/mcp.json)",
				"filesHidden":   "Disabled here: no mcp.json servers run here and below.",
				"noMachine":     "The agents can't work on this machine here, so its program can't start.",
				"filesReading":  "Reading…",
				"filesStopped":  "The session isn't running: its mcp.json servers start with it.",
				"filesNone":     "No mcp.json servers run here.",
				"filesOther":    "A nearer mcp.json setting applies in this session.",
				"notLoaded":     "Not loaded",
				"fileOff": surfaces.MessageFunc(func(_ *surfaces.Language, params ...any) (string, error) {
					if len(params) == 0 {
						return "", fmt.Errorf("fileOff requires path")
					}
					return fmt.Sprintf("%v is there but isn't read here: its switch is off.", params[0]), nil
				}),
				"projectFileOff": surfaces.MessageFunc(func(_ *surfaces.Language, params ...any) (string, error) {
					if len(params) == 0 {
						return "", fmt.Errorf("projectFileOff requires path")
					}
					return fmt.Sprintf(`%v is there but isn't read here: turn on "The project's file" above (Override here on the project first).`, params[0]), nil
				}),
				"filesNoMachine": "The agents can't work on the session's machine, so no mcp.json servers run.",
			},
		},
	)
	if err != nil {
		panic(fmt.Sprintf("mcp: define messages: %v", err))
	}
	return m
}

// Message builds a contracts.MessageData in the `pi.mcp` namespace.
func Message(key string, params ...any) contracts.MessageData {
	if params == nil {
		params = []any{}
	}
	return contracts.MessageData{
		Namespace: PluginName,
		Key:       key,
		Params:    params,
	}
}

// FormatMessage renders msg in the English catalog (or returns msg.Key if not found).
func FormatMessage(msg contracts.MessageData) string {
	return Messages.Render(msg)
}
