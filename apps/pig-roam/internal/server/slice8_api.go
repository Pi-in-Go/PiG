package server

import (
	"context"
	"net/http"
	goruntime "runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/environments"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/hostbridge"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/p4api"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/p4backup"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/p4core"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/p4harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/p4providers"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/p4secrets"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/p4sessions"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/p4signin"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/p4things"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/subagents"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/transcript"
	"github.com/Pi-in-Go/PiG/durable"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
)

const maxSlice8BodyBytes = 64 * 1024

// metadataSubagentHost is a read-only SubagentHost adapter used for safe status
// metadata inspection without spawning live child conversations or reading host state.
type metadataSubagentHost struct{}

func (metadataSubagentHost) TopLevel(_ context.Context, _ durable.ToolExecutionApi) (bool, error) {
	return true, nil
}

func (metadataSubagentHost) ResolvePlace(_ context.Context, _ any, _ any, current *harness.Location) (*harness.Location, error) {
	return current, nil
}

func (metadataSubagentHost) StopConversation(_ context.Context, _ subagents.OpenHarness, _ harness.ConversationKey) error {
	return nil
}

func (metadataSubagentHost) ReportError(_ context.Context, _ string, _ error) {}

func (metadataSubagentHost) EmitEvent(_ context.Context, _ subagents.SubagentStreamEvent) {}

var _ subagents.SubagentHost = metadataSubagentHost{}

// handleP4ThingsSummary serves GET /api/p4/things/summary (AudienceSignedIn).
// Wires internal/p4things rungs, labels, places, and page metadata.
func (s *Server) handleP4ThingsSummary(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	rungs := make([]map[string]any, 0, len(p4things.Rungs))
	for _, rg := range p4things.Rungs {
		rungs = append(rungs, map[string]any{
			"rung":  rg,
			"word":  p4things.RungWord[rg],
			"valid": rg.Valid(),
		})
	}
	sampleLabel := p4things.Labelled("Workspace", "workspace")
	if rawName := strings.TrimSpace(r.URL.Query().Get("label")); rawName != "" {
		sampleLabel = p4things.Labelled(rawName, strings.ToLower(rawName))
	}
	kinds := []string{"pi.things.workspace", "pi.sessions.session"}
	if rawKinds := strings.TrimSpace(r.URL.Query().Get("kinds")); rawKinds != "" {
		parts := strings.Split(rawKinds, ",")
		filtered := make([]string, 0, len(parts))
		for _, part := range parts {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				filtered = append(filtered, trimmed)
			}
		}
		if len(filtered) > 0 {
			kinds = filtered
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"plugin":              p4things.PluginName,
		"rungs":               rungs,
		"manageCount":         len(p4things.EveryManage),
		"pageMessageCount":    len(p4things.PageMessageCatalog),
		"defaultListPageSize": p4things.DefaultListPageSize,
		"readAllPageSize":     p4things.ReadAllPageSize,
		"thingPlaceContract":  p4things.ThingPlaceContractName,
		"thingPagesRegistry":  p4things.ThingPagesRegistryName,
		"sampleLabel":         sampleLabel,
		"formattedKinds":      p4things.FormatRolePlacesKinds(kinds),
	})
}

// handleP4APIV1Info serves GET /api/p4/api-v1/info (AudienceSignedIn).
// Wires internal/p4api shared agent names, control, IDs, routes, and viewport helpers.
func (s *Server) handleP4APIV1Info(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	q := r.URL.Query()
	width := 1024
	if rawW := strings.TrimSpace(q.Get("width")); rawW != "" {
		n, err := strconv.Atoi(rawW)
		if err != nil || n < 0 || n > 16384 {
			writeJSONError(w, http.StatusBadRequest, "invalid width")
			return
		}
		width = n
	}
	viewID := strings.TrimSpace(q.Get("view"))
	if viewID == "" {
		viewID = "things.what"
	}
	folder := strings.TrimSpace(q.Get("folder"))
	if folder == "" {
		folder = "/workspace"
	}
	kindName := strings.TrimSpace(q.Get("kind"))
	if kindName == "" {
		kindName = "pi.things.workspace"
	}
	verb := strings.TrimSpace(q.Get("verb"))
	if verb == "" {
		verb = "open"
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"apiName":              p4api.APIName,
		"apiVersion":           p4api.APIVersion,
		"agentKind":            p4api.AgentKind(kindName),
		"agentTool":            p4api.AgentTool(kindName, verb),
		"builtInProviderCount": len(p4api.BuiltInProviderIDs),
		"narrowViewportQuery":  p4api.NarrowViewportQuery,
		"isNarrowViewport":     p4api.IsNarrowViewport(width),
		"viewIDValid":          p4api.IsValidViewID(viewID),
		"folderPathValid":      p4api.IsValidFolderPath(folder),
		"homePath":             p4api.HomePath(nil, nil),
		"piMarkCellCount":      len(p4api.PiMarkCells),
		"invitePath":           p4api.InvitePath,
		"signOutPath":          p4api.SignOutPath,
	})
}

// handleP4CoreDaemons serves GET /api/p4/core/daemons (AudienceOwner).
// Wires internal/p4core app, daemons, installable specs, and markdown engines metadata
// without reading real host $HOME or leaking environment secrets.
func (s *Server) handleP4CoreDaemons(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sys, sysOK := p4core.SystemOfGo(goruntime.GOOS, goruntime.GOARCH)
	var daemonsResolved *p4core.PiEnvDaemons
	if sysOK {
		daemonsResolved, _ = p4core.DaemonsOf(p4core.DaemonPlaces{System: &sys})
	}
	installablePaths := make([]string, 0, len(p4core.InstallableFileSpecs))
	for _, spec := range p4core.InstallableFileSpecs {
		installablePaths = append(installablePaths, spec.Path)
	}
	diagramSources := make([]string, 0, len(p4core.DiagramSources))
	for src := range p4core.DiagramSources {
		diagramSources = append(diagramSources, src)
	}
	sort.Strings(diagramSources)

	writeJSON(w, http.StatusOK, map[string]any{
		"api":               p4core.API,
		"systemSupported":   sysOK,
		"system":            sys,
		"localDaemonFound":  daemonsResolved != nil && daemonsResolved.Local != "",
		"installableCount":  len(p4core.InstallableFileSpecs),
		"installablePaths":  installablePaths,
		"diagramSources":    diagramSources,
		"codingTools":       p4core.CodingTools,
		"serverModuleCount": len(p4core.ServerModules),
		"workerModuleCount": len(p4core.WorkerModules),
		"plugins": map[string]any{
			"runner":           p4core.RunnerPluginName,
			"notes":            p4core.NotesPluginName,
			"tools":            p4core.ToolsPluginName,
			"page":             p4core.PagePluginName,
			"notesMessages":    len(p4core.NotesMessageKeys),
			"toolsMessages":    len(p4core.ToolsMessageKeys),
			"pageMessages":     len(p4core.PageMessageKeys),
			"codingToolsKind":  p4core.CodingToolsKindName,
			"baseRecordMs":     p4core.BaseRecordMS,
			"forcedExitMs":     p4core.ForcedExitMS,
			"codemodeWorkerJs": p4core.CodemodeWorkerFile,
		},
	})
}

// handleP4HarnessTools serves GET /api/p4/harness/tools (AudienceOwner).
// Wires internal/p4harness ToolNames, AllowedTools, ReplyTool, and thing-harness metadata.
func (s *Server) handleP4HarnessTools(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	q := r.URL.Query()
	reg := durableharness.CreateRegistry()
	cmExt := &durable.Extension{
		Name: "p4.codemode",
		Tools: []*durable.ToolRegistration{
			{ToolSchema: ai.ToolSchema{Name: "codemode"}},
		},
	}
	subExt := &durable.Extension{
		Name: "pi.subagents",
		Tools: []*durable.ToolRegistration{
			{ToolSchema: ai.ToolSchema{Name: p4harness.SubagentTool}},
		},
	}
	codingExt := &durable.Extension{
		Name: "p4.tools",
		Tools: []*durable.ToolRegistration{
			{ToolSchema: ai.ToolSchema{Name: "read"}},
			{ToolSchema: ai.ToolSchema{Name: "write"}},
			{ToolSchema: ai.ToolSchema{Name: "edit"}},
			{ToolSchema: ai.ToolSchema{Name: "bash"}},
		},
	}
	replyExt := p4harness.ReplyExtension("1", map[string]any{"type": "object"})
	_ = reg.Install(cmExt)
	_ = reg.Install(subExt)
	_ = reg.Install(codingExt)
	_ = reg.Install(p4harness.RepliesExtension())
	_ = reg.Install(replyExt)
	snap := reg.Snapshot()

	var allowlist p4harness.ToolsAllowlist
	if rawAllow, present := q["allow"]; present {
		allowlist = []string{}
		for _, entry := range rawAllow {
			for _, part := range strings.Split(entry, ",") {
				if trimmed := strings.TrimSpace(part); trimmed != "" {
					allowlist = append(allowlist, trimmed)
				}
			}
		}
	}
	allowedRes := p4harness.AllowedTools(allowlist, snap, cmExt)
	grantedNames := make([]string, 0, len(allowedRes.Tools))
	for _, tr := range allowedRes.Tools {
		grantedNames = append(grantedNames, tr.ToolSchema.Name)
	}

	checkTool := strings.TrimSpace(q.Get("checkTool"))
	if checkTool == "" {
		checkTool = "read"
	}
	refusal := p4harness.ToolNameRefusal(
		p4harness.NamedTool{Name: checkTool},
		p4harness.ToolNaming{Kind: p4harness.ToolNamingFree},
	)

	writeJSON(w, http.StatusOK, map[string]any{
		"plugin":               p4harness.PluginName,
		"replyTool":            p4harness.ReplyTool,
		"subagentTool":         p4harness.SubagentTool,
		"openTool":             p4harness.OpenToolName,
		"removeTool":           p4harness.RemoveToolName,
		"renameTool":           p4harness.RenameToolName,
		"workspaceTools":       p4harness.WorkspaceTools,
		"thingPartsRegistry":   p4harness.ThingHarnessParts.Name,
		"ifacePartsRegistry":   p4harness.InterfaceHarnessParts.Name,
		"kindToolsRegistry":    p4harness.KindTools.Name,
		"messageCount":         len(p4harness.EnglishCatalog),
		"allowedCleared":       allowedRes.Cleared,
		"allowedCodemode":      allowedRes.Codemode,
		"allowedToolNames":     grantedNames,
		"checkedTool":          checkTool,
		"checkedToolRefusal":   refusal,
		"replyExtensionActive": p4harness.IsReplyExtension(replyExt.Name),
		"cliExtensions":        s.cliExtensionDiagnostics(),
	})
}

// handleP4SessionsNaming serves GET and POST /api/p4/sessions/naming (AudienceOwner, guardMutation on POST).
// Wires internal/p4sessions FirstMessageName/NameFrom, time-ago, and status MarkOf.
func (s *Server) handleP4SessionsNaming(w http.ResponseWriter, r *http.Request) {
	nowMs := p4sessions.EpochMs(time.Now().UnixMilli())
	switch r.Method {
	case http.MethodGet:
		q := r.URL.Query()
		said := q.Get("said")
		if said == "" {
			said = "Inspect   project\tstructure\nand summarize"
		}
		attention := strings.TrimSpace(q.Get("attention"))
		locale := strings.TrimSpace(q.Get("locale"))
		if locale == "" {
			locale = "en"
		}
		ageMs := int64(5 * p4sessions.MinuteMs)
		if rawAge := strings.TrimSpace(q.Get("ageMs")); rawAge != "" {
			n, err := strconv.ParseInt(rawAge, 10, 64)
			if err != nil || n < 0 {
				writeJSONError(w, http.StatusBadRequest, "invalid ageMs")
				return
			}
			ageMs = n
		}
		timeAgo, hasTime := p4sessions.FormatTimeAgo(nowMs-p4sessions.EpochMs(ageMs), nowMs, locale)
		status := p4sessions.MarkOf(p4sessions.RowStatus{Attention: attention})
		writeJSON(w, http.StatusOK, map[string]any{
			"plugin":         p4sessions.PluginName,
			"name":           p4sessions.NameFrom(said),
			"maxLength":      p4sessions.FirstMessageNameMax,
			"namingPageSize": p4sessions.NamingPageSize,
			"herePageSize":   p4sessions.HerePageSize,
			"status":         status,
			"timeAgo":        timeAgo,
			"hasTimeAgo":     hasTime,
			"locale":         locale,
		})
	case http.MethodPost:
		var req struct {
			Said       string `json:"said"`
			Attention  string `json:"attention,omitempty"`
			ReadAt     *int64 `json:"readAt,omitempty"`
			AnsweredAt *int64 `json:"answeredAt,omitempty"`
			AgeMs      *int64 `json:"ageMs,omitempty"`
			Locale     string `json:"locale,omitempty"`
		}
		if status, msg := decodeLimitedJSON(r, maxSlice8BodyBytes, &req); status != 0 {
			writeJSONError(w, status, msg)
			return
		}
		if strings.TrimSpace(req.Said) == "" {
			writeJSONError(w, http.StatusBadRequest, "said is required")
			return
		}
		locale := strings.TrimSpace(req.Locale)
		if locale == "" {
			locale = "en"
		}
		row := p4sessions.RowStatus{Attention: strings.TrimSpace(req.Attention)}
		if req.ReadAt != nil {
			row.Marks = map[string]any{p4sessions.ReadAtMarkName: *req.ReadAt}
		}
		if req.AnsweredAt != nil {
			row.Summary = map[string]any{"answeredAt": *req.AnsweredAt}
		}
		var timeAgo string
		var hasTime bool
		if req.AgeMs != nil {
			if *req.AgeMs < 0 {
				writeJSONError(w, http.StatusBadRequest, "ageMs must be non-negative")
				return
			}
			timeAgo, hasTime = p4sessions.FormatTimeAgo(nowMs-p4sessions.EpochMs(*req.AgeMs), nowMs, locale)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"plugin":     p4sessions.PluginName,
			"name":       p4sessions.NameFrom(req.Said),
			"maxLength":  p4sessions.FirstMessageNameMax,
			"status":     p4sessions.MarkOf(row),
			"timeAgo":    timeAgo,
			"hasTimeAgo": hasTime,
			"locale":     locale,
		})
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// handleP4ProvidersOffers serves GET /api/p4/providers/offers (AudienceOwner).
// Wires internal/p4providers 43 built-in providers, model list, and offers metadata.
// Returns boolean/redacted metadata ONLY — NEVER secret keys or credentials.
func (s *Server) handleP4ProvidersOffers(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	kindNames := make([]string, 0, len(p4providers.BuiltInModelProviders))
	for _, kind := range p4providers.BuiltInModelProviders {
		if kind != nil {
			kindNames = append(kindNames, kind.Name)
		}
	}
	sort.Strings(kindNames)

	query := strings.TrimSpace(r.URL.Query().Get("q"))
	sampleRows := []p4providers.ProviderRows{
		{
			Provider:     "anthropic",
			Name:         "Anthropic",
			ProviderName: "Anthropic",
			Models: []p4providers.ModelInfo{
				{Model: "claude-sonnet-4", Name: "Claude Sonnet 4", Reasoning: true, ContextWindow: 200000},
			},
		},
		{
			Provider:     "openai",
			Name:         "OpenAI",
			ProviderName: "OpenAI",
			Models: []p4providers.ModelInfo{
				{Model: "gpt-5", Name: "GPT-5", Reasoning: true, ContextWindow: 128000},
			},
		},
	}
	filtered := p4providers.FilteredRows(sampleRows, query)
	offersSample := p4providers.ListOffersRows(sampleRows, p4providers.ModelChoice{
		Provider: "anthropic",
		Model:    "claude-sonnet-4",
	})
	levels := p4providers.MatchingLevels(strings.TrimSpace(r.URL.Query().Get("level")))

	writeJSON(w, http.StatusOK, map[string]any{
		"plugin":             p4providers.PluginName,
		"interfaceName":      p4providers.ModelProviderV1.Name,
		"builtInCount":       len(kindNames),
		"builtInKinds":       kindNames,
		"tickRungs":          p4providers.ModelProviderTickRungs,
		"sampleOffersMatch":  offersSample,
		"filteredRowCount":   len(filtered),
		"matchingLevelCount": len(levels),
		"secretsIncluded":    false,
	})
}

// handleP4SecretsVaultSelection serves GET /api/p4/secrets/vault-selection (AudienceOwner).
// Wires internal/p4secrets VaultSelection and backend kinds metadata ONLY — NEVER secret values.
func (s *Server) handleP4SecretsVaultSelection(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	zeroFingerprint := strings.Repeat("0", 64)
	sampleSelection := p4secrets.VaultSelection{
		PrimaryVault: &p4secrets.RegisteredVault{
			Vault:       "default-file-vault",
			Fingerprint: zeroFingerprint,
		},
	}
	checked, err := p4secrets.CheckedVaultSelection(sampleSelection)
	selectionValid := err == nil
	primaryVaultName := ""
	if selectionValid && checked.PrimaryVault != nil {
		primaryVaultName = checked.PrimaryVault.Vault
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"plugin":              p4secrets.PluginName,
		"owner":               p4secrets.SecretsOwner,
		"vaultInterface":      p4secrets.VaultV1.Name,
		"fileVaultKind":       p4secrets.FileVaultKind.Name,
		"backendsRegistry":    p4secrets.VaultBackends.Name,
		"maxSecretValueBytes": p4secrets.MaxSecretValueBytes,
		"secretKeyBytes":      p4secrets.SecretKeyBytes,
		"selectionValid":      selectionValid,
		"primaryVaultName":    primaryVaultName,
		"migrationActive":     checked.ActiveMigration != nil,
		"messagesNamespace":   p4secrets.Messages.Namespace,
		"secretValuesExposed": false,
	})
}

// handleP4HostBridgeSpec serves GET /api/p4/host-bridge/spec (AudienceSignedIn).
// Wires internal/hostbridge conformance spec counts, routeKeys, safe-areas, and controls metadata.
func (s *Server) handleP4HostBridgeSpec(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	spec := hostbridge.BuildConformanceSpec()
	safeAreaNames := make([]string, 0, len(hostbridge.SafeAreaProperties))
	for _, prop := range hostbridge.SafeAreaProperties {
		safeAreaNames = append(safeAreaNames, prop.Name)
	}
	routeKeyProbe := strings.TrimSpace(r.URL.Query().Get("routeKey"))
	if routeKeyProbe == "" {
		routeKeyProbe = "/w/pi/view/things.what"
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"plugin":                   hostbridge.PluginName,
		"spec":                     spec.Spec,
		"version":                  spec.Version,
		"hostMessageCount":         len(spec.HostMessages),
		"pageMessageCount":         len(spec.PageMessages),
		"routeKeyCount":            len(spec.RouteKeys),
		"traceCount":               len(spec.Traces),
		"windowTraceCount":         len(spec.WindowTraces),
		"safeAreaProperties":       safeAreaNames,
		"interactiveSelectorCount": len(hostbridge.InteractiveSelectors),
		"routeKeyProbe":            routeKeyProbe,
		"routeKeyValid":            hostbridge.IsRouteKey(routeKeyProbe),
	})
}

// handleP4EnvironmentsLocal serves GET /api/p4/environments/local (AudienceOwner).
// Wires internal/environments ThisDevice, LocalMode, and MachineSettingsParts safe metadata
// without dumping process environment variables or host secrets.
func (s *Server) handleP4EnvironmentsLocal(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	localMode, err := environments.LocalModeOf("")
	localModeValid := err == nil

	writeJSON(w, http.StatusOK, map[string]any{
		"plugin":                   environments.PluginName,
		"thisDeviceKind":           environments.ThisDevice.Name,
		"thisDeviceFilesID":        environments.ThisDeviceFilesID,
		"thisDeviceRoot":           environments.ThisDeviceRoot,
		"machineInterface":         environments.MachineV1.Name,
		"machineSettingsRegistry":  environments.MachineSettingsParts.Name,
		"machineHostsRegistry":     environments.MachineHosts.Name,
		"machineEnvsRegistry":      environments.MachineEnvs.Name,
		"machineProcessesRegistry": environments.MachineProcesses.Name,
		"tickRungs":                environments.MachineV1TickRungs,
		"localModeKind":            localMode.Kind,
		"localModeValid":           localModeValid,
		"envVarsDumped":            false,
	})
}

// handleP4BackupCommands serves GET /api/p4/backup/commands (AudienceOwner).
// Wires internal/p4backup Commands, messages, and chunked metadata.
func (s *Server) handleP4BackupCommands(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	cmds := p4backup.NewCommands(p4backup.CommandsOptions{})
	specs := cmds.Specs()
	names := make([]string, 0, len(specs))
	for _, spec := range specs {
		names = append(names, spec.Name)
	}
	pluginTitle, _ := p4backup.Messages.T(p4backup.MsgPlugin)

	writeJSON(w, http.StatusOK, map[string]any{
		"plugin":            p4backup.PluginName,
		"backupKind":        p4backup.BackupKind.Name,
		"commands":          names,
		"commandCount":      len(names),
		"chunkBytes":        p4backup.ChunkBytes,
		"listPageSize":      p4backup.ListPageSize,
		"maxPauseMs":        p4backup.MaxPauseMS,
		"messagesNamespace": p4backup.Messages.Namespace,
		"pluginTitle":       pluginTitle,
		"targetsRegistry":   p4backup.BackupTargetsRegistry.Name,
	})
}

// handleP4SubagentsTasks serves GET /api/p4/subagents/tasks (AudienceOwner).
// Wires internal/subagents Agents, messages, legacy migration, card-words, and SubagentHost metadata.
func (s *Server) handleP4SubagentsTasks(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	q := r.URL.Query()
	action := strings.TrimSpace(q.Get("action"))
	if action == "" {
		action = "spawn"
	}
	agentName := strings.TrimSpace(q.Get("name"))
	if agentName == "" {
		agentName = "helper"
	}

	var host subagents.SubagentHost = metadataSubagentHost{}
	topLevel, _ := host.TopLevel(r.Context(), nil)

	agents := subagents.ComputeAgents(
		harness.ConversationKey("main"),
		[]subagents.SettingRow{
			{Conversation: harness.ConversationKey("sub-1"), Name: agentName},
		},
		[]subagents.ConversationRow{
			{Conversation: "sub-1"},
		},
	)
	words := subagents.WordsOf(transcript.CardCall{
		Name: subagents.SubagentTool,
		Args: transcript.CardArgs{
			Kind:  "object",
			Value: transcript.JSONObject{"action": action, "name": agentName},
		},
	})
	// Exercise v1 -> v3 carrier migration on a synthetic in-memory payload.
	inJSON, _ := durable.ToJsonValue(map[string]any{
		"to":     2,
		"name":   "worker",
		"text":   "Check status",
		"author": subagents.InputAuthor{Kind: "conversation", Conversation: "1", Name: "main"},
		"first":  true,
	})
	cpJSON, _ := durable.ToJsonValue(map[string]any{"phase": "deliver"})
	migratedIn, migratedCP, migErr := subagents.MigrateCarrier(inJSON, cpJSON, 1)

	writeJSON(w, http.StatusOK, map[string]any{
		"plugin":           subagents.PluginName,
		"toolName":         subagents.SubagentTool,
		"mainSender":       subagents.MainSender,
		"toolsKindName":    subagents.SubagentToolsKindName,
		"messageCount":     len(subagents.CatalogKeys()),
		"hostTopLevel":     topLevel,
		"agentCount":       len(agents.Subagents),
		"namedCount":       len(agents.Named),
		"cardWordsVerbKey": words.Verb.Key,
		"cardWordsName":    words.Name,
		"cardWordsSpawn":   words.Spawn,
		"legacyMigration": map[string]any{
			"ok":    migErr == nil,
			"name":  migratedIn.Name,
			"phase": migratedCP.Phase,
		},
	})
}

// handleP4SignInSummary serves GET /api/p4/sign-in/summary (AudienceSignedIn).
// Wires internal/p4signin public-safe metadata without exposing any session tokens.
func (s *Server) handleP4SignInSummary(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	counted := p4signin.CountedByPerson(nil)
	writeJSON(w, http.StatusOK, map[string]any{
		"plugin":            p4signin.PluginName,
		"pageSignInStorage": p4signin.PageSignInStorage,
		"mySignInsContract": p4signin.MySignIns.Name,
		"peopleContract":    p4signin.PeopleSignIns.Name,
		"messagesNamespace": p4signin.Messages.Namespace,
		"countedPeople":     len(counted),
		"tokensExposed":     false,
	})
}
